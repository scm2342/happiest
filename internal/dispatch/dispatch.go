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
	// SetTitle sets the title of a session in the app; Archive moves a session out of the list of the app (it can
	// be read, and `happier session unarchive` brings it back).
	SetTitle(ctx context.Context, session, title string) error
	Archive(ctx context.Context, session string) error
}

// CreateOptions are the arguments of `happier session create`.
type CreateOptions struct {
	Backend        string // the ID of the backend entry (without acpBackend:)
	Path           string
	Tag            string
	Title          string // the title in the app ("": Happier makes one from the prompt)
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
	MarkArchived(project string, ids []string) error
	MarkStartTold(project string, ids []string) error
	Wait(ctx context.Context, since uint64) (uint64, error)
	// Ticket gives a ticket for a session of the role in the project (question 80).
	Ticket(project, role string) (string, error)
}

// Defaults of the dispatcher (plan 06, "The dispatcher"; the defaults of step F3).
const (
	// FailedStarts is the number of failed starts of a role, in sequence, after which the dispatcher stops for the
	// role.
	FailedStarts = 2
	// FinishGrace is the time after the last call of a finished session after which the dispatcher stops it also
	// when its turn did not end (no Stop hook came).
	FinishGrace = 2 * time.Minute
	// ArchiveFails is the number of failed tries to archive a session; then the dispatcher leaves it.
	ArchiveFails = 3
	// HaltRepeat is the time after which the dispatcher stops a session of a stopped role again, when it still runs.
	HaltRepeat = time.Minute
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
	// LimitNotifyMin: a refusal of the provider gives a notification when its reset time is this far away. A shorter
	// one is a rate limit of some seconds.
	LimitNotifyMin = 5 * time.Minute
	// IdleSettle: the dispatcher tells the user that no work runs when this was so for this time. The time between
	// two tasks is shorter.
	IdleSettle = time.Minute
	// TicketEnv is the variable that gives a session of the dispatcher its ticket (question 80). The backend entry
	// must not set it: a variable of the entry wins over `--env` (spike F0-3).
	TicketEnv = "HAPPIEST_FUNNEL_TICKET"
)

// The messages to the sessions.
const (
	msgStart = "You are a session of the work funnel of happiest with the role %s. Call the tool next_item of the " +
		"MCP server funnel and follow its answer and your brief. Say in short sentences what you work on, so that the " +
		"user can follow."
	msgReady     = "A task of the work funnel is ready for your role. Call the tool next_item."
	msgAgain     = "Your task %s of the work funnel is ready again. Call the tool next_item."
	msgLimitOver = "The usage limit of the model provider is over. Continue with your task %s of the work funnel: " +
		"call heartbeat for it, then continue the work."
	msgResume = "Continue with your task %s of the work funnel: call heartbeat for it, then continue the work."
)

// msgPush goes to an idle session of the role inbox. The brief of the role knows the prefix. The first ID is the
// question to show (a blocking question, when there is one).
const msgPush = "[happiest] The work funnel has %d new %s for the user: %s. Tell the user that in one line. Then " +
	"show %s: call the tool inbox with ids, and end your message with the options of the question as an options " +
	"block (<options>, one <option> line for each choice, </options>), so that the user can click. Do not show " +
	"the older questions again, and do not answer a question yourself."

