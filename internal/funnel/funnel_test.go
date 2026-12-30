package funnel

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

type env struct {
	t     *testing.T
	s     *Service
	clk   *fakeClock
	dir   string
	human Caller
}

func setup(t *testing.T) *env {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	clk := &fakeClock{t: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	dir := t.TempDir()
	e := &env{t: t, s: New(dir, clk), clk: clk, dir: filepath.Join(dir, "p"),
		human: Caller{User: "scm", Session: "terminal", Role: RoleHuman, Project: "p"}}
	if err := e.s.Init(e.human, "p", "scm"); err != nil {
		t.Fatal(err)
	}
	// The rules of most tests are for a session with more than one task: no limit for the implementer (the default
	// is 1).
	if err := e.s.ConfigSet(e.human, "roles.implementer.tasks_per_session", "0"); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) caller(role, session string) Caller {
	return Caller{User: "scm", Session: session, Role: role, Project: "p"}
}

func (e *env) ok(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) refused(err error) {
	e.t.Helper()
	if err == nil {
		e.t.Fatal("expected an error, got none")
	}
}

// ready makes a task in the state ready.
func (e *env) ready(spec TaskSpec) string {
	e.t.Helper()
	if len(spec.Acceptance) == 0 {
		spec.Acceptance = []string{"it works"}
	}
	task, err := e.s.CreateTask(e.human, spec)
	e.ok(err)
	e.ok(e.s.MarkReady(e.human, task.ID, nil))
	e.clk.advance(time.Second)
	return task.ID
}

func (e *env) task(id string) Task {
	e.t.Helper()
	v, err := e.s.GetItem(e.human, id)
	e.ok(err)
	return v.(Task)
}

func (e *env) release(id string) Release {
	e.t.Helper()
	v, err := e.s.GetItem(e.human, id)
	e.ok(err)
	return v.(Release)
}

func (e *env) state(id, want string) {
	e.t.Helper()
	if got := e.task(id).State; got != want {
		e.t.Fatalf("%s: state %s, want %s", id, got, want)
	}
}

func (e *env) git(args ...string) string {
	e.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", e.dir}, args...)...).CombinedOutput()
	if err != nil {
		e.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// claim lets an implementer session take and start a task.
func (e *env) claim(session string) (Caller, string) {
	e.t.Helper()
	c := e.caller(RoleImplementer, session)
	a, err := e.s.NextItem(c)
	e.ok(err)
	if a == nil {
		e.t.Fatal("next_item gave no task")
	}
	_, err = e.s.Heartbeat(c, a.Task.ID, "")
	e.ok(err)
	return c, a.Task.ID
}

// toReview brings a task through claim and submit.
func (e *env) toReview(session string) (Caller, string) {
	e.t.Helper()
	c, id := e.claim(session)
	_, err := e.s.Submit(c, id, "happiest/"+id, "abcdef1234", "go test ./...: ok")
	e.ok(err)
	return c, id
}

// toApproved brings a task to approved by a verifier session.
func (e *env) toApproved(impl, ver string) (Caller, string) {
	e.t.Helper()
	_, id := e.toReview(impl)
	v := e.caller(RoleVerifier, ver)
	a, err := e.s.NextItem(v)
	e.ok(err)
	if a == nil || a.Task.ID != id {
		e.t.Fatalf("verifier got %+v, want %s", a, id)
	}
	e.ok(e.s.Approve(v, id, "abcdef1234"))
	return v, id
}

func TestInitAndOneCommitForEachOperation(t *testing.T) {
	e := setup(t)
	before := e.git("rev-list", "--count", "HEAD")
	task, err := e.s.CreateTask(e.human, TaskSpec{Title: "x", Acceptance: []string{"a"}})
	e.ok(err)
	if got := e.git("rev-list", "--count", "HEAD"); got == before {
		t.Fatal("create_item made no commit")
	}
	msg := e.git("log", "-1", "--format=%B")
	for _, want := range []string{"create_item: " + task.ID, "Funnel-Session: terminal", "Funnel-Role: human", "Funnel-User: scm"} {
		if !strings.Contains(msg, want) {
			t.Errorf("commit message %q has no %q", msg, want)
		}
	}
	// A read makes no commit.
	n := e.git("rev-list", "--count", "HEAD")
	_, err = e.s.ListItems(e.human, Filter{})
	e.ok(err)
	if e.git("rev-list", "--count", "HEAD") != n {
		t.Fatal("list_items made a commit")
	}
	// The file has a JSON frontmatter and a body.
	raw, err := os.ReadFile(filepath.Join(e.dir, "tasks", task.ID+".md"))
	e.ok(err)
	if !strings.HasPrefix(string(raw), "---\n{") || !strings.Contains(string(raw), "\n---\n\n# x") {
		t.Fatalf("file:\n%s", raw)
	}
	if task.Owner != "scm" {
		t.Fatalf("owner %q", task.Owner)
	}
	// A second service on the same directory reads the same state.
	s2 := New(filepath.Dir(e.dir), e.clk)
	v, err := s2.GetItem(e.human, task.ID)
	e.ok(err)
	if v.(Task).Title != "x" {
		t.Fatal("state not read back")
	}
}

func TestFailedOperationLeavesNoTrace(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "x"})
	head := e.git("rev-parse", "HEAD")
	// complete is refused for a task of the role implementer.
	e.refused(e.s.Complete(e.human, id, "done"))
	if e.git("rev-parse", "HEAD") != head || e.git("status", "--porcelain") != "" {
		t.Fatal("a refused operation changed the repository")
	}
	e.state(id, StateReady)
}

func TestDefinitionOfReady(t *testing.T) {
	e := setup(t)
	dep, err := e.s.CreateTask(e.human, TaskSpec{Title: "dep", Acceptance: []string{"a"}})
	e.ok(err)
	cases := []struct {
		name string
		spec TaskSpec
		adrs map[string]string
		want string
	}{
		{"no acceptance", TaskSpec{Title: "a"}, nil, "no acceptance"},
		{"dependency does not exist", TaskSpec{Title: "b", Acceptance: []string{"x"}, DependsOn: []string{"T-9999"}}, nil, "depends on"},
		{"dependency not done, and another problem", TaskSpec{Title: "b2", DependsOn: []string{dep.ID}}, nil,
			"depends on " + dep.ID + ", which is draft"},
		{"ADR not reported", TaskSpec{Title: "c", Acceptance: []string{"x"}, ADRs: []string{"ADR-0016"}}, nil, "not reported"},
		{"ADR proposed", TaskSpec{Title: "d", Acceptance: []string{"x"}, ADRs: []string{"ADR-0016"}},
			map[string]string{"ADR-0016": "Proposed"}, "Proposed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			task, err := e.s.CreateTask(e.human, tc.spec)
			e.ok(err)
			err = e.s.MarkReady(e.human, task.ID, tc.adrs)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !errors.Is(err, ErrRefused) {
				t.Fatalf("err %v, want %q", err, tc.want)
			}
		})
	}
	ok, err := e.s.CreateTask(e.human, TaskSpec{Title: "e", Acceptance: []string{"x"}, ADRs: []string{"ADR-0016"}})
	e.ok(err)
	e.ok(e.s.MarkReady(e.caller(RoleSpec, "s1"), ok.ID, map[string]string{"ADR-0016": "Accepted"}))
	e.state(ok.ID, StateReady)
	e.refused(e.s.MarkReady(e.human, ok.ID, nil)) // ready -> ready is refused
}

