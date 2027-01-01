package funnel

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Caller is the identity of the caller of an operation. In F2 the proxy sets it from its registry for a session; the
// terminal and the dispatcher are trusted local clients with the role human.
type Caller struct {
	User    string
	Session string
	Role    string
	Project string
}

// Clock gives the time. Tests use a fake clock.
type Clock interface{ Now() time.Time }

type realClock struct{}

func (realClock) Now() time.Time { return time.Now().UTC() }

// Operation names. They are the names of the MCP tools of F2; "config" and "sweep" are only for the role human.
const (
	OpNextItem          = "next_item"
	OpHeartbeat         = "heartbeat"
	OpAsk               = "ask"
	OpProposeAmendment  = "propose_amendment"
	OpSubmit            = "submit"
	OpApprove           = "approve"
	OpReject            = "reject"
	OpIntegrated        = "integrated"
	OpIntegrationFailed = "integration_failed"
	OpReportCheck       = "report_check"
	OpGetItem           = "get_item"
	OpListItems         = "list_items"
	OpCreateItem        = "create_item"
	OpUpdateItem        = "update_item"
	OpMarkReady         = "mark_ready"
	OpAnswer            = "answer"
	OpComplete          = "complete"
	OpCancel            = "cancel"
	OpConfig            = "config"
	OpSetModel          = "set_model"
	OpSetPush           = "set_push"
	OpPause             = "pause"
	OpSetBudget         = "budget"
	OpSessions          = "sessions"
	OpPublish           = "publish"
	OpSettings          = "settings"
	OpProgress          = "progress"
	OpSweep             = "sweep"
)

var workerTools = []string{OpNextItem, OpHeartbeat, OpAsk, OpProposeAmendment, OpSubmit, OpGetItem, OpListItems}

// May is the list of operations of each role (plan 06, the table of the `may` lists). The service enforces it.
var May = map[string][]string{
	RoleImplementer: workerTools,
	RoleVerifier: {OpNextItem, OpHeartbeat, OpAsk, OpApprove, OpReject, OpIntegrated, OpIntegrationFailed, OpReportCheck,
		OpGetItem, OpListItems},
	RoleSpec: append(slices.Clone(workerTools), OpCreateItem, OpUpdateItem, OpMarkReady),
	RoleInbox: {OpListItems, OpGetItem, OpCreateItem, OpUpdateItem, OpMarkReady, OpAnswer, OpComplete, OpCancel, OpInbox,
		OpRoadmap, OpSetModel, OpSetPush, OpPause, OpSetBudget, OpSessions, OpPublish, OpSettings,
		OpProgress, OpStartUpdates},
	RoleUpdates: {OpProgress, OpSessions, OpRoadmap, OpListItems, OpGetItem},
	RoleHuman: {OpListItems, OpGetItem, OpCreateItem, OpUpdateItem, OpMarkReady, OpAnswer, OpComplete, OpCancel, OpConfig,
		OpSweep, OpNotified, OpPushed, OpArchived, OpInbox, OpRoadmap, OpSetModel, OpSetPush, OpPause,
		OpSetBudget, OpSessions, OpSettings, OpProgress, OpStartTold},
}

// ErrRefused is the error of an operation that the role of the caller may not do, or that the state refuses.
var ErrRefused = errors.New("refused")

func refused(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, args...))
}

