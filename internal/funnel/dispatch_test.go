package funnel

import (
	"context"
	"testing"
	"time"
)

func TestDispatchView(t *testing.T) {
	e := setup(t)
	if _, err := e.s.DispatchView(e.caller(RoleImplementer, "i1")); err == nil {
		t.Fatal("a session read the dispatch view")
	}
	t1 := e.ready(TaskSpec{Title: "one", Role: RoleImplementer})
	e.ready(TaskSpec{Title: "two", Role: RoleImplementer})
	e.s.NoteSession(SessionInfo{ID: "i1", Role: RoleImplementer, Project: "p"})
	e.s.NoteSession(SessionInfo{ID: "x", Project: "p"}) // no role: not a session of the funnel
	e.s.SessionRegistered("i1")
	c := e.caller(RoleImplementer, "i1")
	n, err := e.s.NextItem(c)
	e.ok(err)
	if n.Task.ID != t1 {
		t.Fatalf("next_item: %s", n.Task.ID)
	}
	_, err = e.s.Heartbeat(c, t1, "")
	e.ok(err)
	q, _, err := e.s.Ask(c, AskSpec{Item: t1, Text: "which?", Options: []string{"a", "b"}, Guess: "a", Blocking: false})
	e.ok(err)
	v, err := e.s.DispatchView(e.human)
	e.ok(err)
	if v.Work[RoleImplementer] != 1 || v.Work[RoleVerifier] != 0 {
		t.Fatalf("work: %v", v.Work)
	}
	if len(v.Sessions) != 1 || v.Sessions[0].ID != "i1" || !v.Sessions[0].Registered ||
		len(v.Sessions[0].Holds) != 1 || v.Sessions[0].ToolCalls != 3 || v.Sessions[0].Held != 1 {
		t.Fatalf("sessions: %+v", v.Sessions)
	}
	if len(v.Questions) != 0 {
		t.Fatalf("a question that does not block needs no notification: %+v", v.Questions)
	}
	if v.Roles[RoleImplementer].BackendIDFor(RoleImplementer) != "happiest-implementer" ||
		v.Roles[RoleVerifier].PermissionModeFor() != "yolo" {
		t.Fatalf("role defaults: %+v", v.Roles)
	}
	// A blocking question: one notification, then marked.
	_, _, err = e.s.Ask(c, AskSpec{Item: t1, Text: "really?", Options: []string{"a", "b"}, Guess: "a", Blocking: true})
	e.ok(err)
	v, _ = e.s.DispatchView(e.human)
	if len(v.Questions) != 1 || v.Questions[0].Item != t1 {
		t.Fatalf("questions: %+v", v.Questions)
	}
	e.ok(e.s.MarkNotified(e.human, []string{v.Questions[0].ID}))
	v, _ = e.s.DispatchView(e.human)
	if len(v.Questions) != 0 {
		t.Fatalf("notified question again: %+v", v.Questions)
	}
	_ = q
	// The session goes away, and the grace time ends. The answer puts t1 back to ready; the view names i1 as the
	// session to wake.
	e.s.SessionGone("i1")
	e.clk.advance(16 * time.Minute)
	for _, qq := range e.s.projects["p"].questions {
		if qq.State == QOpen && qq.Blocking {
			e.ok(e.s.Answer(e.human, qq.ID, "a"))
		}
	}
	v, _ = e.s.DispatchView(e.human)
	// The blocking question gave the second task to i1 too; both name i1.
	if len(v.Wake) != 2 || v.Wake[0].Task != t1 || v.Wake[0].Session != "i1" || !v.Wake[0].InWork ||
		v.Wake[1].Session != "i1" {
		t.Fatalf("wake: %+v", v.Wake)
	}
}

func TestWaitChangeAndModelLimit(t *testing.T) {
	e := setup(t)
	g := e.s.Generation()
	done := make(chan uint64)
	go func() { done <- e.s.WaitChange(context.Background(), g) }()
	e.s.SessionRegistered("S")
	select {
	case got := <-done:
		if got == g {
			t.Fatal("same generation")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("WaitChange did not return")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if got := e.s.WaitChange(ctx, e.s.Generation()); got != e.s.Generation() {
		t.Fatal("timeout gives another generation")
	}
	until := e.clk.Now().Add(time.Hour)
	e.s.SetModelLimit("limit_day", "", until)
	e.s.SetModelLimit("limit_session", "S", time.Time{})
	e.s.SetModelLimit("bogus", "", time.Time{})
	v, err := e.s.DispatchView(e.human)
	e.ok(err)
	if !v.ModelLimitUntil.Equal(until) {
		t.Fatalf("limit: %v", v.ModelLimitUntil)
	}
	e.clk.advance(time.Hour)
	v, _ = e.s.DispatchView(e.human)
	if !v.ModelLimitUntil.IsZero() {
		t.Fatal("the limit did not end")
	}
	if !e.s.limitSessions["S"] {
		t.Fatal("session limit not recorded")
	}
}
