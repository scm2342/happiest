// Package dispatch is the dispatcher of the work funnel (plan 06, "The dispatcher"; step F3): it starts the
// sessions of the worker roles through the Happier CLI, sends messages to sessions when work is ready for them, stops
// the sessions whose backend ended, and sends notifications.
//
// The dispatcher is level-triggered: it reads the state of each project (funnel.DispatchView) each time the state
// changes, not single events. Thus a restart of the dispatcher or of the service loses nothing. Its own memory (which
// session it started, the failed starts, the pauses) is small and can go away: a new dispatcher only repeats a stop
// or a message, which does no harm.
package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/scm2342/happiest/internal/funnel"
)

// Happier is the part of the Happier CLI that the dispatcher uses. The real one runs `happier` (CLI); tests use a
// fake.
type Happier interface {
	// Create starts a session and gives its Happier session ID.
	Create(ctx context.Context, o CreateOptions) (string, error)
	Send(ctx context.Context, session, message string) error
	Stop(ctx context.Context, session string) error
	Notify(ctx context.Context, title, text string) error
}

// CreateOptions are the arguments of `happier session create`.
type CreateOptions struct {
	Backend        string // the ID of the backend entry (without acpBackend:)
	Path           string
	Tag            string
	Env            map[string]string
	PermissionMode string
	Prompt         string
}

// Funnel is the part of the local socket of happiest-funnel that the dispatcher uses.
type Funnel interface {
	Projects() ([]string, error)
	View(project string) (funnel.DispatchView, error)
	MarkNotified(project string, ids []string) error
	MarkPushed(project string, ids []string) error
	Wait(ctx context.Context, since uint64) (uint64, error)
	// Ticket gives a ticket for a session of the role in the project (question 80).
	Ticket(project, role string) (string, error)
}

// Defaults of the dispatcher (plan 06, "The dispatcher"; the defaults of step F3).
const (
	// FailedStarts is the number of failed starts of a role, in sequence, after which the dispatcher stops for the
	// role.
	FailedStarts = 2
	// RolePause is the time that the dispatcher stops for a role after the failed starts.
	RolePause = time.Hour
	// PendingTimeout: a session that the dispatcher started or woke and that made no call in this time is a failed
	// start (a message to a registered session is only forgotten).
	PendingTimeout = 3 * time.Minute
	// StopSettle is the time between `session stop` and the next `send` to the same session (spike F0-3).
	StopSettle = 3 * time.Second
	// PushSettle: the dispatcher sends new questions to a session of the role inbox when the session is idle for this
	// time and the first of the questions is known for this time. Thus some questions in sequence give one message,
	// and a user who types the next prompt is not interrupted at once.
	PushSettle = 20 * time.Second
	// TicketEnv is the variable that gives a session of the dispatcher its ticket (question 80). The backend entry
	// must not set it: a variable of the entry wins over `--env` (spike F0-3).
	TicketEnv = "HAPPIEST_FUNNEL_TICKET"
)

// The messages to the sessions.
const (
	msgStart = "You are a session of the work funnel of happiest with the role %s. Call the tool next_item of the " +
		"MCP server funnel and follow its answer and your brief."
	msgReady  = "A task of the work funnel is ready for your role. Call the tool next_item."
	msgAgain  = "Your task %s of the work funnel is ready again. Call the tool next_item."
	msgResume = "Continue with your task %s of the work funnel: call heartbeat for it, then continue the work."
)

// msgPush goes to an idle session of the role inbox. The brief of the role knows the prefix.
const msgPush = "[happiest] The work funnel has %d new %s for the user: %s. Call the tool inbox with limit 5 and " +
	"show the batch to the user. Do not answer a question yourself."

type key struct{ project, role string }