// Service is happiest-funnel: the only writer of the state of the projects of one user.
type Service struct {
	stateDir string
	clock    Clock
	mu       sync.Mutex
	projects map[string]*store

	// The sessions, only in memory (plan 06, "Leases"). F2 fills them from the registry of happiest-proxy.
	started    time.Time
	registered map[string]bool
	goneAt     map[string]time.Time
	lastSeen   map[string]time.Time
	// idleAt: the time of the last Stop hook of a session of the user, when nothing came after it (no prompt,
	// no tool call, no start). The dispatcher sends new questions only to such a session.
	idleAt map[string]time.Time
	// limitWait: the provider refused a model request of the session (the usage limit), and no request or call of
	// the session passed after it. The dispatcher sends such a session a message when the limit is over.
	limitWait map[string]bool
	delivered map[string]map[string]bool
	// blocks counts the Stop blocks of a session since its last other call (the loop guard).
	blocks map[string]int

	// For the dispatcher (step F3): the role and the project of each session from the registry of happiest-proxy,
	// the number of tool calls of each session (a failed start has none), the refusals of the model limits, and a
	// generation that changes with each change of the state (Changed).
	info          map[string]SessionInfo
	toolCalls     map[string]int
	limitUntil    time.Time
	limitReason   string
	limitSessions map[string]bool
	// usage is the last usage of each window of the provider that happiest-proxy read (the budget).
	usage map[string]UsageWindow
	// spend is the count of the tokens of each project (tokens.go), with a file for each.
	spend map[string]*Spend
	// wasFrozen: the roles of a project (project/role) whose sessions were stopped at the last sweep.
	wasFrozen map[string]bool
	gen       uint64
	changed   chan struct{}
	// tickets of the dispatcher (roles.go), only in memory: a lost ticket is a failed start.
	tickets map[string]ticket
}

// SessionInfo is the role and the project of a session, from the registration in happiest-proxy.
type SessionInfo struct {
	ID      string `json:"id"`
	Role    string `json:"role,omitempty"`
	Project string `json:"project,omitempty"`
}

// New makes a service on a state directory: one git repository for each project, <stateDir>/<project>.
func New(stateDir string, clock Clock) *Service {
	if clock == nil {
		clock = realClock{}
	}
	return &Service{stateDir: stateDir, clock: clock, projects: map[string]*store{}, started: clock.Now(),
		registered: map[string]bool{}, goneAt: map[string]time.Time{}, lastSeen: map[string]time.Time{},
		idleAt: map[string]time.Time{}, limitWait: map[string]bool{},
		delivered: map[string]map[string]bool{}, blocks: map[string]int{}, info: map[string]SessionInfo{},
		toolCalls: map[string]int{}, limitSessions: map[string]bool{}, changed: make(chan struct{}),
		tickets: map[string]ticket{}, usage: map[string]UsageWindow{}, spend: map[string]*Spend{}, wasFrozen: map[string]bool{}}
}

func (s *Service) now() time.Time { return s.clock.Now().UTC() }

