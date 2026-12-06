package funnel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Question 80: the role of a session comes from a ticket of the dispatcher, or is inbox for a session that the user
// starts in a project; the role is bound to the session ID.

func TestTicketGivesItsRole(t *testing.T) {
	e := setup(t)
	tk, err := e.s.MakeTicket(e.human, RoleImplementer)
	e.ok(err)
	role, note, err := e.s.BindSession("scm", "s1", "p", tk)
	e.ok(err)
	if role != RoleImplementer || note != "ticket" {
		t.Fatalf("role %q note %q", role, note)
	}
	if got := e.s.RoleOf("p", "s1"); got != RoleImplementer {
		t.Fatalf("RoleOf: %q", got)
	}
}

func TestTicketIsUsedOnce(t *testing.T) {
	e := setup(t)
	tk, err := e.s.MakeTicket(e.human, RoleVerifier)
	e.ok(err)
	if r, _, _ := e.s.BindSession("scm", "s1", "p", tk); r != RoleVerifier {
		t.Fatalf("first: %q", r)
	}
	r, note, err := e.s.BindSession("scm", "s2", "p", tk)
	e.ok(err)
	if r != "" || !strings.Contains(note, "used") {
		t.Fatalf("a used ticket gave role %q (%s)", r, note)
	}
}

func TestExpiredTicketGivesNoRole(t *testing.T) {
	e := setup(t)
	tk, err := e.s.MakeTicket(e.human, RoleImplementer)
	e.ok(err)
	e.clk.advance(TicketTTL + time.Second)
	r, note, err := e.s.BindSession("scm", "s1", "p", tk)
	e.ok(err)
	if r != "" || note != "expired ticket" {
		t.Fatalf("an expired ticket gave role %q (%s)", r, note)
	}
	// Not inbox either: a session with a ticket that is not valid gets no role at all.
	if got := e.s.RoleOf("p", "s1"); got != "" {
		t.Fatalf("bound %q", got)
	}
}

func TestTicketOfAnotherProject(t *testing.T) {
	e := setup(t)
	e.ok(e.s.Init(e.human, "q", "scm"))
	tk, err := e.s.MakeTicket(e.human, RoleImplementer) // project p
	e.ok(err)
	r, note, err := e.s.BindSession("scm", "s1", "q", tk)
	e.ok(err)
	if r != "" || note != "ticket of another project" {
		t.Fatalf("role %q (%s)", r, note)
	}
}

func TestUnknownTicketGivesNoRole(t *testing.T) {
	e := setup(t)
	r, _, err := e.s.BindSession("scm", "s1", "p", "not-a-ticket")
	e.ok(err)
	if r != "" {
		t.Fatalf("role %q", r)
	}
}

func TestUserSessionInAProjectIsInbox(t *testing.T) {
	e := setup(t)
	r, note, err := e.s.BindSession("scm", "u1", "p", "")
	e.ok(err)
	if r != RoleInbox || note != "started by the user" {
		t.Fatalf("role %q (%s)", r, note)
	}
}

func TestNoRoleOutsideAProjectOrForAProbe(t *testing.T) {
	e := setup(t)
	for _, c := range []struct{ session, project string }{{"", "p"}, {"s1", ""}, {"s1", "noproject"}} {
		r, note, err := e.s.BindSession("scm", c.session, c.project, "")
		e.ok(err)
		if r != "" {
			t.Fatalf("%+v: role %q (%s)", c, r, note)
		}
	}
}

