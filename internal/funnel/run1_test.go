package funnel

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The faults of the first run with a real model (2026-12-22).

func TestBranchNamesAreChecked(t *testing.T) {
	e := setup(t)
	text := "First release: Phases 1 to 5 of the roadmap."
	_, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.1.0", Target: text})
	if err == nil || !strings.Contains(err.Error(), "not a git branch name") {
		t.Fatalf("a text as the target of a release: %v", err)
	}
	r, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.1.0", Target: "main", Body: text})
	e.ok(err)
	_, err = e.s.UpdateItem(e.human, r.ID, map[string]string{"target": text})
	e.refused(err)
	_, err = e.s.UpdateItem(e.human, r.ID, map[string]string{"release_branch": "a..b"})
	e.refused(err)
	if got := e.release(r.ID); got.Target != "main" || got.ReleaseBranch != "main" {
		t.Errorf("the refused update changed the release: %+v", got)
	}
	_, err = e.s.CreateTask(e.human, TaskSpec{Title: "x", Base: "not a branch"})
	e.refused(err)
	task, err := e.s.CreateTask(e.human, TaskSpec{Title: "x", Base: "happiest/base-1"})
	e.ok(err)
	_, err = e.s.UpdateItem(e.human, task.ID, map[string]string{"target": "-x"})
	e.refused(err)
	for _, good := range []string{"main", "happiest/integration", "release-1.2", "feature/a_b"} {
		if err := branchName("target", good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for _, bad := range []string{"a b", "a..b", "-a", "a/", "/a", "a.lock", "a~1", "a:b", "a\\b", "@", ".a", "a/.b"} {
		if err := branchName("target", bad); err == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
}

func TestTheBodyReachesTheSessions(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "x", Body: "Steps 1 and 4 to 10 of a session."})
	v, err := e.s.Dispatch(e.human, OpGetItem, json.RawMessage(`{"id":"`+id+`"}`))
	e.ok(err)
	data, err := json.Marshal(v)
	e.ok(err)
	if !strings.Contains(string(data), `"body":"Steps 1 and 4 to 10 of a session."`) || !strings.Contains(string(data), `"title":"x"`) {
		t.Errorf("get_item: %s", data)
	}
	a, err := e.s.NextItem(e.caller(RoleImplementer, "i1"))
	e.ok(err)
	if a == nil || a.Body != "Steps 1 and 4 to 10 of a session." {
		t.Errorf("next_item: %+v", a)
	}
}

func TestUpdateItemSaysWhatHappened(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "x"})
	v, err := e.s.Dispatch(e.human, OpUpdateItem, json.RawMessage(`{"id":"`+id+`","fields":{"body":"new"}}`))
	e.ok(err)
	if u := v.(Updated); !u.OK || u.Proposal != "" {
		t.Errorf("a direct change: %+v", u)
	}
	v, err = e.s.Dispatch(e.caller(RoleSpec, "s1"), OpUpdateItem, json.RawMessage(`{"id":"`+id+`","fields":{"priority":"9"}}`))
	e.ok(err)
	if u := v.(Updated); u.OK || u.Proposal == "" {
		t.Errorf("a proposal: %+v", u)
	}
}

func TestABlockingQuestionBeforeTheFirstHeartbeat(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "x"})
	i1 := e.caller(RoleImplementer, "i1")
	_, err := e.s.NextItem(i1)
	e.ok(err)
	// The setup command failed, thus the session asks before a heartbeat.
	_, _, err = e.s.Ask(i1, AskSpec{Item: id, Text: "Which base?", Options: []string{"main", "other"}, Guess: "main",
		Blocking: true})
	e.ok(err)
	e.state(id, StateBlocked)
}