// The messages of the other events to an idle session of the role inbox.
const (
	msgIdle = "[happiest] No work runs in the work funnel of the project %s now. %s Tell the user in a few lines " +
		"what is done and what waits for the user (the tool roadmap has the state).%s Do not start work yourself."
	// msgIdleAsk is the part of msgIdle for a blocking question.
	msgIdleAsk = " Then show the blocking question %s (the tool inbox with ids) and end your message with its " +
		"options as an options block (<options>, one <option> line for each choice, </options>)."
	// msgIdleNext is the part of msgIdle for a release that waits for its activation, when no question is open.
	msgIdleNext = " Then ask if the next release starts, and end your message with the options block: " +
		"<option>Activate %s</option> and <option>Later</option>. Activate it (update_item, state active) only after the click."
	// msgStarted says that auto mode started a release; msgStartedWaits is its part for the release before, when its
	// release task still waits for the user.
	msgStarted = "[happiest] Auto mode: the work on the release %s (%q) of the project %s started by itself%s. Tell the " +
		"user that in one or two lines.%s Do not start work yourself."
	msgStartedWaits = " Say also that %s is complete, and that its release task %s waits for the user; end your message " +
		"with the options block: %s<option>Later</option>."
	// msgProgress asks for the regular report. The text of the agents comes with the tool, not with this message.
	msgProgress = "[happiest] The regular progress report of the project %s is due. Call the tool progress with " +
		"minutes %d. Then tell the user in at most five lines what is done since the last report, what runs now, and " +
		"what waits for the user. Do not change anything."
	// msgBudget says that the agents stopped at the budget; the last part is the button that lets them continue.
	msgBudget = "[happiest] The agents of the project %s stopped at the budget. This is not a fault. %s %sTell the user " +
		"in at most three lines why they stopped, which tasks wait, and when they continue. Say also that the app shows " +
		"such a stop as \"" + funnel.AppError + "\". End your message with the options block: <option>%s</option> and " +
		"<option>Wait</option>. Change the budget (the tool budget) only after the click."
	// msgContinue comes only after msgBudget.
	msgContinue = "[happiest] The agents of the project %s work again: the stop at the budget is over. Tell the user in " +
		"one line. Do not start work yourself."
	msgDone = "[happiest] Done in the work funnel: %s. Tell the user in one line for each task."
)

type key struct{ project, role string }

// activity is what the dispatcher remembers about the work of a project, for the events idle and task_done.
type activity struct {
	// busy: work ran since the last message "no work runs". idleSince is when the dispatcher first saw no work.
	busy      bool
	idleSince time.Time
	// notified and sent: the notification and the session message of this idle time are out.
	notified, sent bool
	// done are the done tasks that the dispatcher knows; known is false before the first view. toSend are the
	// done tasks that wait for an idle session of the user.
	done   map[string]bool
	known  bool
	toSend []funnel.DoneTask
	// startNotified are the started releases that the user got a notification for.
	startNotified map[string]bool
	// sentAt is the time of the last message to a session of the role inbox. reportAt and reportMark are the time and
	// the state (DispatchView.ProgressMark) of the last progress report, or of the last view without an updates
	// session. watch: work ran since the last report, so that one more report comes after the end of the work.
	sentAt     time.Time
	reportAt   time.Time
	reportMark string
	watch      bool
	// budgetTold is the window of the budget stop that the session of the user knows ("": none).
	budgetTold string
}

func (d *Dispatcher) activityOf(project string) *activity {
	a := d.activity[project]
	if a == nil {
		a = &activity{done: map[string]bool{}, startNotified: map[string]bool{}}
		d.activity[project] = a
	}
	return a
}