func TestBoundRoleSurvivesAResumeAndARestart(t *testing.T) {
	e := setup(t)
	tk, err := e.s.MakeTicket(e.human, RoleImplementer)
	e.ok(err)
	if r, _, _ := e.s.BindSession("scm", "s1", "p", tk); r != RoleImplementer {
		t.Fatal(r)
	}
	// A resume registers the same session again, without a ticket: it keeps its role, it does not become inbox.
	r, note, err := e.s.BindSession("scm", "s1", "p", "")
	e.ok(err)
	if r != RoleImplementer || note != "bound before" {
		t.Fatalf("resume: %q (%s)", r, note)
	}
	// A new service on the same state (a rollout of the daemon pod).
	s2 := New(filepath.Dir(e.dir), e.clk)
	r, _, err = s2.BindSession("scm", "s1", "p", "")
	e.ok(err)
	if r != RoleImplementer {
		t.Fatalf("after a restart: %q", r)
	}
	if _, err := os.Stat(filepath.Join(e.dir, rolesPath)); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyTheUserMakesATicket(t *testing.T) {
	e := setup(t)
	if _, err := e.s.MakeTicket(e.caller(RoleInbox, "u1"), RoleImplementer); err == nil {
		t.Fatal("an inbox session made a ticket")
	}
	if _, err := e.s.MakeTicket(e.human, RoleInbox); err == nil {
		t.Fatal("a ticket for the role inbox")
	}
	if _, err := e.s.MakeTicket(e.human, RoleHuman); err == nil {
		t.Fatal("a ticket for the role human")
	}
	// Through the table of the tools, as the MCP server would call it for a session.
	if _, err := e.s.Dispatch(e.caller(RoleImplementer, "s9"), OpTicket, []byte(`{"role":"implementer"}`)); err == nil {
		t.Fatal("a session made a ticket through Dispatch")
	}
}

func TestBindIsOneCommit(t *testing.T) {
	e := setup(t)
	_, _, err := e.s.BindSession("scm", "u1", "p", "")
	e.ok(err)
	st, err := e.s.open("p")
	e.ok(err)
	log, err := st.git("log", "-1", "--format=%s%n%b")
	e.ok(err)
	if !strings.HasPrefix(log, "bind: u1") || !strings.Contains(log, "Funnel-Role: inbox") {
		t.Fatalf("last commit:\n%s", log)
	}
}

// The bind is a part of the registration in happiest-proxy: the session is registered at once. Else the dispatcher
// sees a session with a role that is not registered (a backend that ended), between the bind and the event
// "registered", and starts a second session (found in the VM test funnel-dispatch).
func TestBindRegistersTheSession(t *testing.T) {
	e := setup(t)
	tk, err := e.s.MakeTicket(e.human, RoleImplementer)
	e.ok(err)
	_, _, err = e.s.BindSession("scm", "s1", "p", tk)
	e.ok(err)
	v, err := e.s.DispatchView(e.human)
	e.ok(err)
	for _, s := range v.Sessions {
		if s.ID == "s1" {
			if !s.Registered || s.Role != RoleImplementer {
				t.Fatalf("after the bind: %+v", s)
			}
			return
		}
	}
	t.Fatalf("the session is not in the view: %+v", v.Sessions)
}

// Question 69: happiest-proxy asks whether a session had a role (it can have ended), in any project, also for a
// prefix of the session ID (Happier must not reach a session with a role through a short form).
func TestSessionRoleInAnyProject(t *testing.T) {
	e := setup(t)
	e.ok(e.s.Init(e.human, "q", "scm"))
	tk, err := e.s.MakeTicket(e.human, RoleVerifier)
	e.ok(err)
	if _, _, err := e.s.BindSession("scm", "verifier-session-1", "p", tk); err != nil {
		t.Fatal(err)
	}
	if r, _, _ := e.s.BindSession("scm", "inbox-session-2", "q", ""); r != RoleInbox {
		t.Fatalf("inbox: %q", r)
	}
	for id, want := range map[string]string{
		"verifier-session-1":  RoleVerifier,
		"verifier-sess":       RoleVerifier,
		"inbox-session-2":     RoleInbox,
		"other-session":       "",
		"verifier-session-10": "",
	} {
		got, err := e.s.SessionRole(id)
		e.ok(err)
		if got != want {
			t.Errorf("SessionRole(%q) = %q, want %q", id, got, want)
		}
	}
	if _, err := e.s.SessionRole(""); err == nil {
		t.Error("SessionRole of an empty ID: no error")
	}
}
