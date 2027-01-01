package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/scm2342/happiest/internal/funnel"
)

type clock struct{ t time.Time }

func (c *clock) Now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

// fakeHappier records the calls of the dispatcher in order.
type fakeHappier struct {
	calls []string
	// titles and archived are not in calls: most tests do not look at them.
	titles     map[string]string
	archived   []string
	archiveErr error
	creates    []CreateOptions
	n          int
	createErr  error
}

// Create records "create <backend>/<role of the tag> <id>": the backend is the one entry `happiest`; the role of the
// session comes from its ticket (question 80).
func (f *fakeHappier) Create(_ context.Context, o CreateOptions) (string, error) {
	what := o.Backend + "/" + o.Tag[strings.LastIndex(o.Tag, "-")+1:]
	if f.createErr != nil {
		f.calls = append(f.calls, "create-failed "+what)
		return "", f.createErr
	}
	f.n++
	id := fmt.Sprintf("new%d", f.n)
	f.creates = append(f.creates, o)
	f.calls = append(f.calls, "create "+what+" "+id)
	return id, nil
}
func (f *fakeHappier) Send(_ context.Context, s, m string) error {
	f.calls = append(f.calls, "send "+s+" "+m)
	return nil
}
func (f *fakeHappier) Stop(_ context.Context, s string) error {
	f.calls = append(f.calls, "stop "+s)
	return nil
}
func (f *fakeHappier) SetTitle(_ context.Context, s, title string) error {
	if f.titles == nil {
		f.titles = map[string]string{}
	}
	f.titles[s] = title
	return nil
}
func (f *fakeHappier) Archive(_ context.Context, s string) error {
	if f.archiveErr != nil {
		return f.archiveErr
	}
	f.archived = append(f.archived, s)
	return nil
}
func (f *fakeHappier) Notify(_ context.Context, t, _ string) error {
	f.calls = append(f.calls, "notify "+t)
	return nil
}

// take gives the calls since the last take.
func (f *fakeHappier) take() []string {
	c := f.calls
	f.calls = nil
	return c
}

// inproc is the local socket of the service, in the process.
type inproc struct{ svc *funnel.Service }

func (l inproc) call(project, tool string, args any, out any) error {
	raw, _ := json.Marshal(args)
	v, err := l.svc.Dispatch(funnel.Caller{User: "scm", Session: "dispatcher", Role: funnel.RoleHuman, Project: project},
		tool, raw)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	data, _ := json.Marshal(v)
	return json.Unmarshal(data, out)
}
func (l inproc) Projects() ([]string, error) {
	var out []string
	return out, l.call("", funnel.OpProjects, nil, &out)
}
func (l inproc) View(p string) (funnel.DispatchView, error) {
	var v funnel.DispatchView
	return v, l.call(p, funnel.OpDispatchView, nil, &v)
}
func (l inproc) MarkNotified(p string, ids []string) error {
	return l.call(p, funnel.OpNotified, map[string]any{"ids": ids}, nil)
}
func (l inproc) MarkPushed(p string, ids []string) error {
	return l.call(p, funnel.OpPushed, map[string]any{"ids": ids}, nil)
}
func (l inproc) MarkArchived(p string, ids []string) error {
	return l.call(p, funnel.OpArchived, map[string]any{"ids": ids}, nil)
}
func (l inproc) MarkStartTold(p string, ids []string) error {
	return l.call(p, funnel.OpStartTold, map[string]any{"ids": ids}, nil)
}
func (l inproc) Wait(ctx context.Context, since uint64) (uint64, error) {
	return l.svc.WaitChange(ctx, since), nil
}
func (l inproc) Ticket(p, role string) (string, error) {
	var out struct {
		Ticket string `json:"ticket"`
	}
	return out.Ticket, l.call(p, funnel.OpTicket, map[string]any{"role": role}, &out)
}

type env struct {
	t     *testing.T
	dir   string
	clk   *clock
	svc   *funnel.Service
	h     *fakeHappier
	d     *Dispatcher
	human funnel.Caller
}

func setup(t *testing.T) *env {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	e := &env{t: t, dir: t.TempDir(), clk: &clock{t: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)},
		h: &fakeHappier{}, human: funnel.Caller{User: "scm", Session: "terminal", Role: funnel.RoleHuman, Project: "p"}}
	e.svc = funnel.New(e.dir, e.clk)
	e.ok(e.svc.Init(e.human, "p", "scm"))
	// The rules of most tests are for a session with more than one task: no limit for the implementer (the default
	// is 1).
	e.ok(e.svc.ConfigSet(e.human, "roles.implementer.tasks_per_session", "0"))
	// Most tests let much time pass: no progress report in them.
	e.ok(e.svc.ConfigSet(e.human, "progress_report", "off"))
	e.newDispatcher()
	return e
}

func (e *env) newDispatcher() {
	// Most tests have sessions without a Stop hook: a finished session stops at once.
	e.d = &Dispatcher{Happier: e.h, Funnel: inproc{e.svc}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: e.clk.Now, Sleep: func(time.Duration) {}, FinishGraceTime: new(time.Duration)}
}

func (e *env) ok(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) tick() []string {
	e.t.Helper()
	e.ok(e.d.Tick(context.Background()))
	return e.h.take()
}

func (e *env) ready(title, role string) string {
	e.t.Helper()
	task, err := e.svc.CreateTask(e.human, funnel.TaskSpec{Title: title, Role: role, Acceptance: []string{"works"}})
	e.ok(err)
	e.ok(e.svc.MarkReady(e.human, task.ID, nil))
	e.clk.advance(time.Second)
	return task.ID
}

// session registers a session of a role, as happiest-proxy does.
func (e *env) session(id, role string) funnel.Caller {
	e.svc.NoteSession(funnel.SessionInfo{ID: id, Role: role, Project: "p"})
	e.svc.SessionRegistered(id)
	return funnel.Caller{User: "scm", Session: id, Role: role, Project: "p"}
}

