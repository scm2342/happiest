package funnel

import (
	"context"
	"slices"
	"strings"
	"time"
)

// The part of the service for the dispatcher (plan 06, "The dispatcher"; step F3). The dispatcher is a trusted
// local client (role human). It does not follow single events: it reads the state (DispatchView) each time the state
// changes (Changed), so that a restart of the dispatcher or of the service loses nothing.

// Local operations for the dispatcher.
const (
	OpDispatchView = "dispatch_view"
	OpNotified     = "notified"
	OpPushed       = "pushed"
	OpArchived     = "archived"
	OpStartTold    = "start_told"
	OpProjects     = "projects"
)

// DefaultPermissionMode is the permission mode of a session of a worker role that the dispatcher starts (question
// 70): the mode of Happier that approves each request.
const DefaultPermissionMode = "yolo"

// DefaultBackendID is the one backend entry in Happier (question 80); the daemon makes it (question 81).
const DefaultBackendID = "happiest"

// BackendIDFor is the ID of the backend entry that the dispatcher starts a session of the role with: the one entry
// `happiest`, or an override in the configuration of the role (backend_id; only for a test or a special entry). The
// role comes from the ticket, not from the entry.
func (rc RoleConfig) BackendIDFor(string) string {
	if rc.BackendID != "" {
		return rc.BackendID
	}
	return DefaultBackendID
}

// PermissionModeFor is the permission mode of the role, with the default of question 70.
func (rc RoleConfig) PermissionModeFor() string {
	if rc.PermissionMode != "" {
		return rc.PermissionMode
	}
	return DefaultPermissionMode
}

// SessionView is one session of the funnel, as the dispatcher sees it.
type SessionView struct {
	ID         string    `json:"id"`
	Role       string    `json:"role"`
	Registered bool      `json:"registered"`
	GoneAt     time.Time `json:"gone_at,omitzero"`
	LastSeen   time.Time `json:"last_seen,omitzero"`
	// ToolCalls counts the calls of tools of the funnel since the start of the service. A session that ends with
	// no call is a failed start.
	ToolCalls int `json:"tool_calls"`
	// Held counts the tasks that the session held (for tasks_per_session); Holds are the tasks it holds now.
	Held  int      `json:"held"`
	Holds []string `json:"holds,omitempty"`
	// IdleSince: the last turn of a session of the user ended then, and nothing came after it. Zero: a turn
	// runs, or the service does not know (after its restart, until the next turn ends).
	IdleSince time.Time `json:"idle_since,omitzero"`
	// LimitWait: the provider refused a model request of the session, and nothing of the session passed after it.
	LimitWait bool `json:"limit_wait,omitempty"`
	// LimitReached: happiest-proxy refused a model request of this session (the limit of each session).
	LimitReached bool `json:"limit_reached,omitempty"`
	// Title is the title that the session has in Happier while it holds a task: the role, the task, the title of
	// the task. "": the dispatcher does not set a title.
	Title string `json:"title,omitempty"`
}

// ArchiveSession is a session of an agent that ended and that no task waits for: the dispatcher archives it in
// Happier, with this title.
type ArchiveSession struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// ArchiveBatch is the maximum of sessions in DispatchView.Archive.
const ArchiveBatch = 5

// StartTitle is the title of a new session of a worker role, until it has a task. Each title of a session of the
// work funnel starts with the role.
func StartTitle(role string) string { return role + ": starting" }

// sessionTitle is the title of a session in Happier: its role, its tasks, and the title of the first task.
func sessionTitle(role string, tasks []*Task) string {
	if len(tasks) == 0 {
		return role + ": no task"
	}
	ids := make([]string, 0, len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.ID)
	}
	if len(ids) > 3 {
		ids = append(ids[:3], "…")
	}
	return cut(role+" "+strings.Join(ids, " ")+": "+tasks[0].Title, 70)
}

// tasksOf gives the tasks that a session worked on, in the order of their IDs.
func tasksOf(st *store, id string) []*Task {
	var out []*Task
	for _, tid := range sortedKeys(st.tasks) {
		t := st.tasks[tid]
		if slices.Contains(t.Sessions, id) || holds(t.Lease, id) || holds(t.ReviewLease, id) || t.SubmittedBy == id ||
			t.IntegratedBy == id {
			out = append(out, t)
		}
	}
	return out
}

