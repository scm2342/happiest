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