func (e *env) op(c funnel.Caller, tool string, args map[string]any) any {
	e.t.Helper()
	raw, _ := json.Marshal(args)
	v, err := e.svc.Dispatch(c, tool, raw)
	e.ok(err)
	return v
}

// claim takes the next task and starts it (next_item, heartbeat).
func (e *env) claim(c funnel.Caller) string {
	e.t.Helper()
	n := e.op(c, funnel.OpNextItem, nil).(funnel.Next)
	if n.Next == nil {
		e.t.Fatal("next_item gave no task")
	}
	e.op(c, funnel.OpHeartbeat, map[string]any{"task": n.Next.Task.ID})
	return n.Next.Task.ID
}

func want(t *testing.T, got []string, prefixes ...string) {
	t.Helper()
	if len(got) != len(prefixes) {
		t.Fatalf("calls: got %q, want %d calls %q", got, len(prefixes), prefixes)
	}
	for i, p := range prefixes {
		if !strings.HasPrefix(got[i], p) {
			t.Fatalf("call %d: got %q, want prefix %q (all: %q)", i, got[i], p, got)
		}
	}
}

func TestReadyTaskStartsASession(t *testing.T) {
	e := setup(t)
	e.ready("one", funnel.RoleImplementer)
	want(t, e.tick(), "create happiest/implementer new1")
	o := e.h.creates[0]
	if o.Path != "/workspaces/p" || o.Env[TicketEnv] == "" || o.PermissionMode != "yolo" ||
		o.Tag != "funnel-p-implementer" || o.Title != "implementer: starting" || !strings.Contains(o.Prompt, "next_item") {
		t.Fatalf("create options: %+v", o)
	}
	// The started session did not register yet: no second session.
	want(t, e.tick())
	// It registers and takes the task: still no second session (max_sessions 1).
	c := e.session("new1", funnel.RoleImplementer)
	e.claim(c)
	e.ready("two", funnel.RoleImplementer)
	want(t, e.tick())
}

func TestMaxSessionsAndBackendID(t *testing.T) {
	e := setup(t)
	e.ok(e.svc.ConfigSet(e.human, "roles.implementer", `{"max_sessions":2,"credential":"subscription","backend_id":"impl","permission_mode":"default"}`))
	for i := range 3 {
		e.ready(fmt.Sprintf("t%d", i), funnel.RoleImplementer)
	}
	want(t, e.tick(), "create impl/implementer new1", "create impl/implementer new2")
	if e.h.creates[0].PermissionMode != "default" {
		t.Fatalf("permission mode: %q", e.h.creates[0].PermissionMode)
	}
}

func TestParkedTaskContinuesAfterTheAnswer(t *testing.T) {
	e := setup(t)
	c := e.session("S", funnel.RoleImplementer)
	t1 := e.ready("first", funnel.RoleImplementer)
	e.ready("second", funnel.RoleImplementer)
	if got := e.claim(c); got != t1 {
		t.Fatalf("claimed %s, want %s", got, t1)
	}
	asked := e.op(c, funnel.OpAsk, map[string]any{"item": t1, "question": "which way?", "options": []string{"a", "b"},
		"guess": "a", "blocking": true}).(funnel.Asked)
	if asked.Next == nil {
		t.Fatal("ask gave no next task")
	}
	// One notification for the blocking question; the session works, so no start and no message.
	want(t, e.tick(), "notify happiest: question "+asked.Question.ID)
	want(t, e.tick())
	// The session submits the second task and stops (idle). The user answers: the first task is ready again.
	e.op(c, funnel.OpHeartbeat, map[string]any{"task": asked.Next.Task.ID})
	e.op(c, funnel.OpSubmit, map[string]any{"task": asked.Next.Task.ID, "branch": "happiest/x", "commit": "abc1234",
		"tests": "ok"})
	e.ok(e.svc.Answer(e.human, asked.Question.ID, "b"))
	// The submitted task needs a verifier.
	want(t, e.tick(), "send S Your task "+t1+" of the work funnel is ready again", "create happiest/verifier new1")
	// Pending: no second message.
	want(t, e.tick())
}

func TestGoneSessionWithATaskIsStoppedThenWoken(t *testing.T) {
	e := setup(t)
	c := e.session("S", funnel.RoleImplementer)
	t1 := e.ready("one", funnel.RoleImplementer)
	e.claim(c)
	e.svc.SessionGone("S")
	slept := 0
	e.d.Sleep = func(d time.Duration) { slept++ }
	want(t, e.tick(), "stop S", "send S Continue with your task "+t1)
	if slept != 1 {
		t.Fatalf("no wait between stop and send")
	}
	// The new backend did not register yet: no second stop (it would end the resume).
	want(t, e.tick())
	// It comes back and makes a call: the dispatcher does nothing more.
	e.session("S", funnel.RoleImplementer)
	e.op(c, funnel.OpHeartbeat, map[string]any{"task": t1})
	want(t, e.tick())
}

func TestLaterTaskWakesAStoppedSession(t *testing.T) {
	e := setup(t)
	c := e.session("S", funnel.RoleImplementer)
	e.op(c, funnel.OpListItems, nil) // a call: the session is alive
	e.svc.SessionGone("S")
	want(t, e.tick(), "stop S")
	want(t, e.tick())
	e.ready("later", funnel.RoleImplementer)
	// The known session is woken (session/load in Happier), not a new one started; no second stop.
	want(t, e.tick(), "send S A task of the work funnel is ready")
}

func TestIdleRegisteredSessionGetsAMessage(t *testing.T) {
	e := setup(t)
	c := e.session("S", funnel.RoleImplementer)
	e.op(c, funnel.OpListItems, nil)
	e.ready("one", funnel.RoleImplementer)
	want(t, e.tick(), "send S A task of the work funnel is ready")
}

