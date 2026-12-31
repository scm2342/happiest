package funnel

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// TaskSpec is the input of create_item for a task.
type TaskSpec struct {
	Title      string
	Body       string
	Kind       string
	Role       string
	Release    string
	Priority   int
	Severity   string
	Parent     string
	DependsOn  []string
	Acceptance []string
	ADRs       []string
	Checks     []string
	Aliases    []string
	Base       string
	Target     string
}

// ReleaseSpec is the input of create_item for a release.
type ReleaseSpec struct {
	Name          string
	Order         int
	Target        string
	ReleaseBranch string
	Body          string
	Aliases       []string
}

// Assignment is the answer of next_item, and the next task in the answer of other tools.
type Assignment struct {
	Task Task `json:"task"`
	// Body is the description of the task (the text of its file).
	Body string `json:"body,omitempty"`
	// EarlierFindings is the number of findings of earlier reviews, which are closed (for an implementer).
	EarlierFindings int    `json:"earlier_findings_closed,omitempty"`
	Branch          string `json:"branch"`
	Base            string `json:"base"`
	Target          string `json:"target"`
	Worktree        string `json:"worktree"`
	// Setup, Integrate and Cleanup are the exact commands of happiest-task for the session (step F6): the worktree
	// of the task (for a review with the submitted commit) or of the check, the integration onto the target (for the
	// verifier), and the removal of the worktree. Checks are the commands of the level (config checks) and of the
	// task.
	Setup     string `json:"setup,omitempty"`
	Integrate string `json:"integrate,omitempty"`
	Cleanup   string `json:"cleanup,omitempty"`
	// Push is the command for a check: it makes sure that the checked commit is on the remote, for the user.
	Push   string   `json:"push,omitempty"`
	Checks []string `json:"checks,omitempty"`
	// Commit is the commit to check, for a verifier.
	Commit string `json:"commit,omitempty"`
	// Answers are the answered questions of the task, the newest last (a maximum of MaxAnswers): the session that
	// continues a task is often not the session that asked.
	Answers []TaskAnswer `json:"answers,omitempty"`
}

// MaxAnswers is the number of answers in an assignment.
const MaxAnswers = 5