// toUser sends a message to a session of the user.
func (d *Dispatcher) toUser(ctx context.Context, project, session, msg string) error {
	if err := d.Happier.Send(ctx, session, msg); err != nil {
		return err
	}
	d.activityOf(project).sentAt = d.Now()
	return nil
}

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
	// haltAt is the time of the last stop because the role is stopped (a pause, the budget).
	haltAt time.Time
	// title is the title that the dispatcher set for the session.
	title string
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
	// upstreamSent is the time of the last notification about the usage limit of the provider.
	upstreamSent time.Time
	// pushSeen is the time when the dispatcher first saw questions of a project that no session got.
	pushSeen map[string]time.Time
	activity map[string]*activity
	// budgetSent is the stop because of the budget (BudgetStop.Key) that the user got a notification for.
	budgetSent map[string]string
	// archiveFails counts the failed tries to archive a session.
	archiveFails map[string]int
	// FinishGrace replaces the constant FinishGrace (tests).
	FinishGraceTime *time.Duration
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
	if d.activity == nil {
		d.activity = map[string]*activity{}
	}
	if d.budgetSent == nil {
		d.budgetSent = map[string]string{}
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

func (d *Dispatcher) finishGrace() time.Duration {
	if d.FinishGraceTime != nil {
		return *d.FinishGraceTime
	}
	return FinishGrace
}

// stop stops a session. why goes into the log: a stop looks like an error of the provider in the app.
func (d *Dispatcher) stop(ctx context.Context, id string, s *sess, why string) error {
	if s.stopped {
		return nil
	}
	if err := d.Happier.Stop(ctx, id); err != nil {
		return fmt.Errorf("session stop %s: %w", id, err)
	}
	s.stopped, s.stoppedAt = true, d.Now()
	d.Log.Info("dispatch: stopped", "session", id, "role", s.role, "why", why)
	return nil
}

// send sends a message. A session whose backend ended is stopped first (spike F0-3): a message before the stop does
// not arrive and can block the queue of the session.
func (d *Dispatcher) send(ctx context.Context, id string, s *sess, registered bool, msg string, calls int) error {
	start := false
	if !registered {
		if err := d.stop(ctx, id, s, "before a wake"); err != nil {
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

// idleInbox gives the session of the user (the role inbox) that can get a message: registered, its last turn
// ended, and nothing came after it for PushSettle. Of some such sessions, the one that the user used last. "" when
// there is none.
func idleInbox(v funnel.DispatchView, now time.Time) string {
	return idleSession(v, funnel.RoleInbox, now)
}

func idleSession(v funnel.DispatchView, role string, now time.Time) string {
	var to *funnel.SessionView
	for i, sv := range v.Sessions {
		if sv.Role != role || !sv.Registered || sv.IdleSince.IsZero() || now.Sub(sv.IdleSince) < PushSettle {
			continue
		}
		if to == nil || sv.IdleSince.After(to.IdleSince) {
			to = &v.Sessions[i]
		}
	}
	if to == nil {
		return ""
	}
	return to.ID
}

// sessionMode and notifyMode tell if the mode of an event has the message to the session, or the notification.
func sessionMode(m string) bool { return m == funnel.PushSession || m == funnel.PushBoth }
func notifyMode(m string) bool  { return m == funnel.PushNotify || m == funnel.PushBoth }

// push sends the new questions to one session of the user (the role inbox), when that session is idle (idleInbox).
// Without an idle session the questions wait; the notification of a blocking question does not wait.
// `roles.inbox.paused` stops this for a time. With the mode off of the event questions, the questions are recorded
// as sent, so that a later change of the mode does not send the old questions.
func (d *Dispatcher) push(ctx context.Context, v funnel.DispatchView, now time.Time) error {
	if len(v.Push) == 0 || v.Roles[funnel.RoleInbox].Paused {
		delete(d.pushSeen, v.Project)
		return nil
	}
	// The blocking questions go first: the session shows the first one.
	ids := make([]string, 0, len(v.Push))
	first := ""
	for _, blocking := range []bool{true, false} {
		for _, q := range v.Push {
			if q.Blocking != blocking {
				continue
			}
			if ids = append(ids, q.ID); first == "" && blocking {
				first = "the blocking question " + q.ID
			}
		}
	}
	if first == "" {
		first = "the question " + ids[0]
	}
	if !sessionMode(v.PushModes[funnel.PushQuestions]) {
		delete(d.pushSeen, v.Project)
		return d.Funnel.MarkPushed(v.Project, ids)
	}
	seen, ok := d.pushSeen[v.Project]
	if !ok {
		seen = now
		d.pushSeen[v.Project] = now
	}
	if now.Sub(seen) < PushSettle {
		return nil
	}
	to := idleInbox(v, now)
	if to == "" {
		return nil
	}
	word, list := "questions", ids
	if len(ids) == 1 {
		word = "question"
	}
	if len(list) > 10 {
		list = append(slices.Clone(list[:10]), "…")
	}
	if err := d.toUser(ctx, v.Project, to, fmt.Sprintf(msgPush, len(ids), word, strings.Join(list, ", "), first)); err != nil {
		return fmt.Errorf("push of the questions to %s: %w", to, err)
	}
	delete(d.pushSeen, v.Project)
	d.Log.Info("dispatch: new questions to the session of the user", "session", to, "questions", len(ids))
	return d.Funnel.MarkPushed(v.Project, ids)
}

// idleText says in one or two sentences why no work runs.
func idleText(a funnel.Activity) string {
	if a.Open == 0 {
		return "All tasks are done."
	}
	var parts []string
	if n := len(a.Blocking); n > 0 {
		parts = append(parts, fmt.Sprintf("%d blocking %s (%s)", n, plural(n, "question"), short(a.Blocking)))
	}
	if n := len(a.Human); n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s of the user (%s)", n, plural(n, "task"), short(a.Human)))
	}
	if a.Draft > 0 {
		parts = append(parts, fmt.Sprintf("%d %s in draft", a.Draft, plural(a.Draft, "task")))
	}
	if len(a.PausedRoles) > 0 {
		parts = append(parts, "paused: "+strings.Join(a.PausedRoles, ", "))
	}
	out := fmt.Sprintf("%d %s not done, and no session can start one.", a.Open, plural(a.Open, "task is", "tasks are"))
	if len(parts) > 0 {
		out += " Waiting: " + strings.Join(parts, "; ") + "."
	}
	if n := a.NextRelease; n != nil {
		out += fmt.Sprintf(" No release is active: the next one is %s (%s).", n.ID, n.Name)
	}
	return out
}

func plural(n int, one string, many ...string) string {
	switch {
	case n == 1:
		return one
	case len(many) > 0:
		return many[0]
	}
	return one + "s"
}

func short(ids []string) string {
	if len(ids) > 5 {
		return strings.Join(ids[:5], ", ") + ", …"
	}
	return strings.Join(ids, ", ")
}

// tell handles the events release_started, idle and task_done, and the progress report (plan 06, "What happiest tells the user").
//
// idle: work ran, and now no session holds a task and no session can start one, for IdleSettle. The user gets one
// notification and one message to the idle session of the user, as the mode says. The message waits for an idle
// session; new work cancels it. After a restart the dispatcher says nothing until work ran again.
//
// task_done: a task that is done now and was not done in the last view. The tasks that are done in the first view
// after a start are known, not new.
//
// The message of task_done and the progress report go to the updates session (question 119). Without one nobody gets
// them, also not later.
func (d *Dispatcher) tell(ctx context.Context, v funnel.DispatchView, now time.Time) error {
	a := d.activityOf(v.Project)
	var errs []error
	to := idleInbox(v, now)
	if a.sentAt.Equal(now) {
		to = "" // the questions went out in this run: one message to the session in one run
	}

	// budget
	if err := d.budget(ctx, v, a, &to, now); err != nil {
		errs = append(errs, err)
	}

	// release_started
	if err := d.started(ctx, v, a, &to); err != nil {
		errs = append(errs, err)
	}

	// task_done
	mode := v.PushModes[funnel.PushTaskDone]
	for _, t := range v.Done {
		if a.done[t.ID] {
			continue
		}
		a.done[t.ID] = true
		if !a.known {
			continue
		}
		if notifyMode(mode) {
			d.notify(ctx, fmt.Sprintf("happiest: %s is done (%s)", t.ID, v.Project), shorten(t.Title, 200))
		}
		if sessionMode(mode) {
			a.toSend = append(a.toSend, t)
		}
	}
	a.known = true
	watched := slices.ContainsFunc(v.Sessions, func(sv funnel.SessionView) bool {
		return sv.Role == funnel.RoleUpdates && sv.Registered
	})
	if !sessionMode(mode) || !watched {
		a.toSend = nil
	}
	updates := idleSession(v, funnel.RoleUpdates, now)
	if len(a.toSend) > 0 && updates != "" {
		var list []string
		for _, t := range a.toSend {
			list = append(list, fmt.Sprintf("%s %q", t.ID, shorten(t.Title, 80)))
		}
		if err := d.Happier.Send(ctx, updates, fmt.Sprintf(msgDone, strings.Join(list, ", "))); err != nil {
			errs = append(errs, fmt.Errorf("message about done tasks to %s: %w", updates, err))
		} else {
			a.toSend, updates = nil, "" // one message to the session in one run
		}
	}

	// the progress report
	a.watch = a.watch || v.Activity.Busy()
	if !watched {
		a.reportAt, a.reportMark = now, v.ProgressMark
	} else if a.watch {
		if err := d.report(ctx, v, a, updates, now); err != nil {
			errs = append(errs, err)
		}
	}

	// idle
	if v.Activity.Busy() {
		a.busy, a.idleSince, a.notified, a.sent = true, time.Time{}, false, false
		return errors.Join(errs...)
	}
	if !a.busy {
		return errors.Join(errs...)
	}
	if a.idleSince.IsZero() {
		a.idleSince = now
	}
	if now.Sub(a.idleSince) < IdleSettle {
		return errors.Join(errs...)
	}
	mode = v.PushModes[funnel.PushIdle]
	text := idleText(v.Activity)
	if b := v.Budget; b != nil {
		text += " " + b.Text(now)
	}
	if !a.notified {
		a.notified = true
		if notifyMode(mode) {
			d.notify(ctx, "happiest: no work runs ("+v.Project+")", text)
		}
	}
	if !a.sent && sessionMode(mode) && !v.Roles[funnel.RoleInbox].Paused {
		ask := ""
		if len(v.Activity.Blocking) > 0 {
			ask = fmt.Sprintf(msgIdleAsk, v.Activity.Blocking[0])
		} else if n := v.Activity.NextRelease; n != nil {
			ask = fmt.Sprintf(msgIdleNext, n.ID)
		}
		// The message about the budget said why nothing runs. This one waits until the budget is over.
		budgetSaysIt := v.Budget != nil && v.Activity.Open > 0 && sessionMode(v.PushModes[funnel.PushBudget])
		if to == "" || budgetSaysIt {
			return errors.Join(errs...) // the message waits for an idle session
		}
		if err := d.toUser(ctx, v.Project, to, fmt.Sprintf(msgIdle, v.Project, text, ask)); err != nil {
			return errors.Join(append(errs, fmt.Errorf("message \"no work runs\" to %s: %w", to, err))...)
		}
		d.Log.Info("dispatch: no work runs: message to the session of the user", "session", to)
	}
	a.busy, a.sent = false, true
	return errors.Join(errs...)
}

// budget tells the session of the user that the agents stopped at the budget, and later that they continue. Each
// message waits for an idle session. A stop that ends before its message gives no message.
func (d *Dispatcher) budget(ctx context.Context, v funnel.DispatchView, a *activity, to *string, now time.Time) error {
	if !sessionMode(v.PushModes[funnel.PushBudget]) || v.Roles[funnel.RoleInbox].Paused {
		a.budgetTold = ""
		return nil
	}
	b, window := v.Budget, ""
	if b != nil {
		window = b.Window
	}
	if window == a.budgetTold || *to == "" {
		return nil
	}
	var msg string
	if b == nil {
		if len(v.Halt) > 0 {
			return nil // the user stopped a role: the agents do not all work again
		}
		msg = fmt.Sprintf(msgContinue, v.Project)
	} else {
		var held []string
		for _, sv := range v.Sessions {
			if v.Halt[sv.Role] != "" {
				held = append(held, sv.Holds...)
			}
		}
		waits := ""
		if len(held) > 0 {
			waits = "These tasks wait, each with its session: " + short(held) + ". "
		}
		button := "Continue now: remove the budget of " + b.Window
		if b.Window == funnel.BudgetCost {
			button = "Give 5 dollars more"
		}
		msg = fmt.Sprintf(msgBudget, v.Project, b.Text(now), waits, button)
	}
	if err := d.toUser(ctx, v.Project, *to, msg); err != nil {
		return fmt.Errorf("message about the budget to %s: %w", *to, err)
	}
	a.budgetTold, *to = window, ""
	return nil
}

// started tells the user about the releases that auto mode started (question 115). The message waits for an idle
// session. The service keeps what the user knows, so that a restart loses nothing.
func (d *Dispatcher) started(ctx context.Context, v funnel.DispatchView, a *activity, to *string) error {
	mode := v.PushModes[funnel.PushRelease]
	var told []string
	var err error
	for _, r := range v.Started {
		if notifyMode(mode) && !a.startNotified[r.ID] {
			a.startNotified[r.ID] = true
			d.notify(ctx, fmt.Sprintf("happiest: release %s started (%s)", r.ID, v.Project), shorten(r.Name, 200))
		}
		if sessionMode(mode) && !v.Roles[funnel.RoleInbox].Paused {
			if *to == "" {
				continue
			}
			after, waits := "", ""
			if r.After != "" {
				after = " after " + r.After
			}
			if r.Task != "" {
				push := ""
				if r.Push {
					push = "<option>Push " + r.After + " to its release branch</option> and "
				}
				waits = fmt.Sprintf(msgStartedWaits, r.After, r.Task, push)
			}
			if err = d.toUser(ctx, v.Project, *to, fmt.Sprintf(msgStarted, r.ID, shorten(r.Name, 80), v.Project, after,
				waits)); err != nil {
				err = fmt.Errorf("message about the release %s to %s: %w", r.ID, *to, err)
				break
			}
			*to = ""
		}
		told = append(told, r.ID)
	}
	if len(told) > 0 {
		err = errors.Join(err, d.Funnel.MarkStartTold(v.Project, told))
	}
	return err
}

// report asks the updates session for a progress report while work runs (questions 115 and 119): the session is idle
// for the time of progress_report, and something changed since the last report. A stop because of a limit or the budget
// gives no report: a report costs tokens too.
func (d *Dispatcher) report(ctx context.Context, v funnel.DispatchView, a *activity, to string, now time.Time) error {
	if a.reportAt.IsZero() || v.ProgressEvery <= 0 {
		a.reportAt, a.reportMark = now, v.ProgressMark
		return nil
	}
	if to == "" || v.ProgressMark == a.reportMark || v.Budget != nil || now.Before(v.ModelLimitUntil) ||
		now.Sub(a.reportAt) < v.ProgressEvery {
		return nil
	}
	for _, sv := range v.Sessions {
		if sv.ID == to && now.Sub(sv.IdleSince) < v.ProgressEvery {
			return nil
		}
	}
	minutes := int((now.Sub(a.reportAt) + time.Minute - 1) / time.Minute)
	if err := d.Happier.Send(ctx, to, fmt.Sprintf(msgProgress, v.Project, minutes)); err != nil {
		return fmt.Errorf("progress report to %s: %w", to, err)
	}
	a.reportAt, a.reportMark, a.watch = now, v.ProgressMark, v.Activity.Busy()
	d.Log.Info("dispatch: progress report", "session", to)
	return nil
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
		// With the mode off the question is recorded as told, so that a later change does not send old questions.
		if notifyMode(v.PushModes[funnel.PushBlocking]) {
			if err := d.Happier.Notify(ctx, title, shorten(q.Text, 200)); err != nil {
				errs = append(errs, fmt.Errorf("notify %s: %w", q.ID, err))
				continue
			}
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
	if err := d.tell(ctx, v, now); err != nil {
		errs = append(errs, err)
	}

	// The sessions: pending actions, failed starts, stops.
	wakes := map[string]bool{} // the sessions that have a task that is ready again: no stop
	for _, w := range v.Wake {
		wakes[w.Session] = true
	}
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
			if err := d.stop(ctx, sv.ID, s, "its backend ended"); err != nil {
				errs = append(errs, err)
			}
		}
		// The role is stopped (a pause with the mode now, or the budget): its running sessions stop. Each keeps its
		// task (the service holds the lease), and rule 2 wakes it when the role runs again.
		if v.Halt[sv.Role] != "" && sv.Registered && now.Sub(s.haltAt) >= HaltRepeat {
			s.haltAt = now
			if err := d.stop(ctx, sv.ID, s, v.Halt[sv.Role]); err != nil {
				errs = append(errs, err)
			}
		}
		// The title of a session that holds a task names the task, so that the user can find it in the app.
		if sv.Registered && sv.Title != "" && s.title != sv.Title {
			s.title = sv.Title
			if err := d.Happier.SetTitle(ctx, sv.ID, sv.Title); err != nil {
				d.Log.Warn("dispatch: session title", "session", sv.ID, "err", err)
			}
		}
		// A finished session stops when its turn ended (the hook Stop), so that it can write its last message: a
		// stop in the middle of a turn shows an error in the app. Without a Stop hook it stops after FinishGrace.
		rc := v.Roles[sv.Role]
		turnOver := sv.LimitReached || !sv.IdleSince.IsZero() || now.Sub(sv.LastSeen) >= d.finishGrace()
		if s.managed && sv.Registered && len(sv.Holds) == 0 && s.actionAt.IsZero() && !wakes[sv.ID] && turnOver &&
			(sv.LimitReached || (rc.TasksPerSession > 0 && sv.Held >= rc.TasksPerSession)) {
			s.finished = true
			if err := d.stop(ctx, sv.ID, s, "its work is finished"); err != nil {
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

	// The ended sessions that no task waits for leave the list of the app.
	var archived []string
	for _, a := range v.Archive {
		if d.archiveFails[a.ID] >= ArchiveFails {
			continue
		}
		if err := d.Happier.SetTitle(ctx, a.ID, a.Title); err != nil {
			d.Log.Debug("dispatch: session title", "session", a.ID, "err", err)
		}
		if err := d.Happier.Archive(ctx, a.ID); err != nil {
			if d.archiveFails == nil {
				d.archiveFails = map[string]int{}
			}
			d.archiveFails[a.ID]++
			d.Log.Warn("dispatch: session archive", "session", a.ID, "err", err)
			continue
		}
		archived = append(archived, a.ID)
		delete(d.sessions, a.ID)
	}
	if len(archived) > 0 {
		d.Log.Info("dispatch: archived", "project", v.Project, "sessions", len(archived))
		if err := d.Funnel.MarkArchived(v.Project, archived); err != nil {
			errs = append(errs, err)
		}
	}

	if b := v.Budget; b == nil {
		delete(d.budgetSent, v.Project)
	} else if d.budgetSent[v.Project] != b.Key() {
		d.budgetSent[v.Project] = b.Key()
		d.Log.Info("dispatch: the budget is reached", "project", v.Project, "why", b.Text(now))
		if notifyMode(v.PushModes[funnel.PushBudget]) {
			d.notify(ctx, "happiest: the budget is reached ("+v.Project+")", b.Text(now))
		}
	}

	if now.Before(v.ModelLimitUntil) {
		if !d.limitSent.Equal(v.ModelLimitUntil) {
			d.limitSent = v.ModelLimitUntil
			until := v.ModelLimitUntil.Format(time.RFC3339)
			switch {
			case v.ModelLimitReason != funnel.LimitUpstream:
				d.notify(ctx, "happiest: the daily limit of model requests is reached",
					"The dispatcher starts and wakes no session until "+until+".")
			case v.ModelLimitUntil.Sub(now) >= LimitNotifyMin && now.Sub(d.upstreamSent) >= time.Hour:
				// One notification in an hour: without a reset time of the provider the limit is a guess that
				// repeats.
				d.upstreamSent = now
				d.notify(ctx, "happiest: the usage limit of the model provider is reached",
					"The sessions wait. The dispatcher continues them at "+until+".")
			}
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
	if rc.Paused || v.Halt[role] != "" {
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

	// 1. A task that is ready again goes to the session that had it, also when the session reached
	// tasks_per_session and the dispatcher stopped it: its own task does not count.
	for _, w := range v.Wake {
		sv, ok := byID[w.Session]
		if w.Role != role || !ok || sv.Role != role || sv.LimitReached || pending(sv.ID) || len(sv.Holds) > 0 {
			continue
		}
		s := d.get(sv.ID, v.Project, role)
		if s.dead {
			continue
		}
		// A session that the dispatcher stopped in this run can still be registered in the view.
		if err := d.send(ctx, sv.ID, s, sv.Registered && !s.stopped, fmt.Sprintf(msgAgain, w.Task), sv.ToolCalls); err != nil {
			errs = append(errs, err)
			continue
		}
		s.finished = false
		if w.InWork {
			work--
		}
	}
	// 2. A session whose backend ended and that holds a task (a rollout of the daemon pod): wake it, so that it
	// keeps its task within the grace time.
	for _, id := range ids {
		sv := byID[id]
		// Not usable(): a session with one task for each session is at its limit while it holds that task.
		if sv.Registered || len(sv.Holds) == 0 || sv.Role != role || sv.LimitReached || pending(id) {
			continue
		}
		s := d.get(id, v.Project, role)
		if s.dead {
			continue
		}
		if err := d.send(ctx, id, s, false, fmt.Sprintf(msgResume, sv.Holds[0]), sv.ToolCalls); err != nil {
			errs = append(errs, err)
		}
	}

	// 2b. A session that holds a task and that the provider refused (the usage limit): the limit is over, so the
	// session continues. Its turn ended with the refusal, and nothing else starts a new turn.
	for _, id := range ids {
		sv := byID[id]
		if !sv.Registered || !sv.LimitWait || len(sv.Holds) == 0 || sv.Role != role || sv.LimitReached || pending(id) {
			continue
		}
		s := d.get(id, v.Project, role)
		if s.dead || s.finished {
			continue
		}
		if err := d.send(ctx, id, s, true, fmt.Sprintf(msgLimitOver, sv.Holds[0]), sv.ToolCalls); err != nil {
			errs = append(errs, err)
		}
	}

	// 3. The sessions that can take work: the registered usable sessions, and the started sessions that did not
	// register yet.
	// A session that holds a task runs, also when it cannot take more (tasks_per_session); so does a session that
	// the dispatcher woke and that did not register yet. They count for max_sessions.
	running, canTake := 0, 0
	for _, id := range ids {
		sv := byID[id]
		s := d.sessions[id]
		switch {
		case sv.Role != role || (s != nil && s.dead):
		case sv.Registered && usable(sv):
			running++
			canTake++
		case sv.Registered && len(sv.Holds) > 0, !sv.Registered && pending(id):
			running++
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
			Tag: "funnel-" + v.Project + "-" + role, Title: funnel.StartTitle(role), Env: map[string]string{TicketEnv: tk},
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