func TestAnApprovedTaskKeepsItsVerifierQuestion(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "x"})
	i1, v1, v2 := e.caller(RoleImplementer, "i1"), e.caller(RoleVerifier, "v1"), e.caller(RoleVerifier, "v2")
	_, err := e.s.NextItem(i1)
	e.ok(err)
	_, err = e.s.Heartbeat(i1, id, "")
	e.ok(err)
	_, err = e.s.Submit(i1, id, "happiest/"+id, "c100001", "tests")
	e.ok(err)
	_, err = e.s.NextItem(v1)
	e.ok(err)
	e.ok(e.s.Approve(v1, id, "c100001"))
	// integrate failed, and it is not a conflict: the verifier asks. The task stays approved, and no session gets
	// it before the answer.
	q, _, err := e.s.Ask(v1, AskSpec{Item: id, Text: "integrate fails: the checkout has changes",
		Options: []string{"I clean it", "Use another target"}, Guess: "I clean it", Blocking: true})
	e.ok(err)
	e.state(id, StateApproved)
	if a, err := e.s.NextItem(v2); err != nil || a != nil {
		t.Fatalf("a verifier got the task before the answer: %+v %v", a, err)
	}
	if a, err := e.s.NextItem(i1); err != nil || a != nil {
		t.Fatalf("the implementer got the task: %+v %v", a, err)
	}
	e.ok(e.s.Answer(e.human, q.ID, "I clean it"))
	// Another verifier continues: the task is approved, and the assignment has the answer.
	a, err := e.s.NextItem(v2)
	e.ok(err)
	if a == nil || a.Task.State != StateApproved || a.Commit != "c100001" || a.Integrate == "" {
		t.Fatalf("the assignment after the answer: %+v", a)
	}
	if len(a.Answers) != 1 || a.Answers[0].ID != q.ID || a.Answers[0].Answer != "I clean it" {
		t.Errorf("the answers of the assignment: %+v", a.Answers)
	}
	_, err = e.s.Integrated(v2, id, "c100002")
	e.ok(err)
	e.state(id, StateDone)
}

func TestATaskIsReadyWhenItsDependenciesAreDone(t *testing.T) {
	e := setup(t)
	a := e.ready(TaskSpec{Title: "a"})
	b, err := e.s.CreateTask(e.human, TaskSpec{Title: "b", Acceptance: []string{"x"}, DependsOn: []string{a},
		ADRs: []string{"ADR-0016"}})
	e.ok(err)
	c, err := e.s.CreateTask(e.human, TaskSpec{Title: "c", Acceptance: []string{"x"}, DependsOn: []string{b.ID}})
	e.ok(err)
	v, err := e.s.Dispatch(e.caller(RoleInbox, "in1"), OpMarkReady,
		json.RawMessage(`{"id":"`+b.ID+`","adrs":{"ADR-0016":"Accepted"}}`))
	e.ok(err)
	if m := v.(Marked); m.OK || !m.Queued || len(m.WaitsFor) != 1 || m.WaitsFor[0] != a {
		t.Fatalf("mark_ready of a task with an open dependency: %+v", m)
	}
	e.ok(e.s.MarkReady(e.human, c.ID, nil))
	e.state(b.ID, StateDraft)
	if a2, err := e.s.NextItem(e.caller(RoleImplementer, "i2")); err != nil || a2 == nil || a2.Task.ID != a {
		t.Fatalf("only the first task is ready: %+v %v", a2, err)
	}
	// The first task goes through the review and the integration: then the second is ready, not the third.
	i2, v1 := e.caller(RoleImplementer, "i2"), e.caller(RoleVerifier, "v1")
	_, err = e.s.Heartbeat(i2, a, "")
	e.ok(err)
	_, err = e.s.Submit(i2, a, "happiest/"+a, "c100001", "tests")
	e.ok(err)
	_, err = e.s.NextItem(v1)
	e.ok(err)
	e.ok(e.s.Approve(v1, a, "c100001"))
	e.state(b.ID, StateDraft)
	_, err = e.s.Integrated(v1, a, "c100002")
	e.ok(err)
	e.state(b.ID, StateReady)
	e.state(c.ID, StateDraft)
	if got := e.task(b.ID); got.Queued || got.ReadyAt.IsZero() {
		t.Errorf("the task after it became ready: %+v", got)
	}
	if got := e.task(c.ID); !got.Queued {
		t.Errorf("the third task is not queued: %+v", got)
	}
}