func TestOpenBlockingQuestionBlocksReady(t *testing.T) {
	e := setup(t)
	e.ready(TaskSpec{Title: "x"})
	c, id := e.claim("i1")
	q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "which?", Options: []string{"a", "b"}, Guess: "a", Blocking: true})
	e.ok(err)
	e.state(id, StateBlocked)
	// The task cannot be cancelled and made again ready by mark_ready; it waits for the answer.
	e.ok(e.s.Answer(e.human, q.ID, "b"))
	e.state(id, StateReady)
}

func TestTransitions(t *testing.T) {
	t.Run("draft to ready by spec and inbox", func(t *testing.T) {
		e := setup(t)
		for _, role := range []string{RoleSpec, RoleInbox} {
			task, err := e.s.CreateTask(e.caller(role, role+"1"), TaskSpec{Title: role, Acceptance: []string{"a"}})
			e.ok(err)
			e.ok(e.s.MarkReady(e.caller(role, role+"1"), task.ID, nil))
			e.state(task.ID, StateReady)
		}
		task, err := e.s.CreateTask(e.human, TaskSpec{Title: "x", Acceptance: []string{"a"}})
		e.ok(err)
		e.refused(e.s.MarkReady(e.caller(RoleImplementer, "i1"), task.ID, nil))
	})
	t.Run("ready to claimed to in_progress", func(t *testing.T) {
		e := setup(t)
		id := e.ready(TaskSpec{Title: "x"})
		c := e.caller(RoleImplementer, "i1")
		a, err := e.s.NextItem(c)
		e.ok(err)
		if a.Task.ID != id || a.Branch != "happiest/"+id || a.Worktree != "/workspaces/p/.w/"+id ||
			a.Base != "happiest/integration" {
			t.Fatalf("assignment %+v", a)
		}
		e.state(id, StateClaimed)
		_, err = e.s.Submit(c, id, "b", "c", "t")
		e.refused(err) // claimed -> review is refused
		hb, err := e.s.Heartbeat(c, id, "started")
		e.ok(err)
		if hb.State != StateInProgress {
			t.Fatal(hb.State)
		}
		_, err = e.s.Heartbeat(e.caller(RoleImplementer, "other"), id, "")
		e.refused(err)
	})
	t.Run("in_progress to blocked to ready", func(t *testing.T) {
		e := setup(t)
		id := e.ready(TaskSpec{Title: "x"})
		id2 := e.ready(TaskSpec{Title: "y"})
		c, got := e.claim("i1")
		if got != id {
			t.Fatal(got)
		}
		q, next, err := e.s.Ask(c, AskSpec{Item: id, Text: "?", Options: []string{"a", "b"}, Guess: "a", Blocking: true})
		e.ok(err)
		if next == nil || next.Task.ID != id2 {
			t.Fatalf("next %+v, want %s", next, id2)
		}
		if tk := e.task(id); tk.State != StateBlocked || tk.Lease != nil {
			t.Fatalf("%+v", tk)
		}
		e.refused(e.s.Answer(e.caller(RoleImplementer, "i1"), q.ID, "a")) // an implementer may not answer
		e.ok(e.s.Answer(e.caller(RoleInbox, "in1"), q.ID, "b"))
		e.state(id, StateReady)
	})
	t.Run("in_progress to review", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		c, id := e.claim("i1")
		_, err := e.s.Submit(c, id, "happiest/"+id, "abcdef1", "")
		e.refused(err) // no summary of the tests
		_, err = e.s.Submit(c, id, "happiest/"+id, "abcdef1", "go test: ok")
		e.ok(err)
		if tk := e.task(id); tk.State != StateReview || tk.Lease != nil || tk.SubmittedBy != "i1" {
			t.Fatalf("%+v", tk)
		}
	})
	t.Run("review lease, approve, integrated", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		impl, id := e.toReview("i1")
		_, err := e.s.NextItem(e.caller(RoleVerifier, "i1")) // the submitting session gets no review
		e.ok(err)
		if e.task(id).ReviewLease != nil {
			t.Fatal("the submitting session got the review")
		}
		v := e.caller(RoleVerifier, "v1")
		a, err := e.s.NextItem(v)
		e.ok(err)
		if a.Task.ID != id || a.Commit != "abcdef1234" || e.task(id).ReviewLease.Session != "v1" {
			t.Fatalf("%+v", a)
		}
		e.refused(e.s.Approve(e.caller(RoleVerifier, "v2"), id, "abcdef1234")) // no review lease
		e.refused(e.s.Approve(v, id, "1234567890"))                            // not the submitted commit
		e.refused(e.s.Approve(impl, id, "abcdef1234"))                         // the role implementer may not approve
		_, err = e.s.Integrated(v, id, "fff0000")
		e.refused(err) // review -> done is refused
		e.ok(e.s.Approve(v, id, "abcdef1"))
		if tk := e.task(id); tk.State != StateApproved || tk.ReviewLease == nil {
			t.Fatalf("%+v", tk)
		}
		_, err = e.s.Integrated(v, id, "fff0000")
		e.ok(err)
		if tk := e.task(id); tk.State != StateDone || tk.Integrated != "fff0000" || tk.ReviewLease != nil {
			t.Fatalf("%+v", tk)
		}
	})
	t.Run("review to ready by reject", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		_, id := e.toReview("i1")
		v := e.caller(RoleVerifier, "v1")
		_, err := e.s.NextItem(v)
		e.ok(err)
		_, err = e.s.Reject(v, id, nil)
		e.refused(err)
		_, err = e.s.Reject(v, id, []string{"no test for the error path"})
		e.ok(err)
		tk := e.task(id)
		if tk.State != StateReady || tk.Findings[0] != "no test for the error path" || tk.LastSession != "i1" {
			t.Fatalf("%+v", tk)
		}
		// The implementer takes it again first.
		e.ready(TaskSpec{Title: "newer"})
		a, err := e.s.NextItem(e.caller(RoleImplementer, "i1"))
		e.ok(err)
		if a.Task.ID != id {
			t.Fatalf("got %s, want the rejected %s", a.Task.ID, id)
		}
	})
	t.Run("approved to ready by integration_failed", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		v, id := e.toApproved("i1", "v1")
		_, err := e.s.IntegrationFailed(v, id, "")
		e.refused(err)
		_, err = e.s.IntegrationFailed(v, id, "conflict in go.mod")
		e.ok(err)
		if tk := e.task(id); tk.State != StateReady || !strings.Contains(tk.Findings[0], "conflict") {
			t.Fatalf("%+v", tk)
		}
	})
	t.Run("ready to done by complete, only for human", func(t *testing.T) {
		e := setup(t)
		id := e.ready(TaskSpec{Title: "test on a phone", Role: RoleHuman})
		e.refused(e.s.Complete(e.human, id, " "))
		e.refused(e.s.Complete(e.caller(RoleImplementer, "i1"), id, "ok"))
		e.ok(e.s.Complete(e.caller(RoleInbox, "in1"), id, "passed on Pixel 8"))
		if tk := e.task(id); tk.State != StateDone || tk.Result != "passed on Pixel 8" {
			t.Fatalf("%+v", tk)
		}
		other := e.ready(TaskSpec{Title: "code"})
		e.refused(e.s.Complete(e.human, other, "x"))
	})
	t.Run("cancel from draft, ready, blocked only", func(t *testing.T) {
		e := setup(t)
		d, err := e.s.CreateTask(e.human, TaskSpec{Title: "d"})
		e.ok(err)
		e.ok(e.s.Cancel(e.human, d.ID, "not needed"))
		e.state(d.ID, StateCancelled)
		r := e.ready(TaskSpec{Title: "r"})
		e.refused(e.s.Cancel(e.human, r, ""))
		e.ok(e.s.Cancel(e.caller(RoleInbox, "in1"), r, "obsolete"))
		e.ready(TaskSpec{Title: "b"})
		c, b := e.claim("i1")
		q, _, err := e.s.Ask(c, AskSpec{Item: b, Text: "?", Options: []string{"a", "b"}, Guess: "a", Blocking: true})
		e.ok(err)
		e.ok(e.s.Cancel(e.human, b, "the answer makes it obsolete"))
		v, err := e.s.GetItem(e.human, q.ID)
		e.ok(err)
		if v.(Question).State != QWithdrawn {
			t.Fatal("the question was not withdrawn")
		}
		e.ready(TaskSpec{Title: "p"})
		_, p := e.claim("i2")
		e.refused(e.s.Cancel(e.human, p, "x")) // in_progress cannot be cancelled
	})
}