func TestTwoFailedStartsStopTheRole(t *testing.T) {
	e := setup(t)
	e.ready("one", funnel.RoleImplementer)
	want(t, e.tick(), "create happiest/implementer new1")
	// new1 registers and ends without a call.
	e.session("new1", funnel.RoleImplementer)
	e.clk.advance(time.Second)
	e.svc.SessionGone("new1")
	want(t, e.tick(), "stop new1", "create happiest/implementer new2")
	// new2 never registers.
	e.clk.advance(PendingTimeout)
	want(t, e.tick(), "notify happiest: role implementer stopped")
	e.clk.advance(30 * time.Minute)
	want(t, e.tick())
	// After the pause the dispatcher tries again; the other roles were never stopped.
	e.clk.advance(RolePause)
	want(t, e.tick(), "create happiest/implementer new3")
}

func TestCreateErrorsCountAsFailedStarts(t *testing.T) {
	e := setup(t)
	e.h.createErr = errors.New("no backend")
	e.ready("one", funnel.RoleImplementer)
	e.ready("check", funnel.RoleVerifier)
	if err := e.d.Tick(context.Background()); err == nil {
		t.Fatal("no error")
	}
	want(t, e.h.take(), "create-failed happiest/implementer", "create-failed happiest/verifier")
	_ = e.d.Tick(context.Background())
	got := e.h.take()
	want(t, got, "create-failed happiest/implementer", "notify happiest: role implementer stopped",
		"create-failed happiest/verifier", "notify happiest: role verifier stopped")
	want(t, e.tick())
}

func TestSuccessResetsTheFailures(t *testing.T) {
	e := setup(t)
	e.ready("one", funnel.RoleImplementer)
	e.ready("two", funnel.RoleImplementer)
	want(t, e.tick(), "create happiest/implementer new1")
	e.clk.advance(PendingTimeout)
	want(t, e.tick(), "create happiest/implementer new2")
	c := e.session("new2", funnel.RoleImplementer)
	e.claim(c)
	want(t, e.tick())
	if e.d.failures[key{"p", funnel.RoleImplementer}] != 0 {
		t.Fatalf("failures not reset: %v", e.d.failures)
	}
}

func TestDailyModelLimitStopsAllRoles(t *testing.T) {
	e := setup(t)
	e.svc.SetModelLimit("limit_day", "", e.clk.Now().Add(5*time.Hour))
	e.ready("one", funnel.RoleImplementer)
	want(t, e.tick(), "notify happiest: the daily limit")
	want(t, e.tick())
	e.clk.advance(5 * time.Hour)
	want(t, e.tick(), "create happiest/implementer")
}

func TestVerifierIsStoppedAfterItsTask(t *testing.T) {
	e := setup(t)
	impl := e.session("I", funnel.RoleImplementer)
	t1 := e.ready("one", funnel.RoleImplementer)
	e.claim(impl)
	e.op(impl, funnel.OpSubmit, map[string]any{"task": t1, "branch": "happiest/" + t1, "commit": "abc1234",
		"tests": "ok"})
	want(t, e.tick(), "create happiest/verifier new1")
	v := e.session("new1", funnel.RoleVerifier)
	n := e.op(v, funnel.OpNextItem, nil).(funnel.Next)
	if n.Next == nil || n.Next.Task.ID != t1 {
		t.Fatalf("verifier got %+v", n.Next)
	}
	e.op(v, funnel.OpReject, map[string]any{"task": t1, "findings": []string{"no test"}})
	// tasks_per_session 1: the dispatcher stops the verifier; the implementer gets a message for the task again.
	want(t, e.tick(), "stop new1", "send I Your task "+t1)
}

func TestRestartOfServiceAndDispatcher(t *testing.T) {
	e := setup(t)
	c := e.session("S", funnel.RoleImplementer)
	t1 := e.ready("one", funnel.RoleImplementer)
	e.claim(c)
	e.ready("two", funnel.RoleImplementer)
	// A rollout: a new service on the same state, an empty registry, a new dispatcher.
	e.svc = funnel.New(e.dir, e.clk)
	e.ok(e.svc.SyncAll(nil))
	e.newDispatcher()
	// The session that held t1 is stopped and woken. It counts for max_sessions (1): no new session for the second
	// task.
	want(t, e.tick(), "stop S", "send S Continue with your task "+t1)
	e.ok(e.svc.ConfigSet(e.human, "roles.implementer.max_sessions", "2"))
	want(t, e.tick(), "create happiest/implementer new1")
}

func TestSessionLimitStopsTheSession(t *testing.T) {
	e := setup(t)
	e.ready("one", funnel.RoleImplementer)
	want(t, e.tick(), "create happiest/implementer new1")
	c := e.session("new1", funnel.RoleImplementer)
	t1 := e.claim(c)
	e.svc.SetModelLimit("limit_session", "new1", time.Time{})
	// It holds a task: not stopped yet. When its lease ends (it makes no call), the task needs a new session.
	want(t, e.tick())
	e.op(c, funnel.OpAsk, map[string]any{"item": t1, "question": "q", "options": []string{"a", "b"}, "guess": "a",
		"blocking": true})
	got := e.tick()
	want(t, got, "notify happiest: question", "stop new1")
}

func TestSessionID(t *testing.T) {
	for _, tc := range []struct{ out, want string }{
		{`log line` + "\n" + `{"ok":true,"session":{"sessionId":"abc"}}`, "abc"},
		{`{"id":"x1","title":"t"}`, "x1"},
	} {
		got, err := SessionID([]byte(tc.out))
		if err != nil || got != tc.want {
			t.Fatalf("SessionID(%q) = %q, %v; want %q", tc.out, got, err, tc.want)
		}
	}
	if _, err := SessionID([]byte("no json")); err == nil {
		t.Fatal("no error for no JSON")
	}
}

// Question 80: the dispatcher starts each session with the one backend entry and a ticket; the ticket gives the
// role when the session registers.
func TestStartsWithATicket(t *testing.T) {
	e := setup(t)
	e.ready("one", funnel.RoleImplementer)
	want(t, e.tick(), "create happiest/implementer new1")
	o := e.h.creates[0]
	tk := o.Env[TicketEnv]
	if o.Backend != funnel.DefaultBackendID || tk == "" || len(o.Env) != 1 {
		t.Fatalf("create options %+v", o)
	}
	role, note, err := e.svc.BindSession("scm", "new1", "p", tk)
	e.ok(err)
	if role != funnel.RoleImplementer {
		t.Fatalf("the ticket gave %q (%s)", role, note)
	}
	// The same ticket gives no role a second time.
	if role, _, _ := e.svc.BindSession("scm", "other", "p", tk); role != "" {
		t.Fatalf("a used ticket gave %q", role)
	}
}