func TestAQueuedTaskWithACancelledDependencyStaysInDraft(t *testing.T) {
	e := setup(t)
	a := e.ready(TaskSpec{Title: "a"})
	b, err := e.s.CreateTask(e.human, TaskSpec{Title: "b", Acceptance: []string{"x"}, DependsOn: []string{a}})
	e.ok(err)
	e.ok(e.s.MarkReady(e.human, b.ID, nil))
	e.ok(e.s.Cancel(e.human, a, "not necessary"))
	e.state(b.ID, StateDraft)
	err = e.s.MarkReady(e.human, b.ID, nil)
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("mark_ready with a cancelled dependency: %v", err)
	}
}

func TestSetModel(t *testing.T) {
	e := setup(t)
	in := e.caller(RoleInbox, "in1")
	v, err := e.s.Dispatch(in, OpSetModel, json.RawMessage(`{"role":"implementer","model":"opus"}`))
	e.ok(err)
	if m := v.(Models); m.Models[RoleImplementer] != "opus" || m.Models[RoleVerifier] != "" || m.Note == "" {
		t.Fatalf("set_model: %+v", m)
	}
	if got := e.s.ModelOf("p", RoleImplementer); got != "opus" {
		t.Errorf("ModelOf: %q", got)
	}
	// A second service reads it from the state repository; the other keys of the role stay.
	s2 := New(filepath.Dir(e.dir), e.clk)
	if got := s2.ModelOf("p", RoleImplementer); got != "opus" {
		t.Errorf("ModelOf after a restart: %q", got)
	}
	v2, err := s2.ConfigGet(e.human, "roles.implementer.max_sessions")
	e.ok(err)
	if v2 != "1" {
		t.Errorf("max_sessions changed: %s", v2)
	}
	ms, err := e.s.SetModel(e.human, "all", "claude-opus-5-5")
	e.ok(err)
	for _, r := range SessionRoles {
		if ms.Models[r] != "claude-opus-5-5" {
			t.Errorf("all: %s has %q", r, ms.Models[r])
		}
	}
	ms, err = e.s.SetModel(in, RoleVerifier, "default")
	e.ok(err)
	if ms.Models[RoleVerifier] != "" || ms.Models[RoleInbox] != "claude-opus-5-5" {
		t.Errorf("default: %+v", ms)
	}
	ms, err = e.s.SetModel(in, "", "")
	e.ok(err)
	if ms.Note != "" || ms.Models[RoleSpec] != "claude-opus-5-5" {
		t.Errorf("show: %+v", ms)
	}
	for _, bad := range [][2]string{{"implementer", "a b"}, {"implementer", "$(x)"}, {"implementer", "-x"}, {"human", "opus"},
		{"nobody", "opus"}} {
		if _, err := e.s.SetModel(in, bad[0], bad[1]); err == nil {
			t.Errorf("%v is accepted", bad)
		}
	}
	// A worker role cannot change the model.
	_, err = e.s.SetModel(e.caller(RoleImplementer, "i1"), RoleImplementer, "opus")
	e.refused(err)
}

