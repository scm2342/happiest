// Package funnel is the core of happiest-funnel (plan 06, ADR-0016): the store of the work items of a project, the
// state machine of the tasks, questions, releases, leases and the order of the work. It has no network code: F2
// puts the socket server and the MCP tools on the operations of Service.
package funnel

import "time"

// Item types.
const (
	TypeTask     = "task"
	TypeQuestion = "question"
	TypeRelease  = "release"
)

// Roles (plan 06, "How a session reaches the service"). RoleHuman is the user: the terminal, a trusted local client.
const (
	RoleSpec        = "spec"
	RoleImplementer = "implementer"
	RoleVerifier    = "verifier"
	RoleInbox       = "inbox"
	RoleUpdates     = "updates"
	RoleHuman       = "human"
)

// The headers that happiest-proxy sets on each request of a session to the service (plan 06, "The service"). The
// proxy deletes each of them from the request of the session first; the service trusts them because only the proxy
// reaches its session socket.
const (
	HeaderUser    = "X-Happiest-User"
	HeaderSession = "X-Happiest-Session-Id"
	HeaderRole    = "X-Happiest-Role"
	HeaderProject = "X-Happiest-Project"
)

// SessionRoles are the roles that a session can have (the role human is the user, never a session).
var SessionRoles = []string{RoleSpec, RoleImplementer, RoleVerifier, RoleInbox, RoleUpdates}

// WorkerRoles are the roles that take tasks with next_item.
var WorkerRoles = []string{RoleSpec, RoleImplementer, RoleVerifier}

// Task states (plan 06, "Task states").
const (
	StateDraft      = "draft"
	StateReady      = "ready"
	StateClaimed    = "claimed"
	StateInProgress = "in_progress"
	StateBlocked    = "blocked"
	StateReview     = "review"
	StateApproved   = "approved"
	StateDone       = "done"
	StateCancelled  = "cancelled"
)

// Task kinds. KindRelease is the one task of the role human that completes a release.
const (
	KindStep    = "step"
	KindFinding = "finding"
	KindSpike   = "spike"
	KindCheck   = "check"
	KindRelease = "release"
)

// Question states.
const (
	QOpen      = "open"
	QAnswered  = "answered"
	QWithdrawn = "withdrawn"
)

// Release states (plan 06, "Releases and the roadmap").
const (
	RelPlanned  = "planned"
	RelActive   = "active"
	RelComplete = "complete"
	RelReleased = "released"
	// RelCancelled: the user does not want the release (question 110).
	RelCancelled = "cancelled"
)

// Lease is the claim of one session on a task. LastSeen and the time a session went away live only in the memory of
// the service (Service.sessions), so that a sign of life is not a commit.
type Lease struct {
	Session string    `json:"session"`
	Since   time.Time `json:"since"`
}

// Task is a work item of the type task.
type Task struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"`
	Title      string   `json:"title"`
	Kind       string   `json:"kind"`
	Role       string   `json:"role"`
	State      string   `json:"state"`
	Owner      string   `json:"owner"`
	Release    string   `json:"release,omitempty"`
	Priority   int      `json:"priority,omitempty"`
	Severity   string   `json:"severity,omitempty"`
	Parent     string   `json:"parent,omitempty"`
	DependsOn  []string `json:"depends_on,omitempty"`
	Acceptance []string `json:"acceptance,omitempty"`
	ADRs       []string `json:"adrs,omitempty"`
	Checks     []string `json:"checks,omitempty"`
	Aliases    []string `json:"aliases,omitempty"`
	Base       string   `json:"base,omitempty"`
	Target     string   `json:"target,omitempty"`
	// Amendment is the target of a proposed amendment (propose_amendment).
	Amendment string `json:"amendment_target,omitempty"`
	// Queued: mark_ready was called while a dependency was not done. The other points of the Definition of Ready
	// passed then, with the ADR statuses in QueuedADRs. The service makes the task ready when the last dependency
	// is done.
	Queued     bool              `json:"queued,omitempty"`
	QueuedADRs map[string]string `json:"queued_adrs,omitempty"`
	// AfterTag marks a template task that the service made after the tag of a release. It does not count for the
	// Definition of Done.
	AfterTag bool `json:"after_tag,omitempty"`
	// Last: the task waits for the other tasks of its release (openLast, question 113).
	Last bool `json:"last,omitempty"`
	// WaitsFor are the tasks that a ready or queued task waits for. It is only in answers (withWaits), not in the
	// store.
	WaitsFor []string `json:"waits_for,omitempty"`

	Lease       *Lease `json:"lease,omitempty"`
	ReviewLease *Lease `json:"review_lease,omitempty"`
	// Sessions are the sessions that held the task, in order (a claim or a review lease).
	Sessions []string `json:"sessions,omitempty"`
	// LastSession had the task before it became ready again; ReadyAt is when it became ready.
	LastSession string    `json:"last_session,omitempty"`
	ReadyAt     time.Time `json:"ready_at,omitzero"`

	Branch          string `json:"branch,omitempty"`
	SubmittedBy     string `json:"submitted_by,omitempty"`
	SubmittedCommit string `json:"submitted_commit,omitempty"`
	Tests           string `json:"tests,omitempty"`
	ApprovedCommit  string `json:"approved_commit,omitempty"`
	IntegratedBy    string `json:"integrated_by,omitempty"`
	Integrated      string `json:"integrated_commit,omitempty"`
	// CheckCommit is the commit that a task of the kind check must check; CheckPassed and CheckSummary its result.
	CheckCommit  string `json:"check_commit,omitempty"`
	CheckPassed  *bool  `json:"check_passed,omitempty"`
	CheckSummary string `json:"check_summary,omitempty"`

	Result       string `json:"result,omitempty"`
	CancelReason string `json:"cancel_reason,omitempty"`
	// Findings are the findings of the last review or of the last failed integration; all of them are open.
	// EarlierFindings are the findings of the reviews before the last submit.
	Findings        []string `json:"findings,omitempty"`
	EarlierFindings []string `json:"earlier_findings,omitempty"`
	Notes           []string `json:"notes,omitempty"`
	GuessContradict []string `json:"guess_contradicted,omitempty"`

	Created time.Time `json:"created"`
	// DoneAt is when the task became done (not set for a task from before 2026-12-31).
	DoneAt time.Time `json:"done_at,omitzero"`
	Body   string    `json:"-"`
}