// sess is what the dispatcher remembers about a session.
type sess struct {
	project, role string
	// managed: the dispatcher started this session.
	managed bool
	// actionAt is the time of the last start, wake or message; callsAt the tool calls then. Zero: nothing pending.
	actionAt time.Time
	callsAt  int
	// start: the action started a backend (a create or a wake of a stopped session): no call then is a failure.
	start   bool
	stopped bool
	// stoppedAt is the time of the last `session stop` (a send waits StopSettle after it).
	stoppedAt time.Time
	// dead: a start of this session failed; the dispatcher does not wake it again.
	dead bool
	// finished: the session reached tasks_per_session, and the dispatcher stopped it.
	finished bool
}

// Dispatcher is happiest-funnel dispatch.
type Dispatcher struct {
	Happier Happier
	Funnel  Funnel
	Log     *slog.Logger
	// Workspaces is the directory of the workspaces (the path of a session is <Workspaces>/<project>).
	Workspaces string
	// Now is the clock (tests replace it); Sleep waits (tests replace it).
	Now   func() time.Time
	Sleep func(time.Duration)

	sessions  map[string]*sess
	failures  map[key]int
	paused    map[key]time.Time
	limitSent time.Time
	// pushSeen is the time when the dispatcher first saw questions of a project that no session got.
	pushSeen map[string]time.Time
}

func (d *Dispatcher) init() {
	if d.sessions == nil {
		d.sessions = map[string]*sess{}
		d.failures = map[key]int{}
		d.paused = map[key]time.Time{}
	}
	if d.pushSeen == nil {
		d.pushSeen = map[string]time.Time{}
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Sleep == nil {
		d.Sleep = time.Sleep
	}
	if d.Workspaces == "" {
		d.Workspaces = "/workspaces"
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
}

// Run waits for each change of the state and runs Tick, until ctx ends. A tick also runs each 30 s (the wait of the
// service ends then), so that the timeouts of the dispatcher run.
func (d *Dispatcher) Run(ctx context.Context) error {
	d.init()
	var gen uint64
	for ctx.Err() == nil {
		if err := d.Tick(ctx); err != nil {
			d.Log.Warn("dispatch", "err", err)
		}
		g, err := d.Funnel.Wait(ctx, gen)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			d.Log.Warn("dispatch: wait", "err", err)
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
			continue
		}
		gen = g
	}
	return nil
}

// Tick runs the rules once for each project.
func (d *Dispatcher) Tick(ctx context.Context) error {
	d.init()
	projects, err := d.Funnel.Projects()
	if err != nil {
		return err
	}
	var errs []error
	for _, p := range projects {
		v, err := d.Funnel.View(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("project %s: %w", p, err))
			continue
		}
		if err := d.project(ctx, v); err != nil {
			errs = append(errs, fmt.Errorf("project %s: %w", p, err))
		}
	}
	return errors.Join(errs...)
}

func (d *Dispatcher) get(id, project, role string) *sess {
	s, ok := d.sessions[id]
	if !ok {
		s = &sess{project: project, role: role}
		d.sessions[id] = s
	}
	if s.role == "" {
		s.role = role
	}
	return s
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n-1] + "…"
	}
	return s
}

func (d *Dispatcher) notify(ctx context.Context, title, text string) {
	if err := d.Happier.Notify(ctx, title, text); err != nil {
		d.Log.Warn("dispatch: notify", "title", title, "err", err)
	}
}

// failed records a failed start of a role, and stops for the role after FailedStarts.
func (d *Dispatcher) failed(ctx context.Context, project, role, why string) {
	k := key{project, role}
	d.failures[k]++
	d.Log.Warn("dispatch: failed start", "project", project, "role", role, "count", d.failures[k], "why", why)
	if d.failures[k] >= FailedStarts {
		d.failures[k] = 0
		d.paused[k] = d.Now().Add(RolePause)
		d.notify(ctx, fmt.Sprintf("happiest: role %s stopped (%s)", role, project),
			fmt.Sprintf("%d sessions of the role %s ended without a call of the work funnel. The dispatcher starts no "+
				"session of this role for one hour, or until it restarts. Last reason: %s", FailedStarts, role,
				shorten(why, 160)))
	}
}