// The second run with a real model (2026-12-22): an acceptance criterion with a comma became two criteria, and the
// user could not stop a queued task.
func TestUpdateItemListsAndQueued(t *testing.T) {
	e := setup(t)
	dep := e.ready(TaskSpec{Title: "first"})
	task, err := e.s.CreateTask(e.human, TaskSpec{Title: "second", Role: RoleImplementer, Acceptance: []string{"works"},
		DependsOn: []string{dep}})
	e.ok(err)
	m, err := e.s.Mark(e.human, task.ID, nil)
	e.ok(err)
	if !m.Queued {
		t.Fatalf("mark_ready: %+v", m)
	}
	upd := func(fields string) error {
		_, err := e.s.Dispatch(e.human, OpUpdateItem, json.RawMessage(`{"id":"`+task.ID+`","fields":`+fields+`}`))
		return err
	}
	e.ok(upd(`{"acceptance":"The reviewers of the areas A, B and D ran\nAll findings are verified, also the low ones"}`))
	got, err := e.s.GetItem(e.human, task.ID)
	e.ok(err)
	want := []string{"The reviewers of the areas A, B and D ran", "All findings are verified, also the low ones"}
	if a := got.(Task).Acceptance; !slices.Equal(a, want) {
		t.Errorf("acceptance from lines: %q", a)
	}
	e.ok(upd(`{"acceptance":"[\"one, two\",\"three\"]"}`))
	got, _ = e.s.GetItem(e.human, task.ID)
	if a := got.(Task).Acceptance; !slices.Equal(a, []string{"one, two", "three"}) {
		t.Errorf("acceptance from a JSON list: %q", a)
	}
	e.ok(upd(`{"depends_on":"` + dep + `"}`))
	// queued=false: the task stays in draft when the dependency is done.
	e.ok(upd(`{"queued":"false"}`))
	got, _ = e.s.GetItem(e.human, task.ID)
	if got.(Task).Queued {
		t.Fatal("the task is still queued")
	}
	if err := upd(`{"queued":"true"}`); err == nil {
		t.Error("queued=true is accepted (mark_ready does this)")
	}
}

func TestSetPush(t *testing.T) {
	e := setup(t)
	in := e.caller(RoleInbox, "in1")
	v, err := e.s.Dispatch(in, OpSetPush, json.RawMessage(`{}`))
	e.ok(err)
	def := map[string]string{PushIdle: PushBoth, PushQuestions: PushSession, PushBlocking: PushNotify, PushTaskDone: PushOff,
		PushRelease: PushSession, PushBudget: PushNotify}
	if p := v.(Pushes).Push; len(p) != len(def) {
		t.Fatalf("the defaults: %v", p)
	} else {
		for k, m := range def {
			if p[k] != m {
				t.Errorf("default of %s: %q, want %q", k, p[k], m)
			}
		}
	}
	p, err := e.s.SetPush(in, PushTaskDone, PushSession)
	e.ok(err)
	if p.Push[PushTaskDone] != PushSession || p.Push[PushIdle] != PushBoth {
		t.Errorf("after task_done=session: %v", p.Push)
	}
	view, err := e.s.DispatchView(e.human)
	e.ok(err)
	if view.PushModes[PushTaskDone] != PushSession || view.PushModes[PushBlocking] != PushNotify {
		t.Errorf("the view: %v", view.PushModes)
	}
	p, err = e.s.SetPush(e.human, PushTaskDone, "default")
	e.ok(err)
	if p.Push[PushTaskDone] != PushOff {
		t.Errorf("after default: %v", p.Push)
	}
	for _, bad := range [][2]string{{"nothing", "off"}, {PushQuestions, PushNotify}, {PushBlocking, PushSession},
		{PushIdle, "loud"}} {
		if _, err := e.s.SetPush(in, bad[0], bad[1]); err == nil {
			t.Errorf("%v is accepted", bad)
		}
	}
	if err := e.s.ConfigSet(e.human, "push.idle", "loud"); err == nil {
		t.Error("config set push.idle loud is accepted")
	}
	e.ok(e.s.ConfigSet(e.human, "push.idle", "off"))
	_, err = e.s.SetPush(e.caller(RoleImplementer, "i1"), PushIdle, PushOff)
	e.refused(err)
}

