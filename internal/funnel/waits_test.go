package funnel

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Question 113: a ready task whose dependency is not done looked as if a session could take it.
func TestAReadyTaskShowsWhatItWaitsFor(t *testing.T) {
	e := setup(t)
	first := e.ready(TaskSpec{Title: "first"})
	second := e.ready(TaskSpec{Title: "second", Priority: 9})
	in := e.caller(RoleInbox, "in1")
	v, err := e.s.Dispatch(in, OpUpdateItem, json.RawMessage(`{"id":"`+second+`","fields":{"depends_on":"`+first+`"}}`))
	e.ok(err)
	if u := v.(Updated); !u.OK || !slices.Equal(u.WaitsFor, []string{first}) || !strings.Contains(u.Note, "is held") {
		t.Fatalf("the answer of update_item: %+v", u)
	}
	if got := e.task(second); got.State != StateReady || !slices.Equal(got.WaitsFor, []string{first}) {
		t.Fatalf("get_item: %+v", got)
	}
	items, err := e.s.ListItems(in, Filter{Type: TypeTask})
	e.ok(err)
	for _, r := range items.Rows().Tasks {
		if (r.ID == second) != slices.Equal(r.WaitsFor, []string{first}) {
			t.Fatalf("the row of %s: %+v", r.ID, r)
		}
	}
	if _, got := e.claim("i1"); got != first {
		t.Fatalf("claimed %s", got)
	}
	// An answer without a wait stays short.
	v, err = e.s.Dispatch(in, OpUpdateItem, json.RawMessage(`{"id":"`+second+`","fields":{"depends_on":""}}`))
	e.ok(err)
	if u := v.(Updated); !u.OK || u.WaitsFor != nil || u.Note != "" {
		t.Fatalf("without a dependency: %+v", u)
	}
	// The field is only in answers: the store does not keep it.
	if e.task(second).WaitsFor != nil {
		t.Fatal("the task still waits")
	}
}

// Question 113: a template task with last (the slides of a release) was ready before the work of the release started.
func TestALastTemplateTaskWaitsForTheRelease(t *testing.T) {
	e := setup(t)
	e.ok(e.s.ConfigSet(e.human, "release_templates",
		`[{"title":"Slides","role":"implementer","when":"active","last":true},{"title":"Notes","role":"implementer","when":"active","last":true}]`))
	if err := e.s.ConfigSet(e.human, "release_templates",
		`[{"title":"x","role":"implementer","when":"released","last":true}]`); err == nil {
		t.Fatal("last with released was accepted")
	}
	r, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "2"})
	e.ok(err)
	other := e.ready(TaskSpec{Title: "in the backlog"})
	e.ready(TaskSpec{Title: "a test of the user", Role: RoleHuman, Release: r.ID})
	work := e.ready(TaskSpec{Title: "work", Release: r.ID})
	draft, err := e.s.CreateTask(e.human, TaskSpec{Title: "planned later", Release: r.ID, Acceptance: []string{"x"}})
	e.ok(err)
	if e.release(r.ID).State != RelActive {
		_, err = e.s.UpdateItem(e.human, r.ID, map[string]string{"state": "active"})
		e.ok(err)
	}
	var slides Task
	for _, task := range mustList(e, Filter{Type: TypeTask, Release: r.ID}) {
		if strings.HasPrefix(task.Title, "Slides") {
			slides = task
		}
	}
	if !slides.Last || slides.State != StateReady || !slices.Equal(slides.WaitsFor, []string{work, draft.ID}) {
		t.Fatalf("the slides wait for the work, not for the user, the other last task or the backlog %s: %+v", other, slides)
	}
	if _, got := e.claim("i1"); got != work {
		t.Fatalf("claimed %s", got)
	}
	a, err := e.s.NextItem(e.caller(RoleImplementer, "i2"))
	e.ok(err)
	if a != nil {
		t.Fatalf("next_item gave %s before the work of the release is done", a.Task.ID)
	}
	// A task that waits for the slides does not hold them: no circle.
	_, err = e.s.UpdateItem(e.human, draft.ID, map[string]string{"depends_on": slides.ID})
	e.ok(err)
	if got := e.task(slides.ID).WaitsFor; !slices.Equal(got, []string{work}) {
		t.Fatalf("with a task that depends on the slides: %v", got)
	}
	// A task of the release that is approved but not integrated still holds the slides.
	c := e.caller(RoleImplementer, "i1")
	_, err = e.s.Heartbeat(c, work, "")
	e.ok(err)
	_, err = e.s.Submit(c, work, "happiest/"+work, "abcdef1", "ok")
	e.ok(err)
	v := e.caller(RoleVerifier, "v1")
	_, err = e.s.NextItem(v)
	e.ok(err)
	e.ok(e.s.Approve(v, work, "abcdef1"))
	if got := e.task(slides.ID).WaitsFor; !slices.Equal(got, []string{work}) {
		t.Fatalf("before the integration: %v", got)
	}
	_, err = e.s.Integrated(v, work, "abcdef9")
	e.ok(err)
	a, err = e.s.NextItem(e.caller(RoleImplementer, "i2"))
	e.ok(err)
	if a == nil || !a.Task.Last {
		t.Fatalf("after the work: %+v", a)
	}
}