func TestMayLists(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "x"})
	cases := []struct {
		role string
		call func(c Caller) error
	}{
		{RoleImplementer, func(c Caller) error { _, err := e.s.CreateTask(c, TaskSpec{Title: "y"}); return err }},
		{RoleImplementer, func(c Caller) error { return e.s.Approve(c, id, "x") }},
		{RoleVerifier, func(c Caller) error { _, err := e.s.Submit(c, id, "b", "c", "t"); return err }},
		{RoleVerifier, func(c Caller) error { _, err := e.s.ProposeAmendment(c, "plan 06", "x", "y"); return err }},
		{RoleInbox, func(c Caller) error { _, err := e.s.NextItem(c); return err }},
		{RoleSpec, func(c Caller) error { return e.s.Answer(c, "Q-0001", "x") }},
		{RoleSpec, func(c Caller) error { return e.s.ConfigSet(c, "owner", "x") }},
		{"unknown", func(c Caller) error { _, err := e.s.ListItems(c, Filter{}); return err }},
	}
	for _, tc := range cases {
		err := tc.call(e.caller(tc.role, "s"))
		if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "may not") {
			t.Errorf("%s: err %v, want a refusal of the may list", tc.role, err)
		}
	}
	_, err := e.s.ListItems(Caller{Role: RoleImplementer, Project: "p"}, Filter{})
	e.refused(err) // a session role without a session ID
}

func TestLeases(t *testing.T) {
	t.Run("gone, grace, then ready", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		e.s.SessionRegistered("i1")
		_, id := e.claim("i1")
		e.s.SessionGone("i1")
		e.clk.advance(14 * time.Minute)
		e.ok(e.s.Sweep(e.human))
		e.state(id, StateInProgress)
		e.clk.advance(2 * time.Minute)
		e.ok(e.s.Sweep(e.human))
		tk := e.task(id)
		if tk.State != StateReady || tk.Lease != nil || tk.LastSession != "i1" || tk.Branch != "happiest/"+id {
			t.Fatalf("%+v", tk)
		}
	})
	t.Run("comes back within the grace time", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		_, id := e.claim("i1")
		e.s.SessionGone("i1")
		e.clk.advance(10 * time.Minute)
		e.s.SessionRegistered("i1")
		e.clk.advance(10 * time.Minute)
		e.ok(e.s.Sweep(e.human))
		e.state(id, StateInProgress)
	})
	t.Run("claimed, no call for two hours", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		a, err := e.s.NextItem(e.caller(RoleImplementer, "i1"))
		e.ok(err)
		e.clk.advance(119 * time.Minute)
		e.ok(e.s.Sweep(e.human))
		e.state(a.Task.ID, StateClaimed)
		e.clk.advance(2 * time.Minute)
		e.ok(e.s.Sweep(e.human))
		e.state(a.Task.ID, StateReady)
		if n := e.task(a.Task.ID).Notes; len(n) == 0 || !strings.Contains(n[len(n)-1], "made no call") {
			t.Fatalf("notes %v", n)
		}
	})
	t.Run("a restart: sync gives the grace time", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		_, id := e.claim("i1")
		s2 := New(filepath.Dir(e.dir), e.clk) // the service restarts
		e.ok(s2.SyncSessions("p", []string{"other"}))
		e.clk.advance(16 * time.Minute)
		e.ok(s2.Sweep(e.human))
		v, err := s2.GetItem(e.human, id)
		e.ok(err)
		if v.(Task).State != StateReady {
			t.Fatalf("%+v", v)
		}
	})
	t.Run("review lease ends, the task stays in review", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		_, id := e.toReview("i1")
		_, err := e.s.NextItem(e.caller(RoleVerifier, "v1"))
		e.ok(err)
		e.s.SessionGone("v1")
		e.clk.advance(16 * time.Minute)
		e.ok(e.s.Sweep(e.human))
		if tk := e.task(id); tk.State != StateReview || tk.ReviewLease != nil {
			t.Fatalf("%+v", tk)
		}
		a, err := e.s.NextItem(e.caller(RoleVerifier, "v2"))
		e.ok(err)
		if a == nil || a.Task.ID != id {
			t.Fatal("another verifier did not get the task")
		}
	})
	t.Run("a probe registers nothing", func(t *testing.T) {
		e := setup(t)
		e.s.SessionRegistered("")
		if len(e.s.registered) != 0 {
			t.Fatal("a probe was registered")
		}
	})
}