// The activity of a project for the event idle.
func TestActivity(t *testing.T) {
	e := setup(t)
	act := func() Activity {
		t.Helper()
		v, err := e.s.DispatchView(e.human)
		e.ok(err)
		return v.Activity
	}
	if a := act(); a.Busy() || a.Open != 0 {
		t.Fatalf("an empty project: %+v", a)
	}
	id := e.ready(TaskSpec{Title: "one"})
	_, err := e.s.CreateTask(e.human, TaskSpec{Title: "later", Role: RoleImplementer})
	e.ok(err)
	if a := act(); !a.Busy() || a.Startable != 1 || a.Running != 0 || a.Open != 2 || a.Draft != 1 {
		t.Fatalf("a ready task: %+v", a)
	}
	e.ok(e.s.ConfigSet(e.human, "roles.implementer.paused", "true"))
	if a := act(); a.Busy() || len(a.PausedRoles) != 1 {
		t.Fatalf("a paused role: %+v", a)
	}
	e.ok(e.s.ConfigSet(e.human, "roles.implementer.paused", "false"))
	c := e.caller(RoleImplementer, "i1")
	n, err := e.s.NextItem(c)
	e.ok(err)
	if n == nil || n.Task.ID != id {
		t.Fatalf("next_item: %+v", n)
	}
	if a := act(); !a.Busy() || a.Running != 1 || a.Startable != 0 {
		t.Fatalf("a claimed task: %+v", a)
	}
	_, _, err = e.s.Ask(c, AskSpec{Item: id, Text: "which?", Options: []string{"a", "b"}, Guess: "a", Blocking: true})
	e.ok(err)
	if a := act(); a.Busy() || len(a.Blocking) != 1 || a.Open != 2 {
		t.Fatalf("a parked task: %+v", a)
	}
}

// A session that waits for the end of a limit of the provider keeps its lease: the idle time starts at the reset.
func TestProviderLimitKeepsTheLease(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "one"})
	c := e.caller(RoleImplementer, "i1")
	_, err := e.s.NextItem(c)
	e.ok(err)
	holds := func() bool {
		t.Helper()
		e.ok(e.s.Sweep(e.human))
		v, err := e.s.GetItem(e.human, id)
		e.ok(err)
		return v.(Task).Lease != nil
	}
	reset := e.clk.Now().Add(4 * time.Hour)
	e.s.SetModelLimit(LimitUpstream, "i1", reset)
	e.clk.advance(5 * time.Hour)
	if !holds() {
		t.Fatal("the lease ended while the session waited for the limit (idle time 2 hours)")
	}
	e.clk.advance(time.Hour + time.Minute)
	if holds() {
		t.Fatal("the lease did not end 2 hours after the reset")
	}
}