// A paused role (roles.<role>.paused): no new session, no wake; next_item gives the role no task. The user stops
// the agents with it (docs/user-guide.md, "Stop the agents").
func TestPausedRoleStartsAndWakesNothing(t *testing.T) {
	e := setup(t)
	e.ok(e.svc.ConfigSet(e.human, "roles.implementer.paused", "true"))
	e.ready("one", funnel.RoleImplementer)
	want(t, e.tick())
	c := e.session("s1", funnel.RoleImplementer)
	if n := e.op(c, funnel.OpNextItem, nil).(funnel.Next); n.Next != nil {
		t.Fatalf("next_item gave %s to a paused role", n.Next.Task.ID)
	}
	want(t, e.tick())
	e.ok(e.svc.ConfigSet(e.human, "roles.implementer.paused", "false"))
	want(t, e.tick(), "send s1")
}

// New questions go to the session of the user (the role inbox) when it is idle: its last turn ended, and nothing
// came after it. Some questions give one message, and each question is sent once.
func TestNewQuestionsGoToTheIdleSessionOfTheUser(t *testing.T) {
	e := setup(t)
	in := e.session("IN", funnel.RoleInbox)
	c := e.session("S", funnel.RoleImplementer)
	t1 := e.ready("first", funnel.RoleImplementer)
	e.claim(c)
	ask := func(text string) string {
		t.Helper()
		return e.op(c, funnel.OpAsk, map[string]any{"item": t1, "question": text, "options": []string{"a", "b"},
			"guess": "a"}).(funnel.Asked).Question.ID
	}
	stop := func(c funnel.Caller) {
		t.Helper()
		if block, _, err := e.svc.HookStop(c, funnel.StopInput{}); err != nil || block {
			t.Fatalf("the Stop hook of the inbox: %v %v", block, err)
		}
	}
	q1 := ask("which name?")
	// The session of the user is not idle (no turn ended): nothing, also after the settle time.
	want(t, e.tick())
	e.clk.advance(time.Minute)
	want(t, e.tick())
	// The turn ends. The session must be idle for the settle time.
	stop(in)
	want(t, e.tick())
	q2 := ask("which colour?")
	e.clk.advance(PushSettle)
	got := e.tick()
	want(t, got, "send IN [happiest] The work funnel has 2 new questions for the user: "+q1+", "+q2+".")
	// Each question is sent once, also when the session is idle again.
	stop(in)
	e.clk.advance(time.Minute)
	want(t, e.tick())
	// A prompt of the user starts a turn: a new question waits until the turn ends and the settle time is over.
	e.svc.HookPrompt(in)
	q3 := ask("which size?")
	e.clk.advance(time.Minute)
	want(t, e.tick())
	stop(in)
	want(t, e.tick())
	e.clk.advance(PushSettle)
	want(t, e.tick(), "send IN [happiest] The work funnel has 1 new question for the user: "+q3+".")

	// Two idle sessions: the one that the user used last. A session that ended gets nothing.
	in2 := e.session("IN2", funnel.RoleInbox)
	stop(in)
	e.clk.advance(time.Second)
	stop(in2)
	q4 := ask("which font?")
	want(t, e.tick())
	e.clk.advance(PushSettle)
	want(t, e.tick(), "send IN2 [happiest] The work funnel has 1 new question for the user: "+q4+".")
	stop(in2)
	e.svc.SessionGone("IN2")
	e.svc.SessionGone("IN")
	q5 := ask("which icon?")
	e.clk.advance(time.Minute)
	want(t, e.tick(), "stop IN", "stop IN2") // as for each session whose backend ended
	e.clk.advance(time.Minute)
	want(t, e.tick())

	// roles.inbox.paused switches the messages off.
	in3 := e.session("IN3", funnel.RoleInbox)
	stop(in3)
	e.ok(e.svc.ConfigSet(e.human, "roles.inbox.paused", "true"))
	e.clk.advance(time.Minute)
	want(t, e.tick())
	e.clk.advance(time.Minute)
	want(t, e.tick())
	e.ok(e.svc.ConfigSet(e.human, "roles.inbox.paused", "false"))
	want(t, e.tick())
	e.clk.advance(PushSettle)
	want(t, e.tick(), "send IN3 [happiest] The work funnel has 1 new question for the user: "+q5+".")
	// A tool call of the session (it shows the inbox) is work: the session is not idle.
	e.op(in3, funnel.OpInbox, map[string]any{"limit": 5})
	v, err := e.svc.DispatchView(e.human)
	e.ok(err)
	for _, sv := range v.Sessions {
		if sv.ID == "IN3" && !sv.IdleSince.IsZero() {
			t.Fatalf("IN3 is idle after a tool call: %+v", sv)
		}
	}
	if len(v.Push) != 0 {
		t.Fatalf("questions that wait for a message: %+v", v.Push)
	}
}

// done brings a task to done: a verifier approves and integrates it.
func (e *env) done(impl funnel.Caller, task, verifier string) {
	e.t.Helper()
	e.op(impl, funnel.OpSubmit, map[string]any{"task": task, "branch": "happiest/" + task, "commit": "abc1234",
		"tests": "ok"})
	v := e.session(verifier, funnel.RoleVerifier)
	if n := e.op(v, funnel.OpNextItem, nil).(funnel.Next); n.Next == nil || n.Next.Task.ID != task {
		e.t.Fatalf("the verifier got %+v", n.Next)
	}
	e.op(v, funnel.OpApprove, map[string]any{"task": task, "commit": "abc1234"})
	e.op(v, funnel.OpIntegrated, map[string]any{"task": task, "commit": "def5678"})
	e.svc.SessionGone(verifier)
}