func TestNextItemOrder(t *testing.T) {
	t.Run("release order, priority, age; backlog last", func(t *testing.T) {
		e := setup(t)
		r1, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.38", Target: "happiest/a"})
		e.ok(err)
		r2, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.39", Target: "happiest/b"})
		e.ok(err)
		_, err = e.s.UpdateItem(e.human, r1.ID, map[string]string{"state": "active"})
		e.ok(err)
		_, err = e.s.UpdateItem(e.human, r2.ID, map[string]string{"state": "active"})
		e.ok(err)
		backlog := e.ready(TaskSpec{Title: "backlog", Priority: 9})
		b1 := e.ready(TaskSpec{Title: "b low", Release: r2.ID})
		a1 := e.ready(TaskSpec{Title: "a old", Release: r1.ID})
		a2 := e.ready(TaskSpec{Title: "a new high", Release: r1.ID, Priority: 5})
		a3 := e.ready(TaskSpec{Title: "a new", Release: r1.ID})
		var got []string
		for i := range 5 {
			a, err := e.s.NextItem(e.caller(RoleImplementer, "s"+string(rune('0'+i))))
			e.ok(err)
			got = append(got, a.Task.ID)
		}
		want := []string{a2, a1, a3, b1, backlog}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("order %v, want %v", got, want)
		}
	})
	t.Run("one active release: no backlog and no planned release on its target", func(t *testing.T) {
		e := setup(t)
		r1, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.38"})
		e.ok(err)
		r2, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.39"})
		e.ok(err)
		e.ready(TaskSpec{Title: "backlog"})
		e.ready(TaskSpec{Title: "later", Release: r2.ID})
		_, err = e.s.UpdateItem(e.human, r1.ID, map[string]string{"state": "active"})
		e.ok(err)
		_, err = e.s.UpdateItem(e.human, r2.ID, map[string]string{"state": "active"})
		e.refused(err) // the same target branch
		a, err := e.s.NextItem(e.caller(RoleImplementer, "i1"))
		e.ok(err)
		if a != nil {
			t.Fatalf("got %s while a release is active on the target", a.Task.ID)
		}
	})
	t.Run("findings above a severity first", func(t *testing.T) {
		e := setup(t)
		e.ok(e.s.ConfigSet(e.human, "finding_severity_first", "high"))
		e.ready(TaskSpec{Title: "step", Priority: 9})
		e.ready(TaskSpec{Title: "low finding", Kind: KindFinding, Severity: "low", Priority: 8})
		f := e.ready(TaskSpec{Title: "high finding", Kind: KindFinding, Severity: "high"})
		a, err := e.s.NextItem(e.caller(RoleImplementer, "i1"))
		e.ok(err)
		if a.Task.ID != f {
			t.Fatalf("got %s, want %s", a.Task.ID, f)
		}
	})
	t.Run("a ready task is kept 15 minutes for its registered session", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		e.s.SessionRegistered("i1")
		c, id := e.claim("i1")
		e.ready(TaskSpec{Title: "other"})
		q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "?", Options: []string{"a", "b"}, Guess: "a", Blocking: true})
		e.ok(err)
		e.ok(e.s.Answer(e.human, q.ID, "a"))
		a, err := e.s.NextItem(e.caller(RoleImplementer, "i2"))
		e.ok(err)
		if a != nil && a.Task.ID == id {
			t.Fatal("i2 got the task that is kept for i1")
		}
		e.clk.advance(16 * time.Minute)
		a, err = e.s.NextItem(e.caller(RoleImplementer, "i3"))
		e.ok(err)
		if a == nil || a.Task.ID != id {
			t.Fatalf("after the hold, got %+v", a)
		}
	})
	t.Run("tasks_per_session", func(t *testing.T) {
		e := setup(t)
		e.ok(e.s.ConfigSet(e.human, "roles.implementer.tasks_per_session", "1"))
		e.ready(TaskSpec{Title: "x"})
		e.ready(TaskSpec{Title: "y"})
		c, _ := e.toReview("i1")
		a, err := e.s.NextItem(c)
		e.ok(err)
		if a != nil {
			t.Fatal("a session at its limit got a task")
		}
	})
	t.Run("verifier: approved before review, and its limit of one task", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		e.ready(TaskSpec{Title: "y"})
		_, approved := e.toApproved("i1", "v1")
		e.s.SessionGone("v1")
		e.clk.advance(16 * time.Minute)
		// The answer of submit gave i1 the second task already.
		i1 := e.caller(RoleImplementer, "i1")
		review := e.task(approved).ID
		for _, tk := range mustList(e, Filter{Type: TypeTask, State: StateClaimed}) {
			review = tk.ID
		}
		_, err := e.s.Heartbeat(i1, review, "")
		e.ok(err)
		_, err = e.s.Submit(i1, review, "happiest/"+review, "abcdef1234", "ok")
		e.ok(err)
		v2 := e.caller(RoleVerifier, "v2")
		a, err := e.s.NextItem(v2)
		e.ok(err)
		if a.Task.ID != approved {
			t.Fatalf("got %s, want the approved %s before %s", a.Task.ID, approved, review)
		}
		_, err = e.s.Integrated(v2, approved, "fff0001")
		e.ok(err)
		a, err = e.s.NextItem(v2)
		e.ok(err)
		if a != nil {
			t.Fatal("the verifier got a second task (tasks_per_session 1)")
		}
	})
}