// toArchive gives the sessions of the worker roles that the dispatcher archives now: the session ended before the
// time of archive_sessions, it is not archived, and no task that is not done can come back to it.
func (s *Service) toArchive(st *store, now time.Time) []ArchiveSession {
	after := st.cfg.ArchiveSessions
	if after == "" {
		after = ArchiveDefault
	}
	wait, err := time.ParseDuration(after)
	if after == "off" || err != nil {
		return nil
	}
	var out []ArchiveSession
	for _, id := range sortedKeys(st.roles) {
		if !slices.Contains(WorkerRoles, st.roles[id]) || st.archived[id] || s.registered[id] {
			continue
		}
		// The end of a session is not known after a restart of the service: then the start of the service counts.
		ended := s.started
		if g, ok := s.goneAt[id]; ok {
			ended = g
		}
		if now.Sub(ended) < wait {
			continue
		}
		tasks := tasksOf(st, id)
		open := false
		for _, t := range tasks {
			if t.State != StateDone && t.State != StateCancelled &&
				(st.roles[id] != RoleVerifier || holds(t.ReviewLease, id)) {
				open = true
			}
		}
		if open {
			continue
		}
		if out = append(out, ArchiveSession{ID: id, Title: sessionTitle(st.roles[id], tasks)}); len(out) == ArchiveBatch {
			break
		}
	}
	return out
}

// MarkArchived records that the dispatcher archived these sessions in Happier (one commit). Only the role human.
func (s *Service) MarkArchived(c Caller, ids []string) error {
	return s.do(c, OpArchived, func(t *tx) error {
		if t.st.archived == nil {
			t.st.archived = map[string]bool{}
		}
		for _, id := range ids {
			if t.st.roles[id] == "" {
				return refused("no session %s", id)
			}
			t.st.archived[id] = true
		}
		t.ids = append(t.ids, ids...)
		return t.st.writeArchived()
	})
}

// WakeTask is a ready task that a known session had before: the dispatcher sends a message to that session.
// InWork says if the task also counts in DispatchView.Work.
type WakeTask struct {
	Task    string `json:"task"`
	Role    string `json:"role"`
	Session string `json:"session"`
	InWork  bool   `json:"in_work"`
}

// NotifyQuestion is an open blocking question that the user did not get a notification for.
type NotifyQuestion struct {
	ID   string `json:"id"`
	Item string `json:"item,omitempty"`
	Text string `json:"text"`
	// Blocking is set in the list Push.
	Blocking bool `json:"blocking,omitempty"`
}

// DoneTask is a task in the state done.
type DoneTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Activity says if work runs in a project, and what waits when no work runs.
type Activity struct {
	// Running counts the tasks that a session holds; Startable the tasks that a session can get with next_item.
	// No work runs when the two are 0.
	Running   int `json:"running"`
	Startable int `json:"startable"`
	// Open counts the tasks that are not done and not cancelled.
	Open int `json:"open"`
	// Blocking are the open blocking questions; Human the ready tasks of the user; Draft counts the tasks in draft
	// (also the queued tasks); PausedRoles are the paused roles that have a ready task.
	Blocking    []string `json:"blocking,omitempty"`
	Human       []string `json:"human,omitempty"`
	Draft       int      `json:"draft,omitempty"`
	PausedRoles []string `json:"paused_roles,omitempty"`
	// NextRelease is the planned release that the user can activate now.
	NextRelease *NextRelease `json:"next_release,omitempty"`
}

// Busy says if work runs or can start.
func (a Activity) Busy() bool { return a.Running > 0 || a.Startable > 0 }

// DispatchView is the state of one project for the dispatcher.
type DispatchView struct {
	Gen     uint64                `json:"gen"`
	Project string                `json:"project"`
	Roles   map[string]RoleConfig `json:"roles"`
	// Work counts, for each worker role, the tasks that a new session of the role can get with next_item.
	Work     map[string]int `json:"work"`
	Sessions []SessionView  `json:"sessions"`
	Wake     []WakeTask     `json:"wake,omitempty"`
	// Archive are the ended sessions that the dispatcher archives in Happier now.
	Archive   []ArchiveSession `json:"archive,omitempty"`
	Questions []NotifyQuestion `json:"questions,omitempty"`
	// Push are the open questions that no session of the role inbox got a message for.
	Push []NotifyQuestion `json:"push,omitempty"`
	// PushModes is the mode of each event (Config.PushModes).
	PushModes map[string]string `json:"push_modes"`
	// Activity is for the event idle; Done are the tasks in the state done, for the event task_done.
	Activity Activity   `json:"activity"`
	Done     []DoneTask `json:"done,omitempty"`
	// Started are the releases that auto mode started, for the event release_started. ProgressEvery is the time between
	// two progress reports (0: off); ProgressMark changes when there is progress to report.
	Started       []StartedRelease `json:"started,omitempty"`
	ProgressEvery time.Duration    `json:"progress_every,omitempty"`
	ProgressMark  string           `json:"progress_mark,omitempty"`
	// ModelLimitUntil: happiest-proxy refused a model request because of the daily limit; no session starts before.
	ModelLimitUntil  time.Time `json:"model_limit_until,omitzero"`
	ModelLimitReason string    `json:"model_limit_reason,omitempty"`
	// Halt has the worker roles whose running sessions the dispatcher stops, with the reason (HaltPause,
	// HaltBudget). Budget is the stop because of the budget.
	Halt   map[string]string `json:"halt,omitempty"`
	Budget *BudgetStop       `json:"budget,omitempty"`
}

