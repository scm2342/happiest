package funnel

import (
	"strings"
	"testing"
)

func (e *env) planned(name string) string {
	e.t.Helper()
	r, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: name})
	e.ok(err)
	return r.ID
}

// Question 110: a release without open tasks can be cancelled.
func TestCancelRelease(t *testing.T) {
	e := setup(t)
	in := e.caller(RoleInbox, "in1")
	id := e.planned("1")
	task := e.ready(TaskSpec{Title: "x", Release: id})
	if err := e.s.Cancel(in, id, "folded"); err == nil || !strings.Contains(err.Error(), task) {
		t.Fatalf("a release with an open task: %v", err)
	}
	_, err := e.s.UpdateItem(in, task, map[string]string{"release": ""})
	e.ok(err)
	e.refused(e.s.Cancel(in, id, ""))
	e.ok(e.s.Cancel(in, id, "folded"))
	if r := e.release(id); r.State != RelCancelled || r.CancelReason != "folded" {
		t.Fatalf("%+v", r)
	}
	rm, err := e.s.Roadmap(in)
	e.ok(err)
	if len(rm) != 1 {
		t.Fatalf("the roadmap shows a cancelled release: %+v", rm)
	}
	_, err = e.s.UpdateItem(in, id, map[string]string{"state": "active"})
	e.refused(err)
	_, err = e.s.UpdateItem(in, task, map[string]string{"release": id})
	e.refused(err)
	_, err = e.s.CreateTask(in, TaskSpec{Title: "y", Release: id})
	e.refused(err)
	// An empty release that is active has a check of the service: it goes away with the release.
	id = e.planned("1") // the name is free again
	_, err = e.s.UpdateItem(in, id, map[string]string{"state": "active"})
	e.ok(err)
	if n := len(mustList(e, Filter{Release: id, State: StateReady})); n != 1 {
		t.Fatalf("%d checks", n)
	}
	e.ok(e.s.Cancel(in, id, "empty"))
	if left := mustList(e, Filter{Release: id, State: StateReady}); len(left) != 0 {
		t.Fatalf("%+v", left)
	}
	done := e.completeRelease("2", relCommit, "none")
	e.refused(e.s.Cancel(in, done.ID, "x"))
}

// Question 111: the user learns which release is next, also from the answer of complete.
func TestNextReleaseIsOffered(t *testing.T) {
	e := setup(t)
	first := e.completeRelease("1", relCommit, "none")
	e.planned("empty")
	second := e.planned("2")
	e.ready(TaskSpec{Title: "x", Release: second})
	v, err := e.s.DispatchView(e.human)
	e.ok(err)
	if n := v.Activity.NextRelease; n == nil || n.ID != second {
		t.Fatalf("next %+v", n)
	}
	got, err := e.s.CompleteTask(e.caller(RoleInbox, "in1"), first.ReleaseTask, "v1")
	e.ok(err)
	if got.NextRelease == nil || got.NextRelease.ID != second || !strings.Contains(got.Note, "Activate "+second) {
		t.Fatalf("%+v", got)
	}
	if e.release(second).State != RelPlanned {
		t.Fatal("activated without the user")
	}
	_, err = e.s.UpdateItem(e.human, second, map[string]string{"state": "active"})
	e.ok(err)
	v, err = e.s.DispatchView(e.human)
	e.ok(err)
	if v.Activity.NextRelease != nil {
		t.Fatalf("%+v", v.Activity.NextRelease)
	}
}

// Question 111: release_auto runs the releases one after the other.
func TestReleaseAuto(t *testing.T) {
	e := setup(t)
	e.ok(e.s.ConfigSet(e.human, "release_auto", "true"))
	one := e.planned("a")
	e.ready(TaskSpec{Title: "x", Release: one})
	if e.release(one).State != RelPlanned {
		t.Fatal("the first release started without the user")
	}
	e.ok(e.s.Cancel(e.human, mustList(e, Filter{Release: one})[0].ID, "x"))
	e.ok(e.s.Cancel(e.human, one, "x"))
	first := e.completeRelease("1", relCommit, "none")
	e.planned("empty")
	draft := e.planned("draft")
	task, err := e.s.CreateTask(e.human, TaskSpec{Title: "plan", Release: draft, Acceptance: []string{"ok"}})
	e.ok(err)
	later := e.planned("later")
	e.ready(TaskSpec{Title: "z", Release: later})
	if e.release(draft).State != RelPlanned || e.release(later).State != RelPlanned {
		t.Fatal("a release in planning started, or a later one went before it")
	}
	e.ok(e.s.MarkReady(e.human, task.ID, nil))
	if e.release(draft).State != RelActive || e.release(later).State != RelPlanned || e.release(first.ID).State != RelComplete {
		t.Fatalf("%s %s", e.release(draft).State, e.release(later).State)
	}
}