func TestQuestions(t *testing.T) {
	t.Run("options and guess are mandatory", func(t *testing.T) {
		e := setup(t)
		_, _, err := e.s.Ask(e.caller(RoleSpec, "s1"), AskSpec{Text: "?", Options: []string{"a"}, Guess: "a"})
		e.refused(err)
		_, _, err = e.s.Ask(e.caller(RoleSpec, "s1"), AskSpec{Text: "?", Options: []string{"a", "b"}})
		e.refused(err)
	})
	t.Run("forced blocking: an ADR, a requirement, a subject", func(t *testing.T) {
		e := setup(t)
		e.ok(e.s.ConfigSet(e.human, "blocking_subjects", `["release branch"]`))
		// An ADR or a requirement counts in the refs only (question 101); a subject of the project counts in the text.
		for text, refs := range map[string][]string{"Does it permit it?": {"ADR-0016"}, "Is it still true?": {"R12"},
			"Which Release Branch?": nil} {
			e.ready(TaskSpec{Title: text})
			c, id := e.claim("i-" + text[:4])
			q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: text, Options: []string{"a", "b"}, Guess: "a", Refs: refs})
			e.ok(err)
			if !q.Blocking || !q.Forced {
				t.Errorf("%q: not forced blocking", text)
			}
			e.state(id, StateBlocked)
		}
		e.ready(TaskSpec{Title: "cites"})
		cc, cid := e.claim("i-cites")
		q, _, err := e.s.Ask(cc, AskSpec{Item: cid, Text: "ADR-0016 says x; which name?", Options: []string{"a", "b"}, Guess: "a"})
		e.ok(err)
		if q.Blocking || q.Forced {
			t.Errorf("an ADR in the text only made the question blocking")
		}
		e.state(cid, StateInProgress)
		e.ready(TaskSpec{Title: "z"})
		c, id := e.claim("i9")
		q, _, err = e.s.Ask(c, AskSpec{Item: id, Text: "tabs or spaces?", Options: []string{"a", "b"}, Guess: "a"})
		e.ok(err)
		if q.Blocking {
			t.Fatal("a plain question was made blocking")
		}
		e.state(id, StateInProgress)
	})
	t.Run("ask needs the lease", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		a, err := e.s.NextItem(e.caller(RoleImplementer, "i1"))
		e.ok(err)
		_, _, err = e.s.Ask(e.caller(RoleImplementer, "i2"), AskSpec{Item: a.Task.ID, Text: "?", Options: []string{"a", "b"},
			Guess: "a"})
		e.refused(err)
		_, _, err = e.s.Ask(e.caller(RoleImplementer, "i2"), AskSpec{Item: a.Task.ID, Text: "?", Options: []string{"a", "b"},
			Guess: "a", Blocking: true})
		e.refused(err)
		e.state(a.Task.ID, StateClaimed)
	})
	t.Run("answer against the guess: flag in review, finding when done", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		c, id := e.claim("i1")
		q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "?", Options: []string{"a", "b"}, Guess: "a"})
		e.ok(err)
		_, err = e.s.Submit(c, id, "happiest/"+id, "abcdef1234", "ok")
		e.ok(err)
		e.ok(e.s.Answer(e.human, q.ID, "b"))
		if tk := e.task(id); len(tk.GuessContradict) != 1 {
			t.Fatalf("not flagged: %+v", tk)
		}
		in, err := e.s.Inbox(e.human, 0)
		e.ok(err)
		if len(in.Flagged) != 1 {
			t.Fatal("the inbox does not show the flag")
		}
		_, err = e.s.Heartbeat(e.caller(RoleImplementer, "i1"), id, "")
		e.refused(err) // the session does not hold the task any more
	})
	t.Run("answer against the guess of a done task: a finding", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "z"})
		c3, z := e.claim("i3")
		q2, _, err := e.s.Ask(c3, AskSpec{Item: z, Text: "?", Options: []string{"a", "b"}, Guess: "a"})
		e.ok(err)
		// A second question, which the user confirms later.
		q3, _, err := e.s.Ask(c3, AskSpec{Item: z, Text: "??", Options: []string{"c", "d"}, Guess: "c"})
		e.ok(err)
		_, err = e.s.Submit(c3, z, "happiest/"+z, "abcdef1234", "ok")
		e.ok(err)
		v3 := e.caller(RoleVerifier, "v3")
		_, err = e.s.NextItem(v3)
		e.ok(err)
		e.ok(e.s.Approve(v3, z, "abcdef1234"))
		_, err = e.s.Integrated(v3, z, "fff0002")
		e.ok(err)
		// Question 99: the task is done, so the service closed the questions with the guess, not confirmed.
		in, err := e.s.Inbox(e.human, 1)
		e.ok(err)
		if in.Open != 0 || len(in.Questions) != 0 || in.DecidedCount != 2 || len(in.Decided) != 2 || in.Decided[0].Answer == "" {
			t.Fatalf("inbox after the task is done: %+v", in)
		}
		in, err = e.s.InboxOf(e.human, InboxFilter{IDs: []string{q2.ID}})
		e.ok(err)
		if len(in.Questions) != 1 || !in.Questions[0].Unconfirmed || in.Questions[0].Answer != "a" || in.Questions[0].Note != NotConfirmed {
			t.Fatalf("the decided question by its ID: %+v", in)
		}
		// The user confirms one: no task, and it leaves the list.
		res, err := e.s.AnswerBatch(e.human, []AnswerSpec{{ID: q3.ID, Recommended: true}})
		e.ok(err)
		if !res[0].OK || res[0].Finding != "" {
			t.Fatalf("confirm: %+v", res)
		}
		// The user decides against the other one: a finding in draft, which the user starts.
		e.ok(e.s.Answer(e.human, q2.ID, "b"))
		if in, _ = e.s.Inbox(e.human, 1); in.DecidedCount != 0 {
			t.Fatalf("decided after the answers: %+v", in)
		}
		e.refused(e.s.Answer(e.human, q2.ID, "a")) // answered by the user: closed
		items, err := e.s.ListItems(e.human, Filter{Type: TypeTask, State: StateDraft})
		e.ok(err)
		found := false
		for _, tk := range items.Tasks {
			found = found || (tk.Kind == KindFinding && tk.Parent == z)
		}
		if !found {
			t.Fatal("no finding for the done task")
		}
	})
	t.Run("heartbeat gives the answers once", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		c, id := e.claim("i1")
		q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "?", Options: []string{"a", "b"}, Guess: "a"})
		e.ok(err)
		e.ok(e.s.Answer(e.human, q.ID, "a"))
		hb, err := e.s.Heartbeat(c, id, "")
		e.ok(err)
		if len(hb.Answers) != 1 || hb.Answers[0].Answer != "a" {
			t.Fatalf("%+v", hb)
		}
		hb, err = e.s.Heartbeat(c, id, "")
		e.ok(err)
		if len(hb.Answers) != 0 {
			t.Fatal("the answer came twice")
		}
	})
	t.Run("a verifier parks a review", func(t *testing.T) {
		e := setup(t)
		e.ready(TaskSpec{Title: "x"})
		_, id := e.toReview("i1")
		v := e.caller(RoleVerifier, "v1")
		_, err := e.s.NextItem(v)
		e.ok(err)
		q, _, err := e.s.Ask(v, AskSpec{Item: id, Text: "?", Options: []string{"a", "b"}, Guess: "a", Blocking: true})
		e.ok(err)
		if tk := e.task(id); tk.State != StateReview || tk.ReviewLease != nil {
			t.Fatalf("%+v", tk)
		}
		a, err := e.s.NextItem(e.caller(RoleVerifier, "v2"))
		e.ok(err)
		if a != nil {
			t.Fatal("a verifier got a review with an open blocking question")
		}
		e.ok(e.s.Answer(e.human, q.ID, "a"))
		a, err = e.s.NextItem(e.caller(RoleVerifier, "v2"))
		e.ok(err)
		if a == nil || a.Task.ID != id {
			t.Fatal("no review after the answer")
		}
	})
}