// action records a start, a wake or a message.
func (d *Dispatcher) action(s *sess, calls int, start bool) {
	s.actionAt, s.callsAt, s.start = d.Now(), calls, start
}

func (d *Dispatcher) stop(ctx context.Context, id string, s *sess) error {
	if s.stopped {
		return nil
	}
	if err := d.Happier.Stop(ctx, id); err != nil {
		return fmt.Errorf("session stop %s: %w", id, err)
	}
	s.stopped, s.stoppedAt = true, d.Now()
	d.Log.Info("dispatch: stopped", "session", id, "role", s.role)
	return nil
}

// send sends a message. A session whose backend ended is stopped first (spike F0-3): a message before the stop does
// not arrive and can block the queue of the session.
func (d *Dispatcher) send(ctx context.Context, id string, s *sess, registered bool, msg string, calls int) error {
	start := false
	if !registered {
		if err := d.stop(ctx, id, s); err != nil {
			return err
		}
		if wait := StopSettle - d.Now().Sub(s.stoppedAt); wait > 0 {
			d.Sleep(wait)
		}
		start = true
	}
	if err := d.Happier.Send(ctx, id, msg); err != nil {
		return fmt.Errorf("session send %s: %w", id, err)
	}
	d.action(s, calls, start)
	if start {
		s.stopped = false
	}
	d.Log.Info("dispatch: message", "session", id, "role", s.role, "wake", start)
	return nil
}

// push sends the new questions to one session of the user (the role inbox), when that session is idle: registered,
// its last turn ended, and nothing came after it. Of some idle sessions, the one that the user used last gets the
// message. Without an idle session the questions wait; the notification of a blocking question does not wait.
// `roles.inbox.paused` switches this off.
func (d *Dispatcher) push(ctx context.Context, v funnel.DispatchView, now time.Time) error {
	if len(v.Push) == 0 || v.Roles[funnel.RoleInbox].Paused {
		delete(d.pushSeen, v.Project)
		return nil
	}
	seen, ok := d.pushSeen[v.Project]
	if !ok {
		seen = now
		d.pushSeen[v.Project] = now
	}
	if now.Sub(seen) < PushSettle {
		return nil
	}
	var to *funnel.SessionView
	for i, sv := range v.Sessions {
		if sv.Role != funnel.RoleInbox || !sv.Registered || sv.IdleSince.IsZero() || now.Sub(sv.IdleSince) < PushSettle {
			continue
		}
		if to == nil || sv.IdleSince.After(to.IdleSince) {
			to = &v.Sessions[i]
		}
	}
	if to == nil {
		return nil
	}
	ids := make([]string, 0, len(v.Push))
	for _, q := range v.Push {
		ids = append(ids, q.ID)
	}
	word, list := "questions", ids
	if len(ids) == 1 {
		word = "question"
	}
	if len(list) > 10 {
		list = append(slices.Clone(list[:10]), "…")
	}
	if err := d.Happier.Send(ctx, to.ID, fmt.Sprintf(msgPush, len(ids), word, strings.Join(list, ", "))); err != nil {
		return fmt.Errorf("push of the questions to %s: %w", to.ID, err)
	}
	delete(d.pushSeen, v.Project)
	d.Log.Info("dispatch: new questions to the session of the user", "session", to.ID, "questions", len(ids))
	return d.Funnel.MarkPushed(v.Project, ids)
}