// One task for each session (the default of the implementer): a session gets no second task, but its own task comes
// back to it after a reject and after an answer of the user.
func TestOneTaskForEachSession(t *testing.T) {
	if DefaultConfig("p", "o").Roles[RoleImplementer].TasksPerSession != 1 {
		t.Fatal("the default of the implementer is not one task for each session")
	}
	e := setup(t)
	e.ok(e.s.ConfigSet(e.human, "roles.implementer.tasks_per_session", "1"))
	t1 := e.ready(TaskSpec{Title: "one", Priority: 1})
	t2 := e.ready(TaskSpec{Title: "two", Priority: 2})
	a, b, v := e.caller(RoleImplementer, "a"), e.caller(RoleImplementer, "b"), e.caller(RoleVerifier, "v")
	for _, s := range []string{"a", "b", "v"} {
		e.s.SessionRegistered(s)
	}
	next := func(c Caller) string {
		t.Helper()
		n, err := e.s.NextItem(c)
		e.ok(err)
		if n == nil {
			return ""
		}
		return n.Task.ID
	}
	first := next(a)
	if first != t1 && first != t2 {
		t.Fatalf("a got %q", first)
	}
	// A blocking question parks the task: the session gets no other task.
	_, n, err := e.s.Ask(a, AskSpec{Item: first, Text: "which?", Options: []string{"x", "y"}, Guess: "x", Blocking: true})
	e.ok(err)
	if n != nil || next(a) != "" {
		t.Fatal("a session with one task for each session got a second task")
	}
	// The Stop hook lets the session stop.
	if block, _, err := e.s.HookStop(a, StopInput{}); err != nil || block {
		t.Fatalf("the Stop hook blocks a session at its limit: %v %v", block, err)
	}
	// The session ends (the dispatcher stops it). The answer comes: the task waits for its session, also when that
	// session is not registered; another session gets the other task.
	e.s.SessionGone("a")
	qs, err := e.s.Inbox(e.human, 5)
	e.ok(err)
	e.ok(e.s.Answer(e.human, qs.Questions[0].ID, "x"))
	second := next(b)
	if second == "" || second == first {
		t.Fatalf("b got %q; the task %s waits for the session a", second, first)
	}
	view, err := e.s.DispatchView(e.human)
	e.ok(err)
	if len(view.Wake) != 1 || view.Wake[0].Session != "a" || view.Wake[0].Task != first {
		t.Fatalf("the dispatcher must wake a for %s: %+v", first, view.Wake)
	}
	e.s.SessionRegistered("a")
	if got := next(a); got != first {
		t.Fatalf("a got %q after the answer, want its task %s", got, first)
	}
	// Submit, reject: the task comes back to a again.
	_, err = e.s.Heartbeat(a, first, "")
	e.ok(err)
	_, err = e.s.Submit(a, first, "happiest/"+first, "abc1234", "ok")
	e.ok(err)
	if got := next(v); got != first {
		t.Fatalf("the verifier got %q", got)
	}
	_, err = e.s.Reject(v, first, []string{"no test"})
	e.ok(err)
	if got := next(b); got == first {
		t.Fatal("b got the rejected task of a")
	}
	if block, reason, err := e.s.HookStop(a, StopInput{}); err != nil || !block || !strings.Contains(reason, "next_item") {
		t.Fatalf("the Stop hook after the reject: %v %q %v", block, reason, err)
	}
	if got := next(a); got != first {
		t.Fatalf("a got %q after the reject, want %s", got, first)
	}
	// The wake fails (the session never comes back): after the hold time another session gets the task.
	_, err = e.s.Heartbeat(a, first, "")
	e.ok(err)
	_, err = e.s.Submit(a, first, "happiest/"+first, "abc1235", "ok")
	e.ok(err)
	e.s.SessionGone("a")
	v2 := e.caller(RoleVerifier, "v2")
	e.s.SessionRegistered("v2")
	if got := next(v2); got != first {
		t.Fatalf("the second verifier got %q", got)
	}
	_, err = e.s.Reject(v2, first, []string{"still no test"})
	e.ok(err)
	c := e.caller(RoleImplementer, "c")
	e.s.SessionRegistered("c")
	if got := next(c); got != "" {
		t.Fatalf("c got %q before the hold time", got)
	}
	e.clk.advance(16 * time.Minute)
	if got := next(c); got != first {
		t.Fatalf("c got %q after the hold time, want %s", got, first)
	}
}