func TestSpecCannotChangeTheOrder(t *testing.T) {
	e := setup(t)
	spec := e.caller(RoleSpec, "s1")
	r, err := e.s.CreateRelease(spec, ReleaseSpec{Name: "0.38"})
	e.ok(err)
	if r.State != RelPlanned {
		t.Fatal(r.State)
	}
	task, err := e.s.CreateTask(spec, TaskSpec{Title: "x", Release: r.ID, Priority: 3, Acceptance: []string{"a"}})
	e.ok(err)
	_, err = e.s.UpdateItem(spec, task.ID, map[string]string{"priority": "7"}) // draft: direct
	e.ok(err)
	e.ok(e.s.MarkReady(spec, task.ID, nil))
	pid, err := e.s.UpdateItem(spec, task.ID, map[string]string{"priority": "9"})
	e.ok(err)
	if pid == "" || e.task(task.ID).Priority != 7 {
		t.Fatal("the change of a ready task was not a proposal")
	}
	_, err = e.s.UpdateItem(spec, task.ID, map[string]string{"title": "y"})
	e.refused(err)
	rid, err := e.s.UpdateItem(spec, r.ID, map[string]string{"state": "active"})
	e.ok(err)
	if e.release(r.ID).State != RelPlanned {
		t.Fatal("spec activated a release")
	}
	in, err := e.s.Inbox(e.human, 0)
	e.ok(err)
	if len(in.Proposals) != 2 {
		t.Fatalf("proposals %+v", in.Proposals)
	}
	e.ok(e.s.Answer(e.caller(RoleInbox, "in1"), pid, "reject"))
	e.ok(e.s.Answer(e.human, rid, "accept"))
	if e.task(task.ID).Priority != 7 || e.release(r.ID).State != RelActive {
		t.Fatal("the answers were not applied")
	}
	e.refused(func() error {
		_, err := e.s.UpdateItem(e.human, r.ID, map[string]string{"state": "planned"})
		return err
	}())
}

func TestReleaseLifecycle(t *testing.T) {
	e := setup(t)
	e.ok(e.s.ConfigSet(e.human, "release_templates",
		`[{"title":"Change VERSION","role":"implementer","when":"active"},{"title":"Rotate the upgrade test","role":"implementer","when":"released"}]`))
	r, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.38"})
	e.ok(err)
	next, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.39"})
	e.ok(err)
	_, err = e.s.UpdateItem(e.human, r.ID, map[string]string{"state": "active"})
	e.ok(err)
	items, err := e.s.ListItems(e.human, Filter{Type: TypeTask, Release: r.ID})
	e.ok(err)
	if len(items.Tasks) != 1 || !strings.HasPrefix(items.Tasks[0].Title, "Change VERSION") {
		t.Fatalf("templates %+v", items.Tasks)
	}
	phone := e.ready(TaskSpec{Title: "test on a phone", Role: RoleHuman, Release: r.ID})
	e.ready(TaskSpec{Title: "feature", Release: r.ID})

	// Two tasks through review and integration. The answer of submit gives the implementer the second task.
	va, first := e.toApproved("ia", "va")
	_, err = e.s.Integrated(va, first, "c0ffee0a")
	e.ok(err)
	ia := e.caller(RoleImplementer, "ia")
	second := mustList(e, Filter{Type: TypeTask, State: StateClaimed})[0].ID
	_, err = e.s.Heartbeat(ia, second, "")
	e.ok(err)
	_, err = e.s.Submit(ia, second, "happiest/"+second, "abcdef1234", "ok")
	e.ok(err)
	vb := e.caller(RoleVerifier, "vb")
	_, err = e.s.NextItem(vb)
	e.ok(err)
	e.ok(e.s.Approve(vb, second, "abcdef1234"))
	_, err = e.s.Integrated(vb, second, "c0ffee0b")
	e.ok(err)
	if e.release(r.ID).State != RelActive {
		t.Fatal("complete with an open human task")
	}
	e.ok(e.s.Complete(e.human, phone, "passed on Pixel 8"))

	// All tasks are done: the service makes the check task.
	items, err = e.s.ListItems(e.human, Filter{Type: TypeTask, Release: r.ID, State: StateReady})
	e.ok(err)
	if len(items.Tasks) != 1 || items.Tasks[0].Kind != KindCheck || items.Tasks[0].CheckCommit != "c0ffee0b" {
		t.Fatalf("check task %+v", items.Tasks)
	}
	check := items.Tasks[0].ID
	// The session of the last integration does not get the check.
	a, err := e.s.NextItem(e.caller(RoleVerifier, "vb"))
	e.ok(err)
	if a != nil && a.Task.ID == check {
		t.Fatal("the session of the last integration got the check")
	}
	cv := e.caller(RoleVerifier, "vc")
	a, err = e.s.NextItem(cv)
	e.ok(err)
	if a == nil || a.Task.ID != check || a.Commit != "c0ffee0b" {
		t.Fatalf("%+v", a)
	}
	_, err = e.s.ReportCheck(cv, check, "c0ffee0b", true, "check: 68 of 68 passed", "none")
	e.ok(err)
	rel := e.release(r.ID)
	if rel.State != RelComplete || rel.ReleaseTask == "" {
		t.Fatalf("release %+v", rel)
	}
	rt := e.task(rel.ReleaseTask)
	if rt.Role != RoleHuman || rt.Kind != KindRelease || !strings.Contains(rt.Acceptance[0], "c0ffee0b") {
		t.Fatalf("release task %+v", rt)
	}

	// A new task puts the release back to active and cancels the release task.
	late := e.ready(TaskSpec{Title: "late fix", Release: r.ID})
	if e.release(r.ID).State != RelActive || e.task(rt.ID).State != StateCancelled {
		t.Fatal("the release did not go back to active")
	}
	e.ok(e.s.Cancel(e.human, late, "not for 0.38"))
	// The check is still valid for the last integration: complete again, with a new release task.
	rel = e.release(r.ID)
	if rel.State != RelComplete || rel.ReleaseTask == rt.ID {
		t.Fatalf("release %+v", rel)
	}
	e.ok(e.s.Complete(e.human, rel.ReleaseTask, "v0.38.0"))
	rel = e.release(r.ID)
	if rel.State != RelReleased || rel.Tag != "v0.38.0" {
		t.Fatalf("release %+v", rel)
	}
	items, err = e.s.ListItems(e.human, Filter{Type: TypeTask, Release: next.ID})
	e.ok(err)
	if len(items.Tasks) != 1 || !items.Tasks[0].AfterTag || !strings.HasPrefix(items.Tasks[0].Title, "Rotate") {
		t.Fatalf("after-tag tasks %+v", items.Tasks)
	}
}

