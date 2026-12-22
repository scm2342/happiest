package funnel

import (
	"encoding/json"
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