// The third run: the limit of the provider lasted longer than the idle time. The first model request that passed
// ended the limit, and the next sweep ended the leases of all waiting sessions ("the session made no call"), before
// they made their first call. The idle time starts when the limit ends.
func TestProviderLimitEndsAndTheLeasesStay(t *testing.T) {
	e := setup(t)
	t1 := e.ready(TaskSpec{Title: "one"})
	t2 := e.ready(TaskSpec{Title: "two"})
	a, b := e.caller(RoleImplementer, "a"), e.caller(RoleImplementer, "b")
	for _, c := range []Caller{a, b} {
		_, err := e.s.NextItem(c)
		e.ok(err)
	}
	reset := e.clk.Now().Add(3 * time.Hour)
	e.s.SetModelLimit(LimitUpstream, "a", reset)
	e.s.SetModelLimit(LimitUpstream, "b", reset)
	e.clk.advance(3*time.Hour + time.Minute)
	// The first request of a passes.
	e.s.SetModelLimit(LimitCleared, "a", time.Time{})
	e.ok(e.s.Sweep(e.human))
	for _, id := range []string{t1, t2} {
		if e.task(id).Lease == nil {
			t.Fatalf("the lease of %s ended when the limit ended", id)
		}
	}
	_, err := e.s.Heartbeat(a, t1, "")
	e.ok(err)
	// b wakes later, in its idle time.
	e.clk.advance(time.Hour)
	_, err = e.s.Heartbeat(b, t2, "")
	e.ok(err)
}

// The third run: the service made a question blocking (it named an ADR) and parked the task; the next questions of
// the same session were refused ("the session does not hold"), and one was never asked.
func TestQuestionsAfterAForcedBlock(t *testing.T) {
	e := setup(t)
	e.ok(e.s.ConfigSet(e.human, "blocking_subjects", `["ADR-"]`))
	id := e.ready(TaskSpec{Title: "one"})
	c, _ := e.claim("i1")
	ask := func(text string) Asked {
		t.Helper()
		args, _ := json.Marshal(map[string]any{"item": id, "question": text, "options": []string{"a", "b"}, "guess": "a"})
		v, err := e.s.Dispatch(c, OpAsk, args)
		e.ok(err)
		return v.(Asked)
	}
	if a := ask("small thing?"); a.Question.Blocking || a.Note != "" {
		t.Fatalf("the first question: %+v", a)
	}
	a := ask("change ADR-0002?")
	if !a.Question.Forced || !strings.Contains(a.Note, "more questions") || e.task(id).State != StateBlocked {
		t.Fatalf("the forced question: %+v, task %s", a, e.task(id).State)
	}
	if a := ask("one more?"); a.Question.Blocking || a.Next != nil {
		t.Fatalf("a question after the block: %+v", a)
	}
	// Another session cannot ask for the parked task.
	_, _, err := e.s.Ask(e.caller(RoleImplementer, "i2"), AskSpec{Item: id, Text: "x?", Options: []string{"a", "b"}, Guess: "a"})
	e.refused(err)
	if e.task(id).State != StateBlocked {
		t.Fatalf("the task after the later question: %s", e.task(id).State)
	}
}

// The guess of a question is one of its options, or the number of one: else an answer with that option would count
// as an answer against the guess.
func TestTheGuessIsAnOption(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "one"})
	c, _ := e.claim("i1")
	_, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "which?", Options: []string{"left", "right"}, Guess: "the left one, as planned"})
	e.refused(err)
	_, _, err = e.s.Ask(c, AskSpec{Item: id, Text: "which?", Options: []string{"left", " "}, Guess: "left"})
	e.refused(err)
	q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "which?", Options: []string{"left", "right"}, Guess: "2"})
	e.ok(err)
	if q.Guess != "right" {
		t.Fatalf("the guess by number: %q", q.Guess)
	}
	q, _, err = e.s.Ask(c, AskSpec{Item: id, Text: "which?", Options: []string{"Left", "right"}, Guess: " left "})
	e.ok(err)
	if q.Guess != "Left" {
		t.Fatalf("the guess by text: %q", q.Guess)
	}
}