func TestReleaseCheckFailsAndNewIntegration(t *testing.T) {
	e := setup(t)
	r, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "1"})
	e.ok(err)
	_, err = e.s.UpdateItem(e.human, r.ID, map[string]string{"state": "active"})
	e.ok(err)
	e.ready(TaskSpec{Title: "x", Release: r.ID})
	v, id := e.toApproved("i1", "v1")
	_, err = e.s.Integrated(v, id, "aaa1111")
	e.ok(err)
	cv := e.caller(RoleVerifier, "v2")
	a, err := e.s.NextItem(cv)
	e.ok(err)
	_, err = e.s.ReportCheck(cv, a.Task.ID, "aaa1111", false, "vm-test edge failed", "none")
	e.ok(err)
	if e.release(r.ID).State != RelActive {
		t.Fatal("complete after a failed check")
	}
	items, err := e.s.ListItems(e.human, Filter{Type: TypeTask, Release: r.ID, State: StateReady})
	e.ok(err)
	if len(items.Tasks) != 1 || items.Tasks[0].Kind != KindFinding {
		t.Fatalf("finding %+v", items.Tasks)
	}
	// The fix goes through, a new check task comes for the new commit.
	fix, fid := e.toApproved("i2", "v3")
	if fid != items.Tasks[0].ID {
		t.Fatalf("got %s", fid)
	}
	_, err = e.s.Integrated(fix, fid, "bbb2222")
	e.ok(err)
	items, err = e.s.ListItems(e.human, Filter{Type: TypeTask, Release: r.ID, State: StateReady})
	e.ok(err)
	if len(items.Tasks) != 1 || items.Tasks[0].Kind != KindCheck || items.Tasks[0].CheckCommit != "bbb2222" {
		t.Fatalf("%+v", items.Tasks)
	}
	// A report on an old commit does not complete the release.
	cv2 := e.caller(RoleVerifier, "v4")
	a, err = e.s.NextItem(cv2)
	e.ok(err)
	_, err = e.s.ReportCheck(cv2, a.Task.ID, "aaa1111", true, "old", "none")
	e.ok(err)
	if e.release(r.ID).State == RelComplete {
		t.Fatal("a check of an old commit completed the release")
	}
}

func TestAmendmentAndInbox(t *testing.T) {
	e := setup(t)
	task, err := e.s.ProposeAmendment(e.caller(RoleImplementer, "i1"), "plan 06, Leases", "set the grace to 30 min", "VM tests")
	e.ok(err)
	if task.Role != RoleSpec || task.State != StateDraft || task.Amendment != "plan 06, Leases" {
		t.Fatalf("%+v", task)
	}
	e.ready(TaskSpec{Title: "phone", Role: RoleHuman})
	in, err := e.s.Inbox(e.caller(RoleInbox, "in1"), 0)
	e.ok(err)
	if len(in.Amendments) != 1 || len(in.HumanTasks) != 1 {
		t.Fatalf("%+v", in)
	}
	rm, err := e.s.Roadmap(e.human)
	e.ok(err)
	if len(rm) != 1 || rm[0].Release.Name != "backlog" {
		t.Fatalf("%+v", rm)
	}
}

func TestIDsAndConfig(t *testing.T) {
	e := setup(t)
	e.ok(e.s.ConfigSet(e.human, "first_numbers.question", "391"))
	e.ok(e.s.ConfigSet(e.human, "id_formats.task", "S-%d"))
	t1, err := e.s.CreateTask(e.human, TaskSpec{Title: "a", Aliases: []string{"question 130"}})
	e.ok(err)
	t2, err := e.s.CreateTask(e.human, TaskSpec{Title: "b"})
	e.ok(err)
	if t1.ID != "S-1" || t2.ID != "S-2" || t1.Aliases[0] != "question 130" {
		t.Fatalf("%s %s", t1.ID, t2.ID)
	}
	e.ok(e.s.Cancel(e.human, t2.ID, "x"))
	t3, err := e.s.CreateTask(e.human, TaskSpec{Title: "c"})
	e.ok(err)
	if t3.ID != "S-3" {
		t.Fatalf("a number was used again: %s", t3.ID)
	}
	e.ready(TaskSpec{Title: "q"})
	c, id := e.claim("i1")
	q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "?", Options: []string{"a", "b"}, Guess: "a"})
	e.ok(err)
	if q.ID != "Q-0391" {
		t.Fatal(q.ID)
	}
	for _, bad := range [][2]string{{"id_formats.task", "T-%s"}, {"id_formats.task", "a/%d"}, {"leases.grace", "soon"},
		{"first_numbers.task", "0"}, {"no_such_key", "1"}, {"integration_method", "squash"}} {
		if err := e.s.ConfigSet(e.human, bad[0], bad[1]); err == nil {
			t.Errorf("config set %s %s was accepted", bad[0], bad[1])
		}
	}
	v, err := e.s.ConfigGet(e.human, "roles.verifier.tasks_per_session")
	e.ok(err)
	if v != "1" {
		t.Fatal(v)
	}
	e.refused(e.s.Init(e.human, "p", "scm"))    // exists already
	e.refused(e.s.Init(e.human, "../x", "scm")) // a bad name
	e.refused(e.s.Init(e.caller(RoleSpec, "s"), "q", "scm"))
}

func mustList(e *env, f Filter) []Task {
	e.t.Helper()
	items, err := e.s.ListItems(e.human, f)
	e.ok(err)
	return items.Tasks
}

// Question 73: a session with the role inbox changes the order of the work directly.
func TestInboxChangesTheOrderDirectly(t *testing.T) {
	e := setup(t)
	inbox := e.caller(RoleInbox, "in1")
	r, err := e.s.CreateRelease(inbox, ReleaseSpec{Name: "0.38"})
	e.ok(err)
	id := e.ready(TaskSpec{Title: "x", Release: r.ID, Priority: 1})
	for _, ch := range []struct{ id, k, v string }{{id, "priority", "8"}, {r.ID, "order", "5"}, {r.ID, "state", "active"}} {
		pid, err := e.s.UpdateItem(inbox, ch.id, map[string]string{ch.k: ch.v})
		e.ok(err)
		if pid != "" {
			t.Fatalf("%s=%s from inbox made the proposal %s", ch.k, ch.v, pid)
		}
	}
	rel := e.release(r.ID)
	if e.task(id).Priority != 8 || rel.Order != 5 || rel.State != RelActive {
		t.Fatalf("task %+v release %+v", e.task(id), rel)
	}
	if msg := e.git("log", "-1", "--format=%B"); !strings.Contains(msg, "Funnel-Session: in1") ||
		!strings.Contains(msg, "Funnel-Role: inbox") {
		t.Fatalf("commit %q", msg)
	}
	// The role spec still makes a proposal.
	pid, err := e.s.UpdateItem(e.caller(RoleSpec, "s1"), id, map[string]string{"priority": "2"})
	e.ok(err)
	if pid == "" || e.task(id).Priority != 8 {
		t.Fatal("spec changed the order without a proposal")
	}
}