// TaskAnswer is one answered question of a task.
type TaskAnswer struct {
	ID       string `json:"id"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Note     string `json:"note,omitempty"`
}

var kinds = []string{KindStep, KindFinding, KindSpike, KindCheck}

func (t *tx) task(id string) (*Task, error) {
	task, ok := t.st.tasks[id]
	if !ok {
		return nil, fmt.Errorf("no task %s", id)
	}
	return task, nil
}

// target is the target branch of a task: the target branch of its release, else its own, else the integration
// branch of the project.
func (t *tx) target(task *Task) string {
	if r, ok := t.st.releases[task.Release]; ok {
		return r.Target
	}
	if task.Target != "" {
		return task.Target
	}
	return t.cfg().IntegrationBranch
}

func (t *tx) newTask(spec TaskSpec, state string) (*Task, error) {
	if spec.Title == "" {
		return nil, fmt.Errorf("a task needs a title")
	}
	if spec.Kind == "" {
		spec.Kind = KindStep
	}
	if spec.Role == "" {
		spec.Role = RoleImplementer
	}
	if !slices.Contains(kinds, spec.Kind) && spec.Kind != KindRelease {
		return nil, fmt.Errorf("kind %q is not one of %v", spec.Kind, kinds)
	}
	if !isTaskRole(spec.Role) {
		return nil, fmt.Errorf("role %q cannot have a task", spec.Role)
	}
	if spec.Release != "" {
		if r, ok := t.st.releases[spec.Release]; !ok {
			return nil, fmt.Errorf("no release %s", spec.Release)
		} else if r.State == RelCancelled {
			return nil, refused("%s is cancelled", r.ID)
		}
	}
	if spec.Parent != "" {
		if _, ok := t.st.tasks[spec.Parent]; !ok {
			return nil, fmt.Errorf("no parent task %s", spec.Parent)
		}
	}
	if spec.Severity != "" && severityRank(spec.Severity) < 0 {
		return nil, fmt.Errorf("severity %q is not one of %v", spec.Severity, Severities)
	}
	if err := errors.Join(branchName("base", spec.Base), branchName("target", spec.Target)); err != nil {
		return nil, err
	}
	task := &Task{ID: t.st.nextID(TypeTask), Type: TypeTask, Title: spec.Title, Body: spec.Body, Kind: spec.Kind,
		Role: spec.Role, State: state, Owner: t.cfg().Owner, Release: spec.Release, Priority: spec.Priority,
		Severity: spec.Severity, Parent: spec.Parent, DependsOn: spec.DependsOn, Acceptance: spec.Acceptance,
		ADRs: spec.ADRs, Checks: spec.Checks, Aliases: spec.Aliases, Base: spec.Base, Target: spec.Target,
		Created: t.now}
	if state == StateReady {
		task.ReadyAt = t.now
	}
	t.st.tasks[task.ID] = task
	return task, t.save(task)
}

// branchName checks a value that the service gives to git as a branch name (the rules of git check-ref-format for
// a branch). A text with spaces, for example a description, is the usual mistake.
func branchName(field, v string) error {
	bad := func(why string) error {
		return fmt.Errorf("%s %q is not a git branch name (%s); a description belongs into body", field, v, why)
	}
	switch {
	case v == "":
		return nil
	case strings.HasPrefix(v, "-") || strings.HasPrefix(v, "/") || strings.HasSuffix(v, "/") ||
		strings.HasSuffix(v, ".") || strings.HasSuffix(v, ".lock") || v == "@":
		return bad("its start or its end")
	case strings.Contains(v, "..") || strings.Contains(v, "//") || strings.Contains(v, "@{") ||
		strings.Contains(v, "/.") || strings.HasPrefix(v, "."):
		return bad("a sequence that git does not permit")
	}
	for _, r := range v {
		if r <= ' ' || r == 0x7f || strings.ContainsRune("~^:?*[\\", r) {
			return bad("a space or a character that git does not permit")
		}
	}
	return nil
}

// CreateTask makes a task in the state draft.
func (s *Service) CreateTask(c Caller, spec TaskSpec) (Task, error) {
	var out Task
	err := s.do(c, OpCreateItem, func(t *tx) error {
		if spec.Kind == KindRelease {
			return refused("only the service makes the release task")
		}
		task, err := t.newTask(spec, StateDraft)
		if err == nil {
			out = *task
		}
		return err
	})
	return out, err
}

// CreateRelease makes a release in the state planned.
func (s *Service) CreateRelease(c Caller, spec ReleaseSpec) (Release, error) {
	var out Release
	err := s.do(c, OpCreateItem, func(t *tx) error {
		if spec.Name == "" {
			return fmt.Errorf("a release needs a name")
		}
		order := 0
		for _, r := range t.st.releases {
			if r.Name == spec.Name && r.State != RelCancelled {
				return fmt.Errorf("release %s exists already (%s)", spec.Name, r.ID)
			}
			if r.Order > order {
				order = r.Order
			}
		}
		if spec.Order == 0 {
			spec.Order = order + 1
		}
		if spec.Target == "" {
			spec.Target = t.cfg().IntegrationBranch
		}
		if spec.ReleaseBranch == "" {
			spec.ReleaseBranch = "main"
		}
		if err := errors.Join(branchName("target", spec.Target),
			branchName("release_branch", spec.ReleaseBranch)); err != nil {
			return err
		}
		r := &Release{ID: t.st.nextID(TypeRelease), Type: TypeRelease, Name: spec.Name, Order: spec.Order,
			Target: spec.Target, ReleaseBranch: spec.ReleaseBranch, State: RelPlanned, Owner: t.cfg().Owner,
			Aliases: spec.Aliases, Body: spec.Body, Created: t.now}
		t.st.releases[r.ID] = r
		out = *r
		return t.save(r)
	})
	return out, err
}

// ProposeAmendment stores a gap in a specification as a draft task of the role spec.
func (s *Service) ProposeAmendment(c Caller, target, change, rationale string) (Task, error) {
	var out Task
	err := s.do(c, OpProposeAmendment, func(t *tx) error {
		if target == "" || change == "" {
			return fmt.Errorf("an amendment needs a target and a change")
		}
		body := fmt.Sprintf("# Amendment of %s\n\nProposed by %s (%s).\n\n## Change\n\n%s\n\n## Rationale\n\n%s\n",
			target, t.c.Session, t.c.Role, change, rationale)
		task, err := t.newTask(TaskSpec{Title: "Amendment of " + target, Role: RoleSpec, Body: body}, StateDraft)
		if err != nil {
			return err
		}
		task.Amendment = target
		out = *task
		return t.save(task)
	})
	return out, err
}

// readyProblems is the Definition of Ready (plan 06). adrStatus is the status of each linked ADR that the caller
// reported from the integration branch. waits are the dependencies that are not done yet (and not cancelled): the
// only point that passes later without a new call.
func (t *tx) readyProblems(task *Task, adrStatus map[string]string) (p []string, waits []string) {
	if len(task.Acceptance) == 0 {
		p = append(p, "no acceptance criterion")
	}
	if task.Role == "" {
		p = append(p, "no role")
	}
	for _, d := range task.DependsOn {
		dep, ok := t.st.tasks[d]
		switch {
		case !ok:
			p = append(p, "depends on "+d+", which does not exist")
		case dep.State == StateCancelled:
			p = append(p, "depends on "+d+", which is cancelled")
		case dep.State != StateDone:
			waits = append(waits, d)
		}
	}
	if qs := t.openBlocking(task.ID); len(qs) > 0 {
		p = append(p, "open blocking questions: "+strings.Join(qs, ", "))
	}
	for _, a := range task.ADRs {
		if st := adrStatus[a]; !strings.EqualFold(st, "Accepted") {
			if st == "" {
				st = "not reported"
			}
			p = append(p, a+" is "+st)
		}
	}
	if task.Release != "" {
		if _, ok := t.st.releases[task.Release]; !ok {
			p = append(p, "release "+task.Release+" does not exist")
		}
	}
	return p, waits
}

// Marked is the answer of mark_ready: the task is ready (ok), or it is queued: it becomes ready when the tasks in
// WaitsFor are done.
type Marked struct {
	OK       bool     `json:"ok"`
	Queued   bool     `json:"queued,omitempty"`
	WaitsFor []string `json:"waits_for,omitempty"`
	Note     string   `json:"note,omitempty"`
}

// MarkReady moves a task from draft to ready when the Definition of Ready passes; else the error names each check
// that failed. When only dependencies are not done, the task is queued (Mark gives the details).
func (s *Service) MarkReady(c Caller, id string, adrStatus map[string]string) error {
	_, err := s.Mark(c, id, adrStatus)
	return err
}

// Mark is the tool mark_ready.
func (s *Service) Mark(c Caller, id string, adrStatus map[string]string) (Marked, error) {
	var out Marked
	err := s.do(c, OpMarkReady, func(t *tx) error {
		task, err := t.task(id)
		if err != nil {
			return err
		}
		if task.State != StateDraft {
			return refused("%s is %s, not draft", id, task.State)
		}
		p, waits := t.readyProblems(task, adrStatus)
		if len(p) > 0 {
			for _, w := range waits {
				p = append(p, "depends on "+w+", which is "+t.st.tasks[w].State)
			}
			return refused("%s is not ready: %s", id, strings.Join(p, "; "))
		}
		if len(waits) > 0 {
			task.Queued, task.QueuedADRs = true, adrStatus
			out = Marked{Queued: true, WaitsFor: waits, Note: id + " stays in draft; the service makes it ready " +
				"when " + strings.Join(waits, ", ") + " are done. No second call is necessary."}
			return t.save(task)
		}
		task.State, task.ReadyAt, task.Queued, task.QueuedADRs = StateReady, t.now, false, nil
		out = Marked{OK: true}
		return t.save(task)
	})
	if err == nil {
		if note := s.changeNote(c, id, nil); note != "" {
			out.Note = strings.TrimSpace(out.Note + " " + note)
		}
	}
	return out, err
}

// evalQueued runs after each operation: a queued task becomes ready when its last dependency is done and the other
// points of the Definition of Ready still pass. With another problem (for example a cancelled dependency or a new
// blocking question) it stays in draft, queued.
func (t *tx) evalQueued() error {
	for _, id := range sortedKeys(t.st.tasks) {
		task := t.st.tasks[id]
		if task.State != StateDraft || !task.Queued {
			continue
		}
		if p, waits := t.readyProblems(task, task.QueuedADRs); len(p) > 0 || len(waits) > 0 {
			continue
		}
		task.State, task.ReadyAt, task.Queued, task.QueuedADRs = StateReady, t.now, false, nil
		if err := t.save(task); err != nil {
			return err
		}
	}
	return nil
}

func holds(l *Lease, session string) bool { return l != nil && l.Session == session }

func (t *tx) assignment(task *Task) *Assignment {
	tgt := t.target(task)
	base := task.Base
	if base == "" {
		base = tgt
	}
	a := &Assignment{Task: *task, Body: task.Body, Branch: "happiest/" + task.ID, Base: base, Target: tgt,
		Worktree: WorkspacesRoot + "/" + t.cfg().Project + "/.w/" + task.ID}
	// The findings of earlier reviews are closed: the implementer gets only their number, the verifier gets them
	// for its review.
	if task.State != StateReview && task.State != StateApproved {
		a.EarlierFindings, a.Task.EarlierFindings = len(task.EarlierFindings), nil
	}
	switch task.State {
	case StateReview:
		a.Commit = task.SubmittedCommit
	case StateApproved:
		a.Commit = task.ApprovedCommit
	}
	if task.Kind == KindCheck {
		a.Commit = task.CheckCommit
	}
	for _, id := range sortedKeys(t.st.questions) {
		if q := t.st.questions[id]; q.Item == task.ID && q.State == QAnswered && q.Proposal == nil {
			a.Answers = append(a.Answers, TaskAnswer{ID: q.ID, Question: q.Text, Answer: q.Answer, Note: q.Note})
		}
	}
	if n := len(a.Answers); n > MaxAnswers {
		a.Answers = a.Answers[n-MaxAnswers:]
	}
	t.commands(task, a)
	return a
}

// WorkspacesRoot is the directory of the workspaces in a session pod; a project is the workspace of the same name.
const WorkspacesRoot = "/workspaces"

// commands fills the commands of happiest-task and the checks of an assignment (plan 06, "Code" and "Checks").
func (t *tx) commands(task *Task, a *Assignment) {
	from := "main"
	if r, ok := t.st.releases[task.Release]; ok && r.ReleaseBranch != "" {
		from = r.ReleaseBranch
	}
	checks := func(level string) []string {
		out := append([]string{}, t.cfg().Checks[level]...)
		return append(out, task.Checks...)
	}
	remove := "happiest-task remove " + shellQuote(a.Worktree)
	if task.Kind == KindCheck {
		commit := a.Commit
		if commit == "" {
			commit = a.Target // the check of the head of the target branch (question 74)
		}
		a.Setup = "happiest-task checkout --from " + shellQuote(from) + " " + shellQuote(a.Worktree) + " " +
			shellQuote(commit)
		a.Push = "happiest-task push " + shellQuote(a.Worktree) + " " + shellQuote(a.Target)
		a.Cleanup = remove
		a.Checks = append([]string{}, t.cfg().Checks["integration"]...)
		return
	}
	worktree := func(extra string) string {
		return "happiest-task worktree --from " + shellQuote(from) + extra + " " + shellQuote(a.Worktree) + " " +
			shellQuote(a.Branch) + " " + shellQuote(a.Base)
	}
	switch task.State {
	case StateReview, StateApproved:
		a.Setup = worktree(" --commit " + shellQuote(a.Commit))
		integration := WorkspacesRoot + "/" + t.cfg().Project + "/.w/_integration-" + strings.ReplaceAll(a.Target, "/", "-")
		a.Integrate = "happiest-task integrate --from " + shellQuote(from) + " --method " +
			shellQuote(t.cfg().IntegrationMethod) + " " + shellQuote(integration) + " " + shellQuote(a.Target) + " " +
			shellQuote(a.Commit) + " " + shellQuote(task.ID+": "+task.Title)
		a.Cleanup = remove
		a.Checks = checks("approve")
	default:
		a.Setup = worktree("")
		a.Checks = checks("submit")
	}
}

// shellQuote quotes a word for sh when it needs it.
func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=@+,", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// claim gives a task to the session of the caller.
func (t *tx) claim(task *Task) (*Assignment, error) {
	l := &Lease{Session: t.c.Session, Since: t.now}
	switch task.State {
	case StateReady:
		task.State, task.Lease = StateClaimed, l
		task.Branch = "happiest/" + task.ID
	case StateReview, StateApproved:
		task.ReviewLease = l
	default:
		return nil, fmt.Errorf("cannot claim %s in the state %s", task.ID, task.State)
	}
	if !slices.Contains(task.Sessions, t.c.Session) {
		task.Sessions = append(task.Sessions, t.c.Session)
	}
	return t.assignment(task), t.save(task)
}

// NextItem gives the caller its next task, or nil (plan 06, "Which task next_item gives").
func (s *Service) NextItem(c Caller) (*Assignment, error) {
	var out *Assignment
	err := s.do(c, OpNextItem, func(t *tx) error {
		var err error
		out, err = t.next()
		return err
	})
	return out, err
}

// next is next_item inside another operation (the answer of ask, submit, reject, integrated …).
func (t *tx) next() (*Assignment, error) {
	if !slices.Contains(WorkerRoles, t.c.Role) {
		return nil, nil
	}
	task := t.pick()
	if task == nil {
		return nil, nil
	}
	return t.claim(task)
}

// Heartbeat keeps a lease alive. The first heartbeat of a claimed task moves it to in_progress. The answer has the
// answers that arrived for the questions of the session.
type HeartbeatResult struct {
	State   string     `json:"state"`
	Answers []Question `json:"answers,omitempty"`
}

// Heartbeat is the tool heartbeat.
func (s *Service) Heartbeat(c Caller, id, note string) (HeartbeatResult, error) {
	var out HeartbeatResult
	err := s.do(c, OpHeartbeat, func(t *tx) error {
		task, err := t.task(id)
		if err != nil {
			return err
		}
		if !holds(task.Lease, c.Session) && !holds(task.ReviewLease, c.Session) {
			return refused("the session does not hold %s", id)
		}
		changed := false
		if task.State == StateClaimed && holds(task.Lease, c.Session) {
			task.State, changed = StateInProgress, true
		}
		if note != "" {
			task.Notes = append(task.Notes, fmt.Sprintf("%s %s: %s", t.now.Format("2006-01-02T15:04Z"), c.Session, note))
			changed = true
		}
		if changed {
			if err := t.save(task); err != nil {
				return err
			}
		}
		out.State = task.State
		out.Answers = t.s.undelivered(t.st, c.Session)
		return nil
	})
	return out, err
}

// undelivered gives the answered questions of a session that it did not get yet, and marks them as delivered (in
// memory: after a restart the session gets them again).
func (s *Service) undelivered(st *store, session string) []Question {
	if s.delivered[session] == nil {
		s.delivered[session] = map[string]bool{}
	}
	var out []Question
	for _, id := range sortedKeys(st.questions) {
		q := st.questions[id]
		if q.AskedBy == session && q.State == QAnswered && !s.delivered[session][id] {
			s.delivered[session][id] = true
			out = append(out, *q)
		}
	}
	return out
}

// Submit hands a task in progress to the review. The answer has the next task.
func (s *Service) Submit(c Caller, id, branch, commit, tests string) (*Assignment, error) {
	var out *Assignment
	err := s.do(c, OpSubmit, func(t *tx) error {
		task, err := t.task(id)
		if err != nil {
			return err
		}
		if !holds(task.Lease, c.Session) {
			return refused("the session does not hold %s", id)
		}
		if task.State != StateInProgress {
			return refused("%s is %s, not in_progress", id, task.State)
		}
		if task.Kind == KindCheck {
			return refused("%s is a check: use report_check", id)
		}
		if branch == "" || commit == "" || strings.TrimSpace(tests) == "" {
			return refused("submit needs the branch, the commit and a summary of the tests")
		}
		if err := commitHash(commit); err != nil {
			return err
		}
		// The findings of the last review are closed with this submit: the next review starts a new list.
		if len(task.Findings) > 0 {
			task.EarlierFindings = append(task.EarlierFindings, task.Findings...)
			task.Findings = nil
		}
		task.State, task.Lease = StateReview, nil
		task.Branch, task.SubmittedBy, task.SubmittedCommit, task.Tests = branch, c.Session, commit, tests
		task.ReviewLease = nil
		if err := t.save(task); err != nil {
			return err
		}
		out, err = t.next()
		return err
	})
	return out, err
}

// commitHash refuses a commit that is not a hash: the third run had "$(git rev-parse HEAD)" as a commit, and the
// verifier lost a review round on it.
func commitHash(v string) error {
	if !commitRe.MatchString(v) {
		return refused("commit %q is not a commit hash: give the characters that `git rev-parse HEAD` printed "+
			"(7 to 64 of 0-9 and a-f), not the command", v)
	}
	return nil
}

var commitRe = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// depsOpen gives the tasks that a task waits for: its dependencies that are not done, and for a task with Last the
// other open tasks of its release.
func (t *tx) depsOpen(task *Task) []string {
	var out []string
	for _, d := range task.DependsOn {
		if dep, ok := t.st.tasks[d]; ok && dep.State != StateDone && dep.State != StateCancelled {
			out = append(out, d)
		}
	}
	if task.Last {
		for _, id := range t.openLast(task) {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// openLast gives the open tasks of the release that a task with Last waits for. It does not wait for another task
// with Last, a task of the user, the check, the release task, or a task that itself waits for it (a circle).
func (t *tx) openLast(task *Task) []string {
	if task.Release == "" {
		return nil
	}
	var out []string
	for _, id := range sortedKeys(t.st.tasks) {
		o := t.st.tasks[id]
		if id == task.ID || o.Release != task.Release || o.Last || o.Role == RoleHuman || o.Kind == KindCheck ||
			o.Kind == KindRelease || o.State == StateDone || o.State == StateCancelled ||
			t.dependsOn(o, task.ID, map[string]bool{}) {
			continue
		}
		out = append(out, id)
	}
	return out
}

// dependsOn says if a task depends on the task id, also through other tasks.
func (t *tx) dependsOn(task *Task, id string, seen map[string]bool) bool {
	for _, d := range task.DependsOn {
		if d == id {
			return true
		}
		if dep, ok := t.st.tasks[d]; ok && !seen[d] {
			seen[d] = true
			if t.dependsOn(dep, id, seen) {
				return true
			}
		}
	}
	return false
}

// withWaits gives a copy of a task for an answer, with the tasks that it waits for when it is ready or queued. A
// ready task that waits looks as if a session could take it; next_item does not give it.
func (t *tx) withWaits(task *Task) Task {
	out := *task
	out.WaitsFor = nil
	if task.State == StateReady || (task.State == StateDraft && task.Queued) {
		out.WaitsFor = t.depsOpen(task)
	}
	return out
}

func sameCommit(a, b string) bool {
	if len(a) < 7 || len(b) < 7 {
		return a == b
	}
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func (t *tx) reviewed(id string, state string) (*Task, error) {
	task, err := t.task(id)
	if err != nil {
		return nil, err
	}
	if task.State != state {
		return nil, refused("%s is %s, not %s", id, task.State, state)
	}
	if !holds(task.ReviewLease, t.c.Session) {
		return nil, refused("the session has no review lease on %s", id)
	}
	return task, nil
}

// Approve accepts the commit of a task in review. The review lease stays for the integration.
func (s *Service) Approve(c Caller, id, commit string) error {
	return s.do(c, OpApprove, func(t *tx) error {
		task, err := t.reviewed(id, StateReview)
		if err != nil {
			return err
		}
		if task.SubmittedBy == c.Session {
			return refused("a session cannot approve its own task")
		}
		if !sameCommit(commit, task.SubmittedCommit) {
			return refused("%s: the checked commit %s is not the submitted commit %s", id, commit, task.SubmittedCommit)
		}
		task.State, task.ApprovedCommit = StateApproved, commit
		return t.save(task)
	})
}

// backToReady puts a task back to ready for the session that submitted it.
func (t *tx) backToReady(task *Task, finding string) {
	task.State, task.ReviewLease, task.Lease = StateReady, nil, nil
	task.LastSession, task.ReadyAt = task.SubmittedBy, t.now
	if finding != "" {
		task.Findings = append(task.Findings, finding)
	}
}

// Reject sends a task in review back to ready, with findings. The answer has the next task.
func (s *Service) Reject(c Caller, id string, findings []string) (*Assignment, error) {
	var out *Assignment
	err := s.do(c, OpReject, func(t *tx) error {
		task, err := t.reviewed(id, StateReview)
		if err != nil {
			return err
		}
		if len(findings) == 0 {
			return refused("reject needs findings")
		}
		t.backToReady(task, "")
		task.Findings = append(task.Findings, findings...)
		if err := t.save(task); err != nil {
			return err
		}
		out, err = t.next()
		return err
	})
	return out, err
}

// Integrated records the new commit of an approved task on the target branch: the task is done. The answer has the
// next task.
func (s *Service) Integrated(c Caller, id, commit string) (*Assignment, error) {
	var out *Assignment
	err := s.do(c, OpIntegrated, func(t *tx) error {
		task, err := t.reviewed(id, StateApproved)
		if err != nil {
			return err
		}
		if commit == "" {
			return refused("integrated needs the new commit")
		}
		if err := commitHash(commit); err != nil {
			return err
		}
		task.State, task.ReviewLease = StateDone, nil
		task.Integrated, task.IntegratedBy = commit, c.Session
		if err := t.save(task); err != nil {
			return err
		}
		if err := t.closeGuessed(); err != nil {
			return err
		}
		if r, ok := t.st.releases[task.Release]; ok {
			r.LastIntegration, r.LastIntegratedBy = commit, c.Session
			if err := t.save(r); err != nil {
				return err
			}
		}
		out, err = t.next()
		return err
	})
	return out, err
}

// IntegrationFailed sends an approved task back to ready, with the reason as a finding.
func (s *Service) IntegrationFailed(c Caller, id, reason string) (*Assignment, error) {
	var out *Assignment
	err := s.do(c, OpIntegrationFailed, func(t *tx) error {
		task, err := t.reviewed(id, StateApproved)
		if err != nil {
			return err
		}
		if reason == "" {
			return refused("integration_failed needs the reason")
		}
		t.backToReady(task, "integration failed: "+reason)
		if err := t.save(task); err != nil {
			return err
		}
		out, err = t.next()
		return err
	})
	return out, err
}

// ReportCheck ends a task of the kind check with its result. A failed check makes a task of the kind finding.
func (s *Service) ReportCheck(c Caller, id, commit string, passed bool, summary, remote string) (*Assignment, error) {
	var out *Assignment
	err := s.do(c, OpReportCheck, func(t *tx) error {
		task, err := t.task(id)
		if err != nil {
			return err
		}
		if task.Kind != KindCheck {
			return refused("%s is not a check", id)
		}
		if !holds(task.Lease, c.Session) || (task.State != StateClaimed && task.State != StateInProgress) {
			return refused("the session does not hold %s", id)
		}
		if commit == "" || summary == "" {
			return refused("report_check needs the commit and a summary")
		}
		if err := commitHash(commit); err != nil {
			return err
		}
		if passed && strings.TrimSpace(remote) == "" {
			// The user gets the release from the remote (question 104): a commit that is only in the workspace is no use.
			return refused("report_check of a passed check needs remote: run the command push of the task, and give the " +
				"value that it printed after \"remote\". If the push fails, call ask with the task as item and blocking true")
		}
		task.State, task.Lease = StateDone, nil
		task.CheckPassed, task.CheckSummary = &passed, summary
		task.Notes = append(task.Notes, fmt.Sprintf("%s %s: checked %s", t.now.Format("2006-01-02T15:04Z"), c.Session, commit))
		if err := t.save(task); err != nil {
			return err
		}
		if err := t.closeGuessed(); err != nil {
			return err
		}
		if r, ok := t.st.releases[task.Release]; ok && passed {
			switch {
			case r.LastIntegration == "" && task.CheckCommit == "":
				// The check of the head of the target branch (question 74): the reported commit is the release.
				r.CheckPassed, r.Remote = commit, strings.TrimSpace(remote)
			case r.LastIntegration != "" && sameCommit(commit, r.LastIntegration) &&
				sameCommit(task.CheckCommit, r.LastIntegration):
				r.CheckPassed, r.Remote = r.LastIntegration, strings.TrimSpace(remote)
			}
			if err := t.save(r); err != nil {
				return err
			}
		}
		if !passed {
			f, err := t.newTask(TaskSpec{Title: "The integration check failed on " + commit, Kind: KindFinding,
				Role: RoleImplementer, Release: task.Release, Parent: task.ID, Base: task.Base, Target: task.Target,
				Acceptance: []string{"The integration check passes", "Failure: " + summary}}, StateReady)
			if err != nil {
				return err
			}
			_ = f
		}
		out, err = t.next()
		return err
	})
	return out, err
}

// Complete ends a task of the role human with a result. For the release task, the release is then released.
func (s *Service) Complete(c Caller, id, result string) error {
	_, err := s.CompleteTask(c, id, result)
	return err
}

// Completed is the answer of complete.
type Completed struct {
	OK bool `json:"ok"`
	// NextRelease is the release that waits for its activation, after a release task.
	NextRelease *NextRelease `json:"next_release,omitempty"`
	Note        string       `json:"note,omitempty"`
}

// CompleteTask is the tool complete. After a release task the answer names the release that comes next.
func (s *Service) CompleteTask(c Caller, id, result string) (Completed, error) {
	out := Completed{}
	err := s.do(c, OpComplete, func(t *tx) error {
		task, err := t.task(id)
		if err != nil {
			return err
		}
		if task.Role != RoleHuman {
			return refused("%s has the role %s: only a task of the role human can be completed", id, task.Role)
		}
		if task.State != StateReady {
			return refused("%s is %s, not ready", id, task.State)
		}
		if strings.TrimSpace(result) == "" {
			return refused("complete needs a result")
		}
		task.State, task.Result = StateDone, result
		if err := t.save(task); err != nil {
			return err
		}
		if task.Kind == KindRelease {
			if err := t.released(task); err != nil {
				return err
			}
			if !t.cfg().ReleaseAuto {
				if out.NextRelease = nextRelease(t.st); out.NextRelease != nil {
					out.Note = "No release is active now, and the agents take no task of " + out.NextRelease.ID +
						" before it is active. Ask the user, with the button \"Activate " + out.NextRelease.ID +
						"\"; after the click call update_item with state active."
				}
			}
		}
		return nil
	})
	out.OK = err == nil
	return out, err
}

// Cancel ends a task in draft, ready or blocked, or a release without open tasks (releases.go). The open questions of
// the item are withdrawn.
func (s *Service) Cancel(c Caller, id, reason string) error {
	return s.do(c, OpCancel, func(t *tx) error {
		if strings.TrimSpace(reason) == "" {
			return refused("cancel needs a reason")
		}
		if r, ok := t.st.releases[id]; ok {
			return t.cancelRelease(r, reason)
		}
		task, err := t.task(id)
		if err != nil {
			return err
		}
		return t.cancel(task, reason)
	})
}

func (t *tx) cancel(task *Task, reason string) error {
	switch task.State {
	case StateDraft, StateReady, StateBlocked:
	default:
		return refused("%s is %s: only draft, ready or blocked can be cancelled", task.ID, task.State)
	}
	task.State, task.CancelReason, task.Lease = StateCancelled, reason, nil
	if err := t.save(task); err != nil {
		return err
	}
	return t.withdraw(task.ID)
}

// withdraw ends the open questions of an item.
func (t *tx) withdraw(item string) error {
	for _, id := range sortedKeys(t.st.questions) {
		q := t.st.questions[id]
		if q.Item == item && q.State == QOpen {
			q.State = QWithdrawn
			if err := t.save(q); err != nil {
				return err
			}
		}
	}
	return nil
}

// orderFields are the fields that change the order of the work (question 66).
var orderFields = map[string]bool{"priority": true, "release": true, "order": true, "state": true}

// UpdateItem changes fields of a task or a release. A session with the role spec changes only a task in draft and a
// release in planned; a change of the order of the work from this role is a proposal: the result is then the ID of
// the proposal. A session with the role inbox changes the order directly, as the user (question 73).
func (s *Service) UpdateItem(c Caller, id string, fields map[string]string) (string, error) {
	var proposal string
	err := s.do(c, OpUpdateItem, func(t *tx) error {
		if len(fields) == 0 {
			return fmt.Errorf("no fields")
		}
		agent := c.Role == RoleSpec
		if task, ok := t.st.tasks[id]; ok {
			if task.State == StateDone || task.State == StateCancelled {
				return refused("%s is %s", id, task.State)
			}
			if agent && task.State != StateDraft {
				if len(fields) == 1 && (fields["priority"] != "" || fields["release"] != "") {
					var err error
					proposal, err = t.propose(id, fields)
					return err
				}
				return refused("the role %s changes only a task in draft", c.Role)
			}
			return t.updateTask(task, fields)
		}
		if r, ok := t.st.releases[id]; ok {
			if r.State == RelReleased || r.State == RelCancelled {
				return refused("%s is %s", id, r.State)
			}
			order := false
			for k := range fields {
				order = order || orderFields[k]
			}
			if agent && order {
				if len(fields) != 1 {
					return refused("a proposal changes one field")
				}
				var err error
				proposal, err = t.propose(id, fields)
				return err
			}
			if agent && r.State != RelPlanned {
				return refused("the role %s changes only a release in planned", c.Role)
			}
			return t.updateRelease(r, fields)
		}
		return fmt.Errorf("no task or release %s", id)
	})
	return proposal, err
}

func listValue(v string) []string {
	var l []string
	if err := json.Unmarshal([]byte(v), &l); err == nil {
		return l
	}
	if strings.TrimSpace(v) == "" {
		return nil
	}
	for _, p := range strings.Split(v, ",") {
		l = append(l, strings.TrimSpace(p))
	}
	return l
}

// lineList is listValue for sentences: a JSON list, or one entry for each line. A comma does not split.
func lineList(v string) []string {
	var l []string
	if err := json.Unmarshal([]byte(v), &l); err == nil {
		return l
	}
	for _, p := range strings.Split(v, "\n") {
		if p = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(p), "- ")); p != "" {
			l = append(l, p)
		}
	}
	return l
}

// toDraft holds a task back until the next mark_ready. The task keeps its branch and its last session.
func (t *tx) toDraft(task *Task) error {
	if task.Kind == KindRelease || task.Kind == KindCheck {
		return refused("the service makes the tasks of the kind %s: they cannot go back to draft", task.Kind)
	}
	task.State, task.Queued, task.QueuedADRs = StateDraft, false, nil
	return t.save(task)
}

func (t *tx) updateTask(task *Task, fields map[string]string) error {
	for _, k := range sortedKeys(fields) {
		v := fields[k]
		switch k {
		case "title":
			task.Title = v
		case "body":
			task.Body = v
		case "kind":
			if !slices.Contains(kinds, v) {
				return fmt.Errorf("kind %q", v)
			}
			task.Kind = v
		case "role":
			if !isTaskRole(v) {
				return fmt.Errorf("role %q", v)
			}
			task.Role = v
		case "release":
			if r, ok := t.st.releases[v]; v != "" && !ok {
				return fmt.Errorf("no release %s", v)
			} else if ok && r.State == RelCancelled {
				return refused("%s is cancelled", v)
			}
			task.Release = v
		case "priority":
			n, err := strconv.Atoi(v)
			if err != nil {
				return fmt.Errorf("priority: %w", err)
			}
			task.Priority = n
		case "severity":
			if v != "" && severityRank(v) < 0 {
				return fmt.Errorf("severity %q", v)
			}
			task.Severity = v
		case "parent":
			task.Parent = v
		case "depends_on":
			task.DependsOn = listValue(v)
		case "last":
			b, err := strconv.ParseBool(v)
			if err != nil {
				return fmt.Errorf("last: %w", err)
			}
			task.Last = b
		case "acceptance":
			task.Acceptance = lineList(v)
		case "state":
			// Only draft: the user holds a ready or queued task back. mark_ready is the way to ready.
			switch {
			case v != StateDraft:
				return refused("the state of a task can only be set to draft; mark_ready makes it ready")
			case task.State == StateBlocked:
				return refused("%s waits for an answer: answer the question with park true, then the task goes to draft", task.ID)
			case task.State != StateDraft && task.State != StateReady:
				return refused("%s is %s: only a ready task can go back to draft", task.ID, task.State)
			}
			if err := t.toDraft(task); err != nil {
				return err
			}
		case "queued":
			// Only false: the user holds a queued task back. mark_ready queues it again.
			if v != "false" {
				return fmt.Errorf("queued can only be set to false; call mark_ready to queue the task")
			}
			task.Queued, task.QueuedADRs = false, nil
		case "adrs":
			task.ADRs = listValue(v)
		case "checks":
			task.Checks = listValue(v)
		case "aliases":
			task.Aliases = listValue(v)
		case "base":
			if err := branchName("base", v); err != nil {
				return err
			}
			task.Base = v
		case "target":
			if err := branchName("target", v); err != nil {
				return err
			}
			task.Target = v
		default:
			return fmt.Errorf("a task has no field %q that can change", k)
		}
	}
	return t.save(task)
}

func (t *tx) updateRelease(r *Release, fields map[string]string) error {
	for _, k := range sortedKeys(fields) {
		v := fields[k]
		switch k {
		case "name":
			r.Name = v
		case "body":
			r.Body = v
		case "target":
			if err := branchName("target", v); err != nil {
				return err
			}
			r.Target = v
		case "release_branch":
			if err := branchName("release_branch", v); err != nil {
				return err
			}
			r.ReleaseBranch = v
		case "aliases":
			r.Aliases = listValue(v)
		case "order":
			n, err := strconv.Atoi(v)
			if err != nil {
				return fmt.Errorf("order: %w", err)
			}
			r.Order = n
		case "state":
			if v != RelActive {
				return refused("the state of a release can only be set to active")
			}
			if err := t.activate(r); err != nil {
				return err
			}
		default:
			return fmt.Errorf("a release has no field %q that can change", k)
		}
	}
	return t.save(r)
}