// bump changes the generation (the mutex is held).
func (s *Service) bump() {
	s.gen++
	close(s.changed)
	s.changed = make(chan struct{})
}

// Generation is the generation of the state now.
func (s *Service) Generation() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

// WaitChange waits until the generation is not since, or ctx ends. It gives the generation then.
func (s *Service) WaitChange(ctx context.Context, since uint64) uint64 {
	for {
		s.mu.Lock()
		gen, ch := s.gen, s.changed
		s.mu.Unlock()
		if gen != since {
			return gen
		}
		select {
		case <-ctx.Done():
			return gen
		case <-ch:
		}
	}
}

// The reasons of SetModelLimit for the provider (happiest-proxy, LimitUpstream and LimitCleared there).
const (
	LimitUpstream = "limit_upstream"
	LimitCleared  = "limit_cleared"
)

// SetModelLimit records a refusal of happiest-proxy because of a limit of the model requests: limit_day stops all
// roles until until; limit_session marks the session.
func (s *Service) SetModelLimit(reason, session string, until time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch reason {
	case "limit_day":
		if until.After(s.limitUntil) {
			s.limitUntil, s.limitReason = until, reason
		}
	case "limit_session":
		if session != "" {
			s.limitSessions[session] = true
		}
	case LimitUpstream:
		// The provider refused a request (the usage limit of the subscription): all roles stop until the reset time.
		// The last answer of the provider counts, also when it is earlier.
		if s.limitReason != "limit_day" || !s.now().Before(s.limitUntil) {
			s.limitUntil, s.limitReason = until, reason
		}
		if session != "" {
			s.limitWait[session] = true
		}
	case LimitCleared:
		// A request passed: the limit of the provider is over, also before the reset time that it gave.
		// The idle time of the leases of the waiting sessions starts now: without this the next sweep ends them
		// ("the session made no call") before the sessions make their first call.
		delete(s.limitWait, session)
		if s.limitReason == LimitUpstream {
			now := s.now()
			if session != "" {
				s.lastSeen[session] = now
			}
			for id := range s.limitWait {
				s.lastSeen[id] = now
			}
			s.limitUntil, s.limitReason = time.Time{}, ""
		}
	default:
		return
	}
	s.bump()
}