func (e *env) inboxIdle(id string) funnel.Caller {
	e.t.Helper()
	in := e.session(id, funnel.RoleInbox)
	if block, _, err := e.svc.HookStop(in, funnel.StopInput{}); err != nil || block {
		e.t.Fatalf("the Stop hook of the inbox: %v %v", block, err)
	}
	return in
}

// The event idle: work ran, and now no session holds a task and none can start one. The user gets one notification
// and one message to the idle session of the user (the default mode both), after the settle time.
func TestNoWorkRunsIsToldOnce(t *testing.T) {
	e := setup(t)
	e.inboxIdle("IN")
	// No work ran yet: nothing is told.
	e.clk.advance(5 * time.Minute)
	want(t, e.tick())
	c := e.session("S", funnel.RoleImplementer)
	t1 := e.ready("first", funnel.RoleImplementer)
	want(t, e.tick(), "send S A task of the work funnel is ready")
	e.claim(c)
	e.clk.advance(5 * time.Minute)
	want(t, e.tick())
	e.op(c, funnel.OpHeartbeat, map[string]any{"task": t1})
	// The task is done. The time between two tasks is shorter than the settle time: nothing yet.
	e.done(c, t1, "V1")
	want(t, e.tick(), "stop V1")
	e.clk.advance(IdleSettle - time.Second)
	want(t, e.tick())
	e.clk.advance(time.Second)
	got := e.tick()
	want(t, got, "notify happiest: no work runs (p)", "send IN [happiest] No work runs in the work funnel of the project p now. All tasks are done.")
	// Once.
	e.clk.advance(10 * time.Minute)
	want(t, e.tick())

	// Work again, then all that is left waits for the user: a blocking question and a task of the user.
	t2 := e.ready("second", funnel.RoleImplementer)
	e.ready("test on the phone", funnel.RoleHuman)
	want(t, e.tick(), "send S A task of the work funnel is ready")
	if got := e.claim(c); got != t2 {
		t.Fatalf("claimed %s", got)
	}
	q := e.op(c, funnel.OpAsk, map[string]any{"item": t2, "question": "which way?", "options": []string{"a", "b"},
		"guess": "a", "blocking": true}).(funnel.Asked).Question.ID
	want(t, e.tick(), "notify happiest: question "+q)
	e.clk.advance(PushSettle)
	got = e.tick()
	want(t, got, "send IN [happiest] The work funnel has 1 new question")
	// The message names the question to show and asks for buttons.
	for _, word := range []string{"show the blocking question " + q, "inbox with ids", "<options>"} {
		if !strings.Contains(got[0], word) {
			t.Errorf("the push of a question has no %q: %s", word, got[0])
		}
	}
	e.clk.advance(IdleSettle)
	got = e.tick()
	if !strings.Contains(got[1], "show the blocking question "+q) || !strings.Contains(got[1], "<options>") {
		t.Errorf("the idle message does not ask for the blocking question: %s", got[1])
	}
	want(t, got, "notify happiest: no work runs (p)", "send IN [happiest] No work runs")
	for _, word := range []string{"2 tasks are not done", "1 blocking question (" + q + ")", "1 task of the user (T-0003)"} {
		if !strings.Contains(got[1], word) {
			t.Errorf("the message has no %q: %s", word, got[1])
		}
	}
}

// The message to the session waits for an idle session of the user; new work cancels it. The modes of the event.
func TestNoWorkRunsModes(t *testing.T) {
	e := setup(t)
	c := e.session("S", funnel.RoleImplementer)
	round := func(verifier string) {
		t.Helper()
		id := e.ready("a task", funnel.RoleImplementer)
		e.tick()
		e.claim(c)
		e.done(c, id, verifier)
		e.tick()
		e.h.take()
		e.clk.advance(IdleSettle)
	}
	// No idle session of the user: the notification comes, the message waits.
	round("V1")
	want(t, e.tick(), "notify happiest: no work runs (p)")
	e.clk.advance(time.Minute)
	want(t, e.tick())
	in := e.inboxIdle("IN")
	e.clk.advance(PushSettle)
	want(t, e.tick(), "send IN [happiest] No work runs")
	// New work before a session is idle: the message is cancelled.
	e.svc.HookPrompt(in)
	round("V2")
	want(t, e.tick(), "notify happiest: no work runs (p)")
	id := e.ready("more", funnel.RoleImplementer)
	want(t, e.tick(), "send S A task of the work funnel is ready")
	e.claim(c)
	e.inboxIdle("IN")
	e.clk.advance(10 * time.Minute)
	want(t, e.tick())
	e.op(c, funnel.OpHeartbeat, map[string]any{"task": id})
	e.done(c, id, "V3")
	e.tick()
	e.h.take()
	e.clk.advance(IdleSettle)
	want(t, e.tick(), "notify happiest: no work runs (p)", "send IN [happiest] No work runs")

	// The modes.
	for mode, calls := range map[string][]string{
		funnel.PushOff:     {},
		funnel.PushNotify:  {"notify happiest: no work runs (p)"},
		funnel.PushSession: {"send IN [happiest] No work runs"},
	} {
		e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushIdle, "mode": mode})
		round("V-" + mode)
		want(t, e.tick(), calls...)
	}
	// A dispatcher that starts while no work runs says nothing.
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushIdle, "mode": "default"})
	e.newDispatcher()
	e.clk.advance(10 * time.Minute)
	for _, call := range e.tick() {
		if !strings.HasPrefix(call, "stop ") { // the stop of each session whose backend ended
			t.Errorf("a new dispatcher without work: %s", call)
		}
	}
	e.clk.advance(10 * time.Minute)
	want(t, e.tick())
}