// Change is the change that a proposal applies when the user accepts it.
type Change struct {
	Item  string `json:"item"`
	Field string `json:"field"`
	Value string `json:"value"`
}

// Question is a work item of the type question. A proposal is a question with a Change.
type Question struct {
	ID        string   `json:"id"`
	Type      string   `json:"type"`
	Item      string   `json:"item,omitempty"`
	Text      string   `json:"question"`
	Options   []string `json:"options"`
	Guess     string   `json:"guess"`
	Blocking  bool     `json:"blocking"`
	Forced    bool     `json:"forced_blocking,omitempty"`
	Refs      []string `json:"refs,omitempty"`
	State     string   `json:"state"`
	Owner     string   `json:"owner"`
	AskedBy   string   `json:"asked_by"`
	AskedRole string   `json:"asked_role"`
	Answer    string   `json:"answer,omitempty"`
	// Note is a note of the user to an answer that is an option or the recommendation (step F5).
	Note       string    `json:"note,omitempty"`
	AnsweredBy string    `json:"answered_by,omitempty"`
	AnsweredAt time.Time `json:"answered_at,omitzero"`
	// Unconfirmed: the service closed the question with the guess of the agent when the task was done; the user
	// did not answer it (question 99).
	Unconfirmed bool    `json:"not_confirmed,omitempty"`
	Proposal    *Change `json:"proposal,omitempty"`
	// Notified: the dispatcher sent the user a notification for this blocking question.
	Notified bool `json:"notified,omitempty"`
	// Pushed: the dispatcher sent a message about this question to a session of the role inbox.
	Pushed  bool      `json:"pushed,omitempty"`
	Aliases []string  `json:"aliases,omitempty"`
	Created time.Time `json:"created"`
	Body    string    `json:"-"`
}

// Release is a work item of the type release (a milestone for a project without versions).
type Release struct {
	ID            string `json:"id"`
	Type          string `json:"type"`
	Name          string `json:"name"`
	Order         int    `json:"order"`
	Target        string `json:"target"`
	ReleaseBranch string `json:"release_branch"`
	State         string `json:"state"`
	Owner         string `json:"owner"`
	// AutoStarted: the service started the release by itself (release_auto), after the release StartedAfter. StartTold:
	// the user got the message about it.
	AutoStarted  bool   `json:"auto_started,omitempty"`
	StartedAfter string `json:"started_after,omitempty"`
	StartTold    bool   `json:"start_told,omitempty"`
	// LastIntegration is the commit of the last integration onto the target branch, and LastIntegratedBy its
	// session. CheckPassed is the commit on which an integration check passed.
	LastIntegration  string `json:"last_integration,omitempty"`
	LastIntegratedBy string `json:"last_integrated_by,omitempty"`
	CheckPassed      string `json:"check_passed,omitempty"`
	// Remote is the repository that has the checked commit, as the verifier reported it (happiest-task push), or "none".
	Remote string `json:"remote,omitempty"`
	// Grant is the open permission for one push onto the release branch (publish.go).
	Grant        *PushGrant `json:"push_grant,omitempty"`
	ReleaseTask  string     `json:"release_task,omitempty"`
	Templates    bool       `json:"templates_made,omitempty"`
	CancelReason string     `json:"cancel_reason,omitempty"`
	Tag          string     `json:"tag,omitempty"`
	Aliases      []string   `json:"aliases,omitempty"`
	Created      time.Time  `json:"created"`
	Body         string     `json:"-"`
}