// DispatchView gives the state of the project of the caller for the dispatcher. Only the role human.
func (s *Service) DispatchView(c Caller) (DispatchView, error) {
	var v DispatchView
	if c.Role != RoleHuman {
		return v, refused("only a trusted local client reads the dispatch view")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.open(c.Project)
	if err != nil {
		return v, err
	}
	if err := s.sweep(st); err != nil {
		return v, err
	}
	now := s.now()
	t := &tx{s: s, st: st, c: c, now: now}
	v.Gen, v.Project = s.gen, c.Project
	v.Roles = map[string]RoleConfig{}
	for _, r := range WorkerRoles {
		v.Roles[r] = st.cfg.Roles[r]
	}
	v.Roles[RoleInbox] = st.cfg.Roles[RoleInbox]
	v.Work = map[string]int{}
	for _, id := range sortedKeys(st.tasks) {
		task := st.tasks[id]
		for _, r := range WorkerRoles {
			if g := t.candidate(task, r, ""); g != groupNone {
				v.Work[r]++
			}
		}
	}
	// The sessions: the sessions of the project from the registry, and each session that holds a task or had a
	// task that is ready now (also after a restart of the service, when the registry info is lost).
	sessions := map[string]*SessionView{}
	add := func(id, role string) *SessionView {
		if id == "" {
			return nil
		}
		sv, ok := sessions[id]
		if !ok {
			sv = &SessionView{ID: id, Role: role, Registered: s.registered[id], GoneAt: s.goneAt[id],
				LastSeen: s.lastSeen[id], ToolCalls: s.toolCalls[id], Held: t.countHeld(id),
				LimitReached: s.limitSessions[id], IdleSince: s.idleAt[id], LimitWait: s.limitWait[id]}
			sessions[id] = sv
		}
		if sv.Role == "" {
			sv.Role = role
		}
		return sv
	}
	for id, si := range s.info {
		if si.Project == c.Project {
			add(id, si.Role)
		}
	}
	for _, id := range sortedKeys(st.tasks) {
		task := st.tasks[id]
		role := task.Role
		if task.Lease != nil {
			add(task.Lease.Session, role).Holds = append(sessions[task.Lease.Session].Holds, task.ID)
		}
		if task.ReviewLease != nil {
			add(task.ReviewLease.Session, RoleVerifier).Holds = append(sessions[task.ReviewLease.Session].Holds,
				task.ID)
		}
		if task.State == StateReady && task.LastSession != "" && slices.Contains(WorkerRoles, role) {
			if t.candidate(task, role, task.LastSession) != groupNone {
				add(task.LastSession, role)
				v.Wake = append(v.Wake, WakeTask{Task: task.ID, Role: role, Session: task.LastSession,
					InWork: t.candidate(task, role, "") != groupNone})
			}
		}
	}
	for _, id := range sortedKeys(sessions) {
		sv := sessions[id]
		if len(sv.Holds) > 0 && slices.Contains(WorkerRoles, sv.Role) {
			var held []*Task
			for _, tid := range sv.Holds {
				held = append(held, st.tasks[tid])
			}
			sv.Title = sessionTitle(sv.Role, held)
		}
		if sv.Role == RoleUpdates {
			sv.Title = RoleUpdates + ": " + c.Project
		}
		v.Sessions = append(v.Sessions, *sv)
	}
	v.Archive = s.toArchive(st, now)
	v.PushModes = st.cfg.PushModes()
	for _, r := range WorkerRoles {
		v.Activity.Startable += v.Work[r]
	}
	for _, id := range sortedKeys(st.tasks) {
		task := st.tasks[id]
		switch task.State {
		case StateDone:
			v.Done = append(v.Done, DoneTask{ID: task.ID, Title: task.Title})
			continue
		case StateCancelled:
			continue
		}
		v.Activity.Open++
		if task.Lease != nil || task.ReviewLease != nil {
			v.Activity.Running++
		}
		switch {
		case task.State == StateDraft:
			v.Activity.Draft++
		case task.State == StateReady && task.Role == RoleHuman:
			v.Activity.Human = append(v.Activity.Human, task.ID)
		case task.State == StateReady && st.cfg.Roles[task.Role].Paused && !slices.Contains(v.Activity.PausedRoles, task.Role):
			v.Activity.PausedRoles = append(v.Activity.PausedRoles, task.Role)
		}
	}
	v.Activity.NextRelease = nextRelease(st)
	v.Started = startedReleases(st)
	v.ProgressEvery, v.ProgressMark = st.cfg.ProgressEvery(), progressMark(st)
	for _, id := range sortedKeys(st.questions) {
		q := st.questions[id]
		if q.State == QOpen && q.Blocking && !q.Notified {
			v.Questions = append(v.Questions, NotifyQuestion{ID: q.ID, Item: q.Item, Text: q.Text})
		}
		if q.State == QOpen && q.Blocking {
			v.Activity.Blocking = append(v.Activity.Blocking, q.ID)
		}
		if q.State == QOpen && !q.Pushed {
			v.Push = append(v.Push, NotifyQuestion{ID: q.ID, Item: q.Item, Text: q.Text, Blocking: q.Blocking})
		}
	}
	if now.Before(s.limitUntil) {
		v.ModelLimitUntil, v.ModelLimitReason = s.limitUntil, s.limitReason
	}
	v.Budget = s.budgetStop(st, now)
	for _, r := range WorkerRoles {
		if why := s.frozen(st, r, now); why != "" {
			if v.Halt == nil {
				v.Halt = map[string]string{}
			}
			v.Halt[r] = why
		}
	}
	return v, nil
}

// MarkNotified records that the user got a notification for these questions (one commit). Only the role human.
func (s *Service) MarkNotified(c Caller, ids []string) error {
	return s.markQuestions(c, OpNotified, ids, func(q *Question) *bool { return &q.Notified })
}

// MarkPushed records that a session of the role inbox got a message about these questions (one commit). Only the
// role human.
func (s *Service) MarkPushed(c Caller, ids []string) error {
	return s.markQuestions(c, OpPushed, ids, func(q *Question) *bool { return &q.Pushed })
}

func (s *Service) markQuestions(c Caller, op string, ids []string, flag func(*Question) *bool) error {
	return s.do(c, op, func(t *tx) error {
		for _, id := range ids {
			q, ok := t.st.questions[id]
			if !ok {
				return refused("no question %s", id)
			}
			if *flag(q) {
				continue
			}
			*flag(q) = true
			if err := t.save(q); err != nil {
				return err
			}
		}
		return nil
	})
}