// The event task_done (off by default), and the events of the questions with the mode off.
func TestTaskDoneAndQuestionModes(t *testing.T) {
	e := setup(t)
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushIdle, "mode": funnel.PushOff})
	c := e.session("S", funnel.RoleImplementer)
	e.inboxIdle("IN")
	e.updatesIdle("UP")
	t1 := e.ready("first", funnel.RoleImplementer)
	e.tick()
	e.claim(c)
	e.done(c, t1, "V1")
	want(t, e.tick(), "stop V1") // task_done is off
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushTaskDone, "mode": funnel.PushBoth})
	e.clk.advance(time.Minute)
	want(t, e.tick()) // the old done task is not told
	t2 := e.ready("second", funnel.RoleImplementer)
	e.tick()
	e.claim(c)
	e.done(c, t2, "V2")
	want(t, e.tick(), "notify happiest: "+t2+" is done (p)", "send UP [happiest] Done in the work funnel: "+t2+" \"second\".",
		"stop V2")
	// A new dispatcher knows the done tasks of its first view.
	e.newDispatcher()
	want(t, e.tick(), "stop V1", "stop V2") // only the stop of each session whose backend ended

	// questions and blocking with the mode off: nothing is sent, also not later.
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushQuestions, "mode": funnel.PushOff})
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushBlocking, "mode": funnel.PushOff})
	t3 := e.ready("third", funnel.RoleImplementer)
	e.tick()
	e.h.take()
	e.claim(c)
	e.op(c, funnel.OpAsk, map[string]any{"item": t3, "question": "which way?", "options": []string{"a", "b"},
		"guess": "a", "blocking": true})
	want(t, e.tick())
	e.clk.advance(time.Minute)
	want(t, e.tick())
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushQuestions, "mode": "default"})
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushBlocking, "mode": "default"})
	e.clk.advance(time.Minute)
	want(t, e.tick())
}

// The usage limit of the provider (the subscription): the sessions keep their tasks, the dispatcher starts nothing,
// and at the reset time it tells each session that was refused to continue.
func TestProviderLimitResumesTheSessions(t *testing.T) {
	e := setup(t)
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushIdle, "mode": funnel.PushOff})
	e.ok(e.svc.ConfigSet(e.human, "roles.implementer.max_sessions", "2"))
	a := e.session("A", funnel.RoleImplementer)
	b := e.session("B", funnel.RoleImplementer)
	t1 := e.ready("one", funnel.RoleImplementer)
	t2 := e.ready("two", funnel.RoleImplementer)
	e.tick()
	e.h.take()
	if got := e.claim(a); got != t1 {
		t.Fatalf("A claimed %s", got)
	}
	if got := e.claim(b); got != t2 {
		t.Fatalf("B claimed %s", got)
	}
	e.ready("three", funnel.RoleImplementer)
	want(t, e.tick())
	// The provider refuses a request of A; the reset is in 3 hours (more than the idle time of a lease, 2 hours).
	reset := e.clk.Now().Add(3 * time.Hour)
	e.svc.SetModelLimit(funnel.LimitUpstream, "A", reset)
	want(t, e.tick(), "notify happiest: the usage limit of the model provider is reached")
	e.svc.SetModelLimit(funnel.LimitUpstream, "B", reset)
	want(t, e.tick())
	// B works again before the reset (a call of a tool).
	e.clk.advance(time.Hour)
	e.op(b, funnel.OpHeartbeat, map[string]any{"task": t2})
	e.clk.advance(90 * time.Minute)
	e.op(b, funnel.OpHeartbeat, map[string]any{"task": t2})
	e.clk.advance(30*time.Minute - time.Second)
	want(t, e.tick())
	// The reset: A holds its task and gets the message. B gets none.
	e.clk.advance(time.Second)
	want(t, e.tick(), "send A The usage limit of the model provider is over. Continue with your task "+t1)
	want(t, e.tick())
	v, err := e.svc.DispatchView(e.human)
	e.ok(err)
	for _, sv := range v.Sessions {
		if sv.ID == "A" && (len(sv.Holds) != 1 || !sv.LimitWait) {
			t.Fatalf("A after the reset: %+v", sv)
		}
	}
	// A continues: no more message.
	e.op(a, funnel.OpHeartbeat, map[string]any{"task": t1})
	e.clk.advance(10 * time.Minute)
	want(t, e.tick())

	// A request that passes ends the limit before its reset time.
	e.svc.SetModelLimit(funnel.LimitUpstream, "A", e.clk.Now().Add(4*time.Hour))
	want(t, e.tick(), "notify happiest: the usage limit of the model provider is reached")
	e.svc.SetModelLimit(funnel.LimitCleared, "A", time.Time{})
	if v, _ := e.svc.DispatchView(e.human); !v.ModelLimitUntil.IsZero() {
		t.Fatalf("the limit after a request that passed: %v", v.ModelLimitUntil)
	}
	want(t, e.tick())
}

// One task for each session: the dispatcher stops the session of an implementer after its task, starts a new session
// for the next task, and wakes the stopped session when its own task comes back.
func TestOneTaskForEachSessionOfAnImplementer(t *testing.T) {
	e := setup(t)
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushIdle, "mode": funnel.PushOff})
	e.ok(e.svc.ConfigSet(e.human, "roles.implementer.tasks_per_session", "1"))
	t1 := e.ready("one", funnel.RoleImplementer)
	want(t, e.tick(), "create happiest/implementer new1")
	a := e.session("new1", funnel.RoleImplementer)
	if got := e.claim(a); got != t1 {
		t.Fatalf("claimed %s", got)
	}
	t2 := e.ready("two", funnel.RoleImplementer)
	want(t, e.tick()) // max_sessions 1: the second task waits
	e.op(a, funnel.OpSubmit, map[string]any{"task": t1, "branch": "happiest/" + t1, "commit": "abc1234", "tests": "ok"})
	// The session did its task: stop. A new session for the second task, and a verifier for the first.
	want(t, e.tick(), "stop new1", "create happiest/implementer new2", "create happiest/verifier new3")
	e.svc.SessionGone("new1")
	b := e.session("new2", funnel.RoleImplementer)
	if got := e.claim(b); got != t2 {
		t.Fatalf("the second session claimed %s", got)
	}
	v := e.session("new3", funnel.RoleVerifier)
	if n := e.op(v, funnel.OpNextItem, nil).(funnel.Next); n.Next == nil || n.Next.Task.ID != t1 {
		t.Fatalf("the verifier got %+v", n.Next)
	}
	e.op(v, funnel.OpReject, map[string]any{"task": t1, "findings": []string{"no test"}})
	// The reject: the task goes back to the session that did it. The dispatcher wakes that stopped session; it
	// starts no new one.
	got := e.tick()
	want(t, got, "stop new3", "send new1 Your task "+t1+" of the work funnel is ready again")
	e.svc.SessionGone("new3")
	e.svc.SessionRegistered("new1")
	if n := e.op(a, funnel.OpNextItem, nil).(funnel.Next); n.Next == nil || n.Next.Task.ID != t1 {
		t.Fatalf("the woken session got %+v", n.Next)
	}
	e.op(a, funnel.OpHeartbeat, map[string]any{"task": t1})
	// While it works on its task again, the dispatcher does not stop it.
	want(t, e.tick())
	e.op(a, funnel.OpSubmit, map[string]any{"task": t1, "branch": "happiest/" + t1, "commit": "abc1235", "tests": "ok"})
	want(t, e.tick(), "stop new1", "create happiest/verifier new4")
}

