package funnel

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Question 119: a new session of the user becomes the updates session, one time and for good.
func TestStartUpdates(t *testing.T) {
	e := setup(t)
	bind := func(id string) Caller {
		t.Helper()
		role, _, err := e.s.BindSession("scm", id, "p", "")
		e.ok(err)
		return e.s.Current(e.caller(role, id))
	}
	c := bind("up1")
	v, err := e.s.Dispatch(c, OpStartUpdates, json.RawMessage(`{}`))
	e.ok(err)
	if u := v.(UpdatesStarted); u.Every != ProgressDefault || u.Brief != DefaultBriefs[RoleUpdates] || u.Note != "" {
		t.Fatalf("the answer: %+v", u)
	}
	// The proxy still says inbox; the service knows better, also in the list of the registry.
	if got := e.s.Current(e.caller(RoleInbox, "up1")); got.Role != RoleUpdates {
		t.Fatalf("the role now: %q", got.Role)
	}
	e.s.NoteSession(SessionInfo{ID: "up1", Role: RoleInbox, Project: "p"})
	view, err := e.s.DispatchView(e.human)
	e.ok(err)
	i := slices.IndexFunc(view.Sessions, func(sv SessionView) bool { return sv.ID == "up1" })
	if i < 0 || view.Sessions[i].Role != RoleUpdates || view.Sessions[i].Title != "updates: p" {
		t.Fatalf("the sessions: %+v", view.Sessions)
	}
	// It reads, and it changes nothing.
	c = e.s.Current(c)
	for _, op := range []string{OpProgress, OpSessions, OpRoadmap, OpListItems} {
		_, err := e.s.Dispatch(c, op, json.RawMessage(`{}`))
		e.ok(err)
	}
	for _, op := range May[RoleInbox] {
		if slices.Contains(May[RoleUpdates], op) {
			continue
		}
		if _, err := e.s.Dispatch(c, op, json.RawMessage(`{"id":"T-0001"}`)); err == nil || !strings.Contains(err.Error(), "may not call") {
			t.Errorf("%s: %v", op, err)
		}
	}
	// A resume, also after a restart of the service, keeps the role and gives its brief.
	s2 := New(e.s.stateDir, nil)
	role, note, err := s2.BindSession("scm", "up1", "p", "")
	e.ok(err)
	if role != RoleUpdates || note != "bound before" {
		t.Fatalf("after a restart: %q %q", role, note)
	}
	out, err := s2.HookStart(c)
	e.ok(err)
	if !strings.Contains(out, "updates session") || strings.Contains(out, "The inbox:") {
		t.Fatalf("the brief: %s", out)
	}

	// The session in which the user works as the inbox keeps its role.
	in := bind("in1")
	_, err = e.s.Dispatch(in, OpInbox, json.RawMessage(`{}`))
	e.ok(err)
	_, err = e.s.Dispatch(in, OpStartUpdates, json.RawMessage(`{}`))
	e.refused(err)
	if got := e.s.Current(in); got.Role != RoleInbox {
		t.Fatalf("the inbox has the role %q", got.Role)
	}
	_, err = e.s.Dispatch(e.caller(RoleImplementer, "i1"), OpStartUpdates, json.RawMessage(`{}`))
	e.refused(err)

	// The reports are off: the answer says so.
	e.ok(e.s.ConfigSet(e.human, "progress_report", "off"))
	u, err := e.s.StartUpdates(bind("up2"))
	e.ok(err)
	if u.Every != "off" || u.Note == "" {
		t.Fatalf("with the reports off: %+v", u)
	}
}