// Question 74: a release that integrated no code completes with a check of the head of the target branch.
func TestReleaseWithoutIntegration(t *testing.T) {
	for _, onlyCancelled := range []bool{false, true} {
		e := setup(t)
		r, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.38.1"})
		e.ok(err)
		_, err = e.s.UpdateItem(e.human, r.ID, map[string]string{"state": "active"})
		e.ok(err)
		id := e.ready(TaskSpec{Title: "test on a phone", Role: RoleHuman, Release: r.ID})
		if onlyCancelled {
			e.ok(e.s.Cancel(e.human, id, "not needed"))
		} else {
			e.ok(e.s.Complete(e.human, id, "passed"))
		}
		checks := mustList(e, Filter{Type: TypeTask, Release: r.ID, State: StateReady})
		if len(checks) != 1 || checks[0].Kind != KindCheck || checks[0].CheckCommit != "" ||
			!strings.Contains(checks[0].Acceptance[0], "head of happiest/integration") {
			t.Fatalf("check task %+v", checks)
		}
		v := e.caller(RoleVerifier, "v1")
		a, err := e.s.NextItem(v)
		e.ok(err)
		if a == nil || a.Task.ID != checks[0].ID {
			t.Fatalf("%+v", a)
		}
		_, err = e.s.ReportCheck(v, a.Task.ID, "0123456789ab", true, "check: all passed", "none")
		e.ok(err)
		rel := e.release(r.ID)
		if rel.State != RelComplete || rel.CheckPassed != "0123456789ab" {
			t.Fatalf("release %+v", rel)
		}
		if rt := e.task(rel.ReleaseTask); !strings.Contains(rt.Acceptance[0], "0123456789ab") {
			t.Fatalf("release task %+v", rt)
		}
		// A later integration makes the check of the head invalid.
		w := e.ready(TaskSpec{Title: "late", Release: r.ID})
		if e.release(r.ID).State != RelActive {
			t.Fatal("not active after a new task")
		}
		_ = w
	}
}

// Question 75: the template tasks after a tag count for the next release.
func TestAfterTagTasksCountForTheNextRelease(t *testing.T) {
	e := setup(t)
	e.ok(e.s.ConfigSet(e.human, "release_templates",
		`[{"title":"Rotate the upgrade test","role":"implementer","when":"released"}]`))
	r1, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "1"})
	e.ok(err)
	r2, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "2"})
	e.ok(err)
	_, err = e.s.UpdateItem(e.human, r1.ID, map[string]string{"state": "active"})
	e.ok(err)
	// Release 1: one human task, the check of the head, the release task.
	h := e.ready(TaskSpec{Title: "phone", Role: RoleHuman, Release: r1.ID})
	e.ok(e.s.Complete(e.human, h, "ok"))
	v := e.caller(RoleVerifier, "v1")
	a, err := e.s.NextItem(v)
	e.ok(err)
	_, err = e.s.ReportCheck(v, a.Task.ID, "1111111", true, "ok", "none")
	e.ok(err)
	e.ok(e.s.Complete(e.human, e.release(r1.ID).ReleaseTask, "v1"))
	after := mustList(e, Filter{Type: TypeTask, Release: r2.ID})
	if len(after) != 1 || !after[0].AfterTag {
		t.Fatalf("after-tag tasks %+v", after)
	}
	// Release 2 has only the after-tag task: it is not done, thus no check task and no completion.
	_, err = e.s.UpdateItem(e.human, r2.ID, map[string]string{"state": "active"})
	e.ok(err)
	rm, err := e.s.Roadmap(e.human)
	e.ok(err)
	for _, view := range rm {
		if view.Release.ID == r2.ID && !strings.Contains(strings.Join(view.DoneProblems, ";"), after[0].ID) {
			t.Fatalf("the after-tag task does not count: %v", view.DoneProblems)
		}
	}
	if n := len(mustList(e, Filter{Type: TypeTask, Release: r2.ID, State: StateReady})); n != 1 {
		t.Fatalf("%d ready tasks in release 2, want only the after-tag task", n)
	}
}

// Question 76: a finding of the service is ready at once, for the role implementer, in the release of the task.
func TestFindingsOfTheServiceStayInTheRelease(t *testing.T) {
	e := setup(t)
	r, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "1"})
	e.ok(err)
	_, err = e.s.UpdateItem(e.human, r.ID, map[string]string{"state": "active"})
	e.ok(err)
	e.ready(TaskSpec{Title: "x", Release: r.ID})
	c, id := e.claim("i1")
	q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "?", Options: []string{"a", "b"}, Guess: "a"})
	e.ok(err)
	_, err = e.s.Submit(c, id, "happiest/"+id, "abcdef1234", "ok")
	e.ok(err)
	v := e.caller(RoleVerifier, "v1")
	_, err = e.s.NextItem(v)
	e.ok(err)
	e.ok(e.s.Approve(v, id, "abcdef1234"))
	_, err = e.s.Integrated(v, id, "aaa1111")
	e.ok(err)
	e.ok(e.s.Answer(e.human, q.ID, "b")) // against the guess of a done task
	// The full check fails too.
	cv := e.caller(RoleVerifier, "v2")
	a, err := e.s.NextItem(cv)
	e.ok(err)
	if a == nil || a.Task.Kind != KindCheck {
		t.Fatalf("%+v", a)
	}
	_, err = e.s.ReportCheck(cv, a.Task.ID, "aaa1111", false, "vm test failed", "none")
	e.ok(err)
	findings := mustList(e, Filter{Type: TypeTask, Kind: KindFinding})
	if len(findings) != 2 {
		t.Fatalf("findings %+v", findings)
	}
	for _, f := range findings {
		// The finding of an answer against the guess of a done task is a draft (question 99).
		want := StateReady
		if strings.Contains(f.Title, "against the guess") {
			want = StateDraft
		}
		if f.State != want || f.Role != RoleImplementer || f.Release != r.ID {
			t.Fatalf("finding %+v", f)
		}
	}
}