// pause with the mode now: the dispatcher stops the running sessions of the roles and starts none. After pause
// with the mode off it wakes the stopped session, which holds its task.
func TestPauseNowStopsAndResumesTheSessions(t *testing.T) {
	e := setup(t)
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushIdle, "mode": funnel.PushOff})
	a := e.session("A", funnel.RoleImplementer)
	t1 := e.ready("one", funnel.RoleImplementer)
	e.tick()
	e.h.take()
	if got := e.claim(a); got != t1 {
		t.Fatalf("A claimed %s", got)
	}
	e.ready("two", funnel.RoleImplementer)
	want(t, e.tick())
	e.op(e.human, funnel.OpPause, map[string]any{"mode": funnel.PauseNow})
	want(t, e.tick(), "stop A")
	// The session still runs in the next run: no second stop within HaltRepeat.
	want(t, e.tick())
	// The backend ended: the stop that each ended session gets, and no wake while the role is stopped.
	e.svc.SessionGone("A")
	e.clk.advance(3 * time.Hour)
	want(t, e.tick(), "stop A")
	want(t, e.tick())
	e.op(e.human, funnel.OpPause, map[string]any{"mode": funnel.PauseOff})
	want(t, e.tick(), "send A")
	v, err := e.svc.DispatchView(e.human)
	e.ok(err)
	for _, sv := range v.Sessions {
		if sv.ID == "A" && (len(sv.Holds) != 1 || sv.Holds[0] != t1) {
			t.Fatalf("A after the pause: %+v", sv)
		}
	}
}

// The budget: at the percent of a usage window the user gets one notification, the dispatcher stops the sessions
// of the agents, and it wakes them when the window starts again.
func TestBudgetStopsAndResumesTheSessions(t *testing.T) {
	e := setup(t)
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushIdle, "mode": funnel.PushOff})
	e.op(e.human, funnel.OpSetBudget, map[string]any{"window": "5h", "percent": 80})
	a := e.session("A", funnel.RoleImplementer)
	in := e.session("U", funnel.RoleInbox)
	_ = in
	t1 := e.ready("one", funnel.RoleImplementer)
	e.tick()
	e.h.take()
	if got := e.claim(a); got != t1 {
		t.Fatalf("A claimed %s", got)
	}
	now := e.clk.Now()
	reset := now.Add(2 * time.Hour)
	e.svc.SetUsage(map[string]funnel.UsageWindow{"5h": {Percent: 79, Reset: reset, At: now}})
	want(t, e.tick())
	e.svc.SetUsage(map[string]funnel.UsageWindow{"5h": {Percent: 81, Reset: reset, At: now}})
	want(t, e.tick(), "stop A", "notify happiest: the budget is reached (p)")
	e.svc.SessionGone("A")
	e.clk.advance(time.Hour)
	e.svc.SetUsage(map[string]funnel.UsageWindow{"5h": {Percent: 84, Reset: reset, At: e.clk.Now()}})
	want(t, e.tick())
	e.clk.advance(time.Hour + time.Second)
	want(t, e.tick(), "send A")
}

// The budget of the cost: the dispatcher stops the sessions and tells the user one time; the next amount of the
// user wakes the sessions.
func TestCostBudgetStopsAndResumesTheSessions(t *testing.T) {
	e := setup(t)
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushIdle, "mode": funnel.PushOff})
	e.op(e.human, funnel.OpSetBudget, map[string]any{"window": funnel.BudgetCost, "amount": 1})
	a := e.session("A", funnel.RoleImplementer)
	t1 := e.ready("one", funnel.RoleImplementer)
	e.tick()
	e.h.take()
	if got := e.claim(a); got != t1 {
		t.Fatalf("A claimed %s", got)
	}
	e.ok(e.svc.RecordTokens("A", "claude-opus-5-5", funnel.TokenUse{Output: 40_000}))
	want(t, e.tick())
	e.ok(e.svc.RecordTokens("A", "claude-opus-5-5", funnel.TokenUse{Output: 20_000}))
	want(t, e.tick(), "stop A", "notify happiest: the budget is reached (p)")
	e.svc.SessionGone("A")
	e.clk.advance(24 * time.Hour)
	want(t, e.tick())
	e.op(e.human, funnel.OpSetBudget, map[string]any{"window": funnel.BudgetCost, "amount": 5, "add": true})
	want(t, e.tick(), "send A")
}

// bound registers a session with a bound role, as a session of the dispatcher has it (a ticket).
func (e *env) bound(id, role string) funnel.Caller {
	e.t.Helper()
	tk := "" // a session of the user in a project has the role inbox
	if role != funnel.RoleInbox {
		var err error
		tk, err = e.svc.MakeTicket(e.human, role)
		e.ok(err)
	}
	if _, _, err := e.svc.BindSession("scm", id, "p", tk); err != nil {
		e.t.Fatal(err)
	}
	return e.session(id, role)
}