// Init makes a new project with the default configuration. Only the role human.
func (s *Service) Init(c Caller, project, owner string) error {
	if c.Role != RoleHuman {
		return refused("only the user makes a project")
	}
	if !projectName.MatchString(project) {
		return fmt.Errorf("project name %q: use a-z, 0-9, '.', '_', '-'", project)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := initStore(filepath.Join(s.stateDir, project), DefaultConfig(project, owner))
	if err != nil {
		return err
	}
	c.Project = project
	if err := st.commit("init", []string{project}, c); err != nil {
		return err
	}
	s.projects[project] = st
	return nil
}

func (s *Service) open(project string) (*store, error) {
	if st, ok := s.projects[project]; ok {
		return st, nil
	}
	if !projectName.MatchString(project) {
		return nil, fmt.Errorf("project name %q", project)
	}
	st, err := openStore(filepath.Join(s.stateDir, project))
	if err != nil {
		return nil, err
	}
	s.projects[project] = st
	return st, nil
}

// tx is one operation on one project: all changes go into one commit.
type tx struct {
	s   *Service
	st  *store
	c   Caller
	now time.Time
	ids []string
}

func (t *tx) save(items ...any) error {
	for _, it := range items {
		if task, ok := it.(*Task); ok && task.State == StateDone && task.DoneAt.IsZero() {
			task.DoneAt = t.now
		}
		if err := t.st.put(it); err != nil {
			return err
		}
		var id string
		switch v := it.(type) {
		case *Task:
			id = v.ID
		case *Question:
			id = v.ID
		case *Release:
			id = v.ID
		}
		if !slices.Contains(t.ids, id) {
			t.ids = append(t.ids, id)
		}
	}
	return nil
}

func (t *tx) cfg() Config { return t.st.cfg }

// do runs one operation: the check of the role, a sweep of the leases, the operation, the evaluation of the
// releases, one commit. An error drops all changes of the operation.
func (s *Service) do(c Caller, op string, fn func(t *tx) error) error {
	if !slices.Contains(May[c.Role], op) {
		return refused("the role %q may not call %s", c.Role, op)
	}
	if c.Role != RoleHuman && c.Session == "" {
		return refused("a session without an ID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.open(c.Project)
	if err != nil {
		return err
	}
	if err := s.sweep(st); err != nil {
		return err
	}
	if c.Session != "" {
		s.signOfLife(c.Session)
		delete(s.blocks, c.Session)
		delete(s.idleAt, c.Session)
		delete(s.limitWait, c.Session)
		if c.Role != RoleHuman && op != OpSweep {
			s.toolCalls[c.Session]++
		}
	}
	defer s.bump()
	t := &tx{s: s, st: st, c: c, now: s.now()}
	if err := fn(t); err != nil {
		if rerr := st.rollback(); rerr != nil {
			return errors.Join(err, rerr)
		}
		return err
	}
	if err := t.evalQueued(); err != nil {
		_ = st.rollback()
		return err
	}
	if err := t.evalReleases(); err != nil {
		_ = st.rollback()
		return err
	}
	if err := st.commit(op, t.ids, c); err != nil {
		_ = st.rollback()
		return err
	}
	// The operation can end a stop of the sessions (pause with the mode off): the times of the leases start now.
	s.thaw(st, t.now)
	return nil
}

// SessionRegistered tells the service that happiest-proxy registered a session. A capability probe (no session ID)
// gets nothing.
func (s *Service) SessionRegistered(session string) {
	if session == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.registered[session] = true
	s.lastSeen[session] = s.now()
	delete(s.goneAt, session)
	s.bump()
}

// NoteSession records the role and the project of a session (the registration in happiest-proxy). A session
// without a role is not a session of the funnel; the service keeps nothing for it.
func (s *Service) NoteSession(si SessionInfo) {
	if si.ID == "" || si.Role == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if si.Role == RoleInbox { // the proxy does not know start_updates
		if st, err := s.open(si.Project); err == nil && st.roles[si.ID] == RoleUpdates {
			si.Role = RoleUpdates
		}
	}
	s.info[si.ID] = si
	s.bump()
}

// SessionGone tells the service that a session went away: its leases get the grace time.
func (s *Service) SessionGone(session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.registered, session)
	delete(s.idleAt, session)
	if _, ok := s.goneAt[session]; !ok {
		s.goneAt[session] = s.now()
	}
	s.bump()
}

// SyncSessions gives the list of the registered sessions, at the start of the service and when the proxy connects
// again. Each session with a lease that is not on the list gets the grace time.
func (s *Service) SyncSessions(project string, sessions []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.open(project)
	if err != nil {
		return err
	}
	now := s.now()
	s.registered = map[string]bool{}
	for _, id := range sessions {
		if id != "" {
			s.registered[id] = true
			delete(s.goneAt, id)
		}
	}
	for _, t := range st.tasks {
		for _, l := range []*Lease{t.Lease, t.ReviewLease} {
			if l != nil && !s.registered[l.Session] {
				if _, ok := s.goneAt[l.Session]; !ok {
					s.goneAt[l.Session] = now
				}
			}
		}
	}
	return nil
}

// Projects gives the names of the projects in the state directory.
func (s *Service) Projects() ([]string, error) {
	entries, err := os.ReadDir(s.stateDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && projectName.MatchString(e.Name()) {
			if _, err := os.Stat(filepath.Join(s.stateDir, e.Name(), configPath)); err == nil {
				out = append(out, e.Name())
			}
		}
	}
	return out, nil
}

// SyncAll gives the complete list of the registered sessions of all projects (happiest-proxy sends it when it
// connects to the service, also after a restart of the proxy). Each lease of a session that is not on the list gets
// the grace time.
func (s *Service) SyncAll(sessions []string) error {
	projects, err := s.Projects()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.registered = map[string]bool{}
	for _, id := range sessions {
		if id != "" {
			s.registered[id] = true
			delete(s.goneAt, id)
		}
	}
	defer s.bump()
	for _, p := range projects {
		st, err := s.open(p)
		if err != nil {
			return err
		}
		for _, t := range st.tasks {
			for _, l := range []*Lease{t.Lease, t.ReviewLease} {
				if l != nil && !s.registered[l.Session] {
					if _, ok := s.goneAt[l.Session]; !ok {
						s.goneAt[l.Session] = now
					}
				}
			}
		}
	}
	return nil
}

// Sweep ends the leases whose time is over. Each operation does it first; F2 also runs it on a timer.
func (s *Service) Sweep(c Caller) error {
	return s.do(c, OpSweep, func(*tx) error { return nil })
}

func (s *Service) seen(sess string, l *Lease) time.Time {
	last := s.started
	if l.Since.After(last) {
		last = l.Since
	}
	if v, ok := s.lastSeen[sess]; ok && v.After(last) {
		last = v
	}
	return last
}

// leaseOver says if a lease ended, and why.
func (s *Service) leaseOver(cfg Config, l *Lease, now time.Time, frozen bool) (bool, string) {
	// The sessions of the role are stopped (a pause of the user, or the budget): the lease waits.
	if frozen {
		return false, ""
	}
	if g, ok := s.goneAt[l.Session]; ok && now.Sub(g) >= cfg.duration(cfg.Leases.Grace) {
		return true, "the session went away"
	}
	// A session that waits for the end of a limit of the provider makes no call: its idle time starts at that end.
	seen := s.seen(l.Session, l)
	if s.limitWait[l.Session] && s.limitUntil.After(seen) {
		seen = s.limitUntil
	}
	if now.Sub(seen) >= cfg.duration(cfg.Leases.Idle) {
		return true, "the session made no call"
	}
	return false, ""
}

func (s *Service) sweep(st *store) error {
	now := s.now()
	c := Caller{User: st.cfg.Owner, Session: "happiest-funnel", Role: "service", Project: st.cfg.Project}
	t := &tx{s: s, st: st, c: c, now: now}
	s.thaw(st, now)
	for _, id := range sortedKeys(st.tasks) {
		task := st.tasks[id]
		changed := false
		if task.Lease != nil {
			if over, why := s.leaseOver(st.cfg, task.Lease, now, s.frozen(st, task.Role, now) != ""); over {
				note := fmt.Sprintf("%s: the lease of %s ended (%s)", now.Format(time.RFC3339), task.Lease.Session, why)
				task.Notes = append(task.Notes, note)
				task.LastSession = task.Lease.Session
				task.Lease = nil
				task.ReadyAt = now
				if task.State == StateClaimed || task.State == StateInProgress {
					task.State = StateReady
				}
				changed = true
			}
		}
		if task.ReviewLease != nil {
			if over, why := s.leaseOver(st.cfg, task.ReviewLease, now, s.frozen(st, RoleVerifier, now) != ""); over {
				task.Notes = append(task.Notes, fmt.Sprintf("%s: the review lease of %s ended (%s)",
					now.Format(time.RFC3339), task.ReviewLease.Session, why))
				task.ReviewLease = nil
				changed = true
			}
		}
		if changed {
			if err := t.save(task); err != nil {
				_ = st.rollback()
				return err
			}
		}
	}
	if err := st.commit("sweep", t.ids, c); err != nil {
		_ = st.rollback()
		return err
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