func (d *Dispatcher) project(ctx context.Context, v funnel.DispatchView) error {
	now := d.Now()
	var errs []error

	// Notifications for new blocking questions.
	var notified []string
	for _, q := range v.Questions {
		title := "happiest: question " + q.ID
		if q.Item != "" {
			title += " (" + q.Item + ")"
		}
		if err := d.Happier.Notify(ctx, title, shorten(q.Text, 200)); err != nil {
			errs = append(errs, fmt.Errorf("notify %s: %w", q.ID, err))
			continue
		}
		notified = append(notified, q.ID)
	}
	if len(notified) > 0 {
		if err := d.Funnel.MarkNotified(v.Project, notified); err != nil {
			errs = append(errs, err)
		}
	}

	if err := d.push(ctx, v, now); err != nil {
		errs = append(errs, err)
	}

	// The sessions: pending actions, failed starts, stops.
	byID := map[string]funnel.SessionView{}
	for _, sv := range v.Sessions {
		byID[sv.ID] = sv
		s := d.get(sv.ID, v.Project, sv.Role)
		if sv.Registered {
			s.stopped = false
		}
		if !s.actionAt.IsZero() {
			switch {
			case sv.ToolCalls > s.callsAt:
				s.actionAt = time.Time{}
				d.failures[key{v.Project, s.role}] = 0
			case s.start && !sv.Registered && !sv.GoneAt.IsZero() && sv.GoneAt.After(s.actionAt):
				s.actionAt, s.dead = time.Time{}, true
				d.failed(ctx, v.Project, s.role, "the session ended without a call")
			case now.Sub(s.actionAt) >= PendingTimeout:
				if s.start {
					s.dead = true
					d.failed(ctx, v.Project, s.role, "no call after "+PendingTimeout.String())
				}
				s.actionAt = time.Time{}
			}
		}
		// A session whose backend ended gets a stop, but not while a wake of it is pending: the new backend did not
		// register yet, and a stop would end the resume.
		if !sv.Registered && !s.stopped && (s.actionAt.IsZero() || !s.start) {
			if err := d.stop(ctx, sv.ID, s); err != nil {
				errs = append(errs, err)
			}
		}
		rc := v.Roles[sv.Role]
		if s.managed && sv.Registered && len(sv.Holds) == 0 && s.actionAt.IsZero() &&
			(sv.LimitReached || (rc.TasksPerSession > 0 && sv.Held >= rc.TasksPerSession)) {
			s.finished = true
			if err := d.stop(ctx, sv.ID, s); err != nil {
				errs = append(errs, err)
			}
		}
	}
	// A session that the dispatcher started and that never registered.
	for id, s := range d.sessions {
		if s.project != v.Project || s.actionAt.IsZero() || !s.start {
			continue
		}
		if _, ok := byID[id]; !ok && now.Sub(s.actionAt) >= PendingTimeout {
			s.actionAt, s.dead = time.Time{}, true
			d.failed(ctx, v.Project, s.role, "the session did not register in "+PendingTimeout.String())
		}
	}

	if now.Before(v.ModelLimitUntil) {
		if !d.limitSent.Equal(v.ModelLimitUntil) {
			d.limitSent = v.ModelLimitUntil
			d.notify(ctx, "happiest: the daily limit of model requests is reached",
				"The dispatcher starts and wakes no session until "+v.ModelLimitUntil.Format(time.RFC3339)+".")
		}
		return errors.Join(errs...)
	}

	for _, role := range funnel.WorkerRoles {
		if until, ok := d.paused[key{v.Project, role}]; ok && now.Before(until) {
			continue
		}
		if err := d.role(ctx, v, role, byID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// role runs the start rule for one role (plan 06, "The dispatcher").
func (d *Dispatcher) role(ctx context.Context, v funnel.DispatchView, role string,
	byID map[string]funnel.SessionView) error {
	rc := v.Roles[role]
	if rc.Paused {
		return nil
	}
	maxSessions := rc.MaxSessions
	if maxSessions <= 0 {
		maxSessions = 1
	}
	usable := func(sv funnel.SessionView) bool {
		s := d.sessions[sv.ID]
		return sv.Role == role && !sv.LimitReached && (s == nil || (!s.dead && !s.finished)) &&
			(rc.TasksPerSession == 0 || sv.Held < rc.TasksPerSession)
	}
	pending := func(id string) bool { s := d.sessions[id]; return s != nil && !s.actionAt.IsZero() }
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	work := v.Work[role]
	var errs []error

	// 1. A task that is ready again goes to the session that had it.
	for _, w := range v.Wake {
		sv, ok := byID[w.Session]
		if w.Role != role || !ok || !usable(sv) || pending(sv.ID) || len(sv.Holds) > 0 {
			continue
		}
		s := d.get(sv.ID, v.Project, role)
		if err := d.send(ctx, sv.ID, s, sv.Registered, fmt.Sprintf(msgAgain, w.Task), sv.ToolCalls); err != nil {
			errs = append(errs, err)
			continue
		}
		if w.InWork {
			work--
		}
	}
	// 2. A session whose backend ended and that holds a task (a rollout of the daemon pod): wake it, so that it
	// keeps its task within the grace time.
	for _, id := range ids {
		sv := byID[id]
		if sv.Registered || len(sv.Holds) == 0 || !usable(sv) || pending(id) {
			continue
		}
		s := d.get(id, v.Project, role)
		if err := d.send(ctx, id, s, false, fmt.Sprintf(msgResume, sv.Holds[0]), sv.ToolCalls); err != nil {
			errs = append(errs, err)
		}
	}

	// 3. The sessions that can take work: the registered usable sessions, and the started sessions that did not
	// register yet.
	running, canTake := 0, 0
	for _, id := range ids {
		sv := byID[id]
		if sv.Registered && usable(sv) {
			running++
			canTake++
		}
	}
	for id, s := range d.sessions {
		if _, ok := byID[id]; !ok && s.project == v.Project && s.role == role && !s.actionAt.IsZero() {
			running++
			canTake++
		}
	}
	// An idle registered session takes work only after a message.
	for _, id := range ids {
		sv := byID[id]
		if work <= 0 || !sv.Registered || !usable(sv) || len(sv.Holds) > 0 || pending(id) {
			continue
		}
		s := d.get(id, v.Project, role)
		if err := d.send(ctx, id, s, true, msgReady, sv.ToolCalls); err != nil {
			errs = append(errs, err)
		}
	}
	need := work - canTake
	// 4. More work than sessions: first a known session whose backend ended, then a new session.
	for _, id := range ids {
		if need <= 0 || running >= maxSessions {
			break
		}
		sv := byID[id]
		if sv.Registered || !usable(sv) || pending(id) || len(sv.Holds) > 0 {
			continue
		}
		s := d.get(id, v.Project, role)
		if err := d.send(ctx, id, s, false, msgReady, sv.ToolCalls); err != nil {
			errs = append(errs, err)
			continue
		}
		need--
		running++
	}
	for need > 0 && running < maxSessions {
		tk, err := d.Funnel.Ticket(v.Project, role)
		if err != nil {
			errs = append(errs, fmt.Errorf("ticket (%s): %w", role, err))
			break
		}
		o := CreateOptions{Backend: rc.BackendIDFor(role), Path: strings.TrimSuffix(d.Workspaces, "/") + "/" + v.Project,
			Tag: "funnel-" + v.Project + "-" + role, Env: map[string]string{TicketEnv: tk},
			PermissionMode: rc.PermissionModeFor(), Prompt: fmt.Sprintf(msgStart, role)}
		id, err := d.Happier.Create(ctx, o)
		if err != nil {
			d.failed(ctx, v.Project, role, err.Error())
			errs = append(errs, fmt.Errorf("session create (%s): %w", role, err))
			break
		}
		s := d.get(id, v.Project, role)
		s.managed = true
		d.action(s, 0, true)
		d.Log.Info("dispatch: started", "session", id, "role", role, "project", v.Project)
		need--
		running++
	}
	return errors.Join(errs...)
}