// The third run: a submit had the text "$(git rev-parse HEAD)" as its commit. And: the findings of all rounds stayed
// in the task, and the implementer could not see which one was new.
func TestSubmitNeedsAHashAndClosesTheFindings(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "one"})
	c, _ := e.claim("i1")
	for _, bad := range []string{"$(git rev-parse HEAD)", "HEAD", "abc12", "ABCDEF1234"} {
		_, err := e.s.Submit(c, id, "happiest/"+id, bad, "ok")
		e.refused(err)
	}
	_, err := e.s.Submit(c, id, "happiest/"+id, "abcdef1", "ok")
	e.ok(err)
	v := e.caller(RoleVerifier, "v1")
	_, err = e.s.NextItem(v)
	e.ok(err)
	_, err = e.s.Reject(v, id, []string{"first finding"})
	e.ok(err)
	a, err := e.s.NextItem(c)
	e.ok(err)
	if a == nil || len(a.Task.Findings) != 1 || a.EarlierFindings != 0 {
		t.Fatalf("after the first reject: %+v", a)
	}
	_, err = e.s.Heartbeat(c, id, "")
	e.ok(err)
	_, err = e.s.Submit(c, id, "happiest/"+id, "abcdef2", "ok")
	e.ok(err)
	if tk := e.task(id); len(tk.Findings) != 0 || len(tk.EarlierFindings) != 1 {
		t.Fatalf("after the second submit: findings %v, earlier %v", tk.Findings, tk.EarlierFindings)
	}
	// The verifier gets the earlier findings for its review; the implementer gets only the new ones.
	v = e.caller(RoleVerifier, "v2")
	rv, err := e.s.NextItem(v)
	e.ok(err)
	if rv == nil || len(rv.Task.EarlierFindings) != 1 {
		t.Fatalf("the review: %+v", rv)
	}
	_, err = e.s.Reject(v, id, []string{"second finding"})
	e.ok(err)
	a, err = e.s.NextItem(c)
	e.ok(err)
	if a == nil || len(a.Task.Findings) != 1 || a.Task.Findings[0] != "second finding" || a.EarlierFindings != 1 ||
		a.Task.EarlierFindings != nil {
		t.Fatalf("after the second reject: %+v", a)
	}
}

// The third run: the answer to a blocking question made a task ready, and a session got it, although its dependency
// was not done; the agent asked three questions to wait.
func TestAReadyTaskWaitsForItsDependency(t *testing.T) {
	e := setup(t)
	first := e.ready(TaskSpec{Title: "first", Priority: 1})
	second := e.ready(TaskSpec{Title: "second", Priority: 2})
	c, got := e.claim("i1")
	if got != second {
		t.Fatalf("claimed %s", got)
	}
	_, err := e.s.UpdateItem(e.human, second, map[string]string{"depends_on": first})
	e.ok(err)
	// The blocking question parks the second task, and the session gets the first one.
	q, next, err := e.s.Ask(c, AskSpec{Item: second, Text: "wait for the first?", Options: []string{"yes", "no"}, Guess: "yes",
		Blocking: true})
	e.ok(err)
	if next == nil || next.Task.ID != first {
		t.Fatalf("the next task after the question: %+v", next)
	}
	e.ok(e.s.Answer(e.human, q.ID, "yes"))
	if e.task(second).State != StateReady {
		t.Fatalf("the task after the answer: %s", e.task(second).State)
	}
	// No session gets the second task before its dependency is done.
	a, err := e.s.NextItem(e.caller(RoleImplementer, "i2"))
	e.ok(err)
	if a != nil {
		t.Fatalf("next_item gave %s before its dependency is done", a.Task.ID)
	}
	_, err = e.s.Heartbeat(c, first, "")
	e.ok(err)
	_, err = e.s.Submit(c, first, "happiest/"+first, "abcdef1", "ok")
	e.ok(err)
	v := e.caller(RoleVerifier, "v1")
	_, err = e.s.NextItem(v)
	e.ok(err)
	e.ok(e.s.Approve(v, first, "abcdef1"))
	_, err = e.s.Integrated(v, first, "abcdef9")
	e.ok(err)
	a, err = e.s.NextItem(c)
	e.ok(err)
	if a == nil || a.Task.ID != second {
		t.Fatalf("after the dependency: %+v", a)
	}
}
