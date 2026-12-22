package funnel

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
	_, err = e.s.Submit(i1, id, "happiest/"+id, "c1", "tests")
	e.ok(err)
	_, err = e.s.NextItem(v1)
	e.ok(err)
	e.ok(e.s.Approve(v1, id, "c1"))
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
	if a == nil || a.Task.State != StateApproved || a.Commit != "c1" || a.Integrate == "" {
		t.Fatalf("the assignment after the answer: %+v", a)
	}
	if len(a.Answers) != 1 || a.Answers[0].ID != q.ID || a.Answers[0].Answer != "I clean it" {
		t.Errorf("the answers of the assignment: %+v", a.Answers)
	}
	_, err = e.s.Integrated(v2, id, "c2")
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
	_, err = e.s.Submit(i2, a, "happiest/"+a, "c1", "tests")
	e.ok(err)
	_, err = e.s.NextItem(v1)
	e.ok(err)
	e.ok(e.s.Approve(v1, a, "c1"))
	e.state(b.ID, StateDraft)
	_, err = e.s.Integrated(v1, a, "c2")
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