// The third run left about 100 sessions in the list of the app, with titles that did not name the task. The
// dispatcher gives a session the title of its task, and it archives a session that ended when no task can come
// back to it.
func TestSessionsGetATitleAndAreArchived(t *testing.T) {
	e := setup(t)
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushIdle, "mode": funnel.PushOff})
	a := e.bound("A", funnel.RoleImplementer)
	e.bound("W", funnel.RoleVerifier) // a verifier that found no task
	e.bound("IN", funnel.RoleInbox)
	t1 := e.ready("add the loader", funnel.RoleImplementer)
	e.tick()
	e.claim(a)
	e.tick()
	if got := e.h.titles["A"]; got != "implementer "+t1+": add the loader" {
		t.Fatalf("the title of A: %q", got)
	}
	// The task is in review, and the sessions ended: the implementer stays (a reject comes back to it), the
	// verifier without a task goes after the time of archive_sessions.
	e.op(a, funnel.OpSubmit, map[string]any{"task": t1, "branch": "happiest/" + t1, "commit": "abc1234", "tests": "ok"})
	for _, id := range []string{"A", "W", "IN"} {
		e.svc.SessionGone(id)
	}
	e.clk.advance(9 * time.Minute)
	e.tick()
	if len(e.h.archived) != 0 {
		t.Fatalf("archived before the time: %v", e.h.archived)
	}
	e.clk.advance(2 * time.Minute)
	e.tick()
	if got := strings.Join(e.h.archived, " "); got != "W" || e.h.titles["W"] != "verifier: no task" {
		t.Fatalf("archived %q, title %q", got, e.h.titles["W"])
	}
	// The task is done: the implementer and the verifier of the task go; the session of the user stays.
	v := e.bound("V", funnel.RoleVerifier)
	if n := e.op(v, funnel.OpNextItem, nil).(funnel.Next); n.Next == nil {
		t.Fatal("the verifier got no task")
	}
	e.op(v, funnel.OpApprove, map[string]any{"task": t1, "commit": "abc1234"})
	e.op(v, funnel.OpIntegrated, map[string]any{"task": t1, "commit": "def5678"})
	e.svc.SessionGone("V")
	e.clk.advance(11 * time.Minute)
	e.tick()
	e.tick() // each session is archived once
	if got := strings.Join(e.h.archived, " "); got != "W A V" {
		t.Fatalf("archived %q", got)
	}
	if got := e.h.titles["V"]; got != "verifier "+t1+": add the loader" {
		t.Fatalf("the title of V: %q", got)
	}
	// off: nothing is archived. A failure is tried ArchiveFails times.
	b := e.bound("B", funnel.RoleVerifier)
	_ = b
	e.svc.SessionGone("B")
	e.ok(e.svc.ConfigSet(e.human, "archive_sessions", "off"))
	e.clk.advance(time.Hour)
	e.tick()
	e.ok(e.svc.ConfigSet(e.human, "archive_sessions", "1m"))
	e.h.archiveErr = errors.New("no such session")
	for i := 0; i < ArchiveFails+2; i++ {
		e.tick()
	}
	e.h.archiveErr = nil
	e.tick()
	if got := strings.Join(e.h.archived, " "); got != "W A V" {
		t.Fatalf("archived after off and the failures: %q", got)
	}
}

// The third run: the dispatcher stopped a finished session in the middle of its last turn, and the app showed
// "Provider reported an error" in 90 sessions. The stop waits for the end of the turn (the hook Stop).
func TestAFinishedSessionStopsAfterItsTurn(t *testing.T) {
	e := setup(t)
	e.d.FinishGraceTime = nil
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushIdle, "mode": funnel.PushOff})
	e.ok(e.svc.ConfigSet(e.human, "roles.implementer.tasks_per_session", "1"))
	t1 := e.ready("one", funnel.RoleImplementer)
	want(t, e.tick(), "create happiest/implementer new1")
	a := e.session("new1", funnel.RoleImplementer)
	e.claim(a)
	e.op(a, funnel.OpSubmit, map[string]any{"task": t1, "branch": "happiest/" + t1, "commit": "abc1234", "tests": "ok"})
	// The turn of the session still runs: no stop (the verifier starts).
	want(t, e.tick(), "create happiest/verifier new2")
	e.clk.advance(30 * time.Second)
	want(t, e.tick())
	// The turn ends.
	if block, _, err := e.svc.HookStop(a, funnel.StopInput{}); err != nil || block {
		t.Fatalf("the Stop hook: %v %v", block, err)
	}
	want(t, e.tick(), "stop new1")

	// Without a Stop hook the session stops after FinishGrace.
	e.newDispatcher()
	e.d.FinishGraceTime = nil
	t2 := e.ready("two", funnel.RoleImplementer)
	got := e.tick()
	var id string
	for _, c := range got {
		if strings.HasPrefix(c, "create happiest/implementer ") {
			id = strings.TrimPrefix(c, "create happiest/implementer ")
		}
	}
	if id == "" {
		t.Fatalf("no new implementer: %v", got)
	}
	b := e.session(id, funnel.RoleImplementer)
	e.claim(b)
	e.op(b, funnel.OpSubmit, map[string]any{"task": t2, "branch": "happiest/" + t2, "commit": "abc1235", "tests": "ok"})
	e.h.take()
	e.tick()
	e.clk.advance(FinishGrace - time.Second)
	for _, c := range e.tick() {
		if c == "stop "+id {
			t.Fatal("stopped before the grace time")
		}
	}
	e.clk.advance(2 * time.Second)
	found := false
	for _, c := range e.tick() {
		found = found || c == "stop "+id
	}
	if !found {
		t.Fatal("not stopped after the grace time")
	}
}

// Question 111: the message "no work runs" offers the next release.
func TestIdleTextNamesTheNextRelease(t *testing.T) {
	got := idleText(funnel.Activity{Open: 1, NextRelease: &funnel.NextRelease{ID: "R-0002", Name: "two"}})
	if !strings.Contains(got, "No release is active: the next one is R-0002 (two).") {
		t.Fatal(got)
	}
}
