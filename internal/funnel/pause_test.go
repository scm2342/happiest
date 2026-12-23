package funnel

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pause with the mode now: the dispatcher gets the stop of the sessions of the role, and the lease of a stopped
// session does not end. After pause with the mode off the times of the lease start again.
func TestPauseNowKeepsTheTaskOfTheSession(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "one"})
	c := e.caller(RoleImplementer, "i1")
	e.s.SessionRegistered("i1")
	_, err := e.s.NextItem(c)
	e.ok(err)
	holds := func() bool {
		t.Helper()
		e.ok(e.s.Sweep(e.human))
		v, err := e.s.GetItem(e.human, id)
		e.ok(err)
		return v.(Task).Lease != nil
	}
	in := e.caller(RoleInbox, "in1")
	p, err := e.s.SetPause(in, PauseNow, "")
	e.ok(err)
	for _, r := range WorkerRoles {
		if p.Roles[r] != "stopped" {
			t.Errorf("role %s after pause now: %q", r, p.Roles[r])
		}
	}
	v, err := e.s.DispatchView(e.human)
	e.ok(err)
	if v.Halt[RoleImplementer] != HaltPause || v.Halt[RoleVerifier] != HaltPause || v.Work[RoleImplementer] != 0 {
		t.Fatalf("the view after pause now: halt %v, work %v", v.Halt, v.Work)
	}
	// The dispatcher stops the session; the stop lasts longer than the grace time and the idle time.
	e.s.SessionGone("i1")
	e.clk.advance(5 * time.Hour)
	if !holds() {
		t.Fatal("the lease ended while the role was stopped")
	}
	p, err = e.s.SetPause(in, PauseOff, "all")
	e.ok(err)
	if p.Roles[RoleImplementer] != "runs" {
		t.Fatalf("after pause off: %v", p.Roles)
	}
	e.clk.advance(10 * time.Minute)
	if !holds() {
		t.Fatal("the lease ended at once after the stop (the grace time did not start again)")
	}
	v, err = e.s.DispatchView(e.human)
	e.ok(err)
	if len(v.Halt) != 0 {
		t.Fatalf("halt after pause off: %v", v.Halt)
	}
	// The session does not come back: the grace time ends the lease.
	e.clk.advance(10 * time.Minute)
	if holds() {
		t.Fatal("the lease did not end after the grace time of a session that did not come back")
	}

	// pause with the mode on: no stop of the sessions; one role; a worker role may not call pause.
	p, err = e.s.SetPause(e.human, PauseOn, RoleVerifier)
	e.ok(err)
	if p.Roles[RoleVerifier] != "paused" || p.Roles[RoleImplementer] != "runs" {
		t.Errorf("pause on for the verifier: %v", p.Roles)
	}
	v, err = e.s.DispatchView(e.human)
	e.ok(err)
	if len(v.Halt) != 0 {
		t.Errorf("pause on stops the sessions: %v", v.Halt)
	}
	if _, err := e.s.SetPause(e.human, "later", ""); err == nil {
		t.Error("an unknown mode is accepted")
	}
	if _, err := e.s.SetPause(e.human, PauseOn, RoleInbox); err == nil {
		t.Error("the role inbox can be paused")
	}
	if _, err := e.s.Dispatch(c, OpPause, json.RawMessage(`{"mode":"off"}`)); err == nil {
		t.Error("an implementer calls pause")
	}
}

// The budget: at the percent of a usage window the agents of the project stop until the window starts again.
func TestBudgetStopsTheAgents(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "one"})
	e.ready(TaskSpec{Title: "two"})
	c := e.caller(RoleImplementer, "i1")
	e.s.SessionRegistered("i1")
	_, err := e.s.NextItem(c)
	e.ok(err)
	in := e.caller(RoleInbox, "in1")
	now := e.clk.Now()
	reset := now.Add(3 * time.Hour)
	e.s.SetUsage(map[string]UsageWindow{"5h": {Percent: 85, Reset: reset, At: now}, "7d": {Percent: 20, At: now}})
	view := func() DispatchView {
		t.Helper()
		v, err := e.s.DispatchView(e.human)
		e.ok(err)
		return v
	}
	if v := view(); v.Budget != nil || len(v.Halt) != 0 {
		t.Fatalf("a stop without a budget: %+v %v", v.Budget, v.Halt)
	}
	v, err := e.s.Dispatch(in, OpSetBudget, json.RawMessage(`{"window":"5h","percent":80}`))
	e.ok(err)
	b := v.(Budgets)
	if b.Budget["5h"] != 80 || b.Usage["5h"].Percent != 85 || b.Stopped == nil || !b.Stopped.Until.Equal(reset) {
		t.Fatalf("budget: %+v", b)
	}
	dv := view()
	if dv.Budget == nil || dv.Budget.Window != "5h" || dv.Budget.Percent != 85 || dv.Budget.Limit != 80 ||
		dv.Halt[RoleImplementer] != HaltBudget || dv.Work[RoleImplementer] != 0 {
		t.Fatalf("the view at the budget: %+v halt %v work %v", dv.Budget, dv.Halt, dv.Work)
	}
	// No session gets a task, and the lease of the stopped session stays.
	n, err := e.s.NextItem(e.caller(RoleImplementer, "i2"))
	e.ok(err)
	if n != nil {
		t.Fatalf("next_item gives a task at the budget: %v", n)
	}
	e.s.SessionGone("i1")
	e.clk.advance(2*time.Hour + 59*time.Minute)
	e.ok(e.s.Sweep(e.human))
	got, err := e.s.GetItem(e.human, id)
	e.ok(err)
	if got.(Task).Lease == nil {
		t.Fatal("the lease ended while the budget stopped the agents")
	}
	// The window starts again: the stop is over, and the lease has its grace time again.
	e.clk.advance(2 * time.Minute)
	dv = view()
	if dv.Budget != nil || len(dv.Halt) != 0 || dv.Work[RoleImplementer] != 1 {
		t.Fatalf("after the reset: %+v halt %v work %v", dv.Budget, dv.Halt, dv.Work)
	}
	got, err = e.s.GetItem(e.human, id)
	e.ok(err)
	if got.(Task).Lease == nil {
		t.Fatal("the lease ended at the reset")
	}
	// Under the budget: no stop. percent 0 removes the budget. A bad window or percent is refused.
	now = e.clk.Now()
	e.s.SetUsage(map[string]UsageWindow{"5h": {Percent: 79.9, Reset: now.Add(5 * time.Hour), At: now}})
	if dv := view(); dv.Budget != nil {
		t.Fatalf("a stop under the budget: %+v", dv.Budget)
	}
	e.s.SetUsage(map[string]UsageWindow{"5h": {Percent: 80, At: now}})
	if dv := view(); dv.Budget == nil || !dv.Budget.Until.Equal(now.Add(usageAge)) {
		t.Fatalf("a usage without a reset time: %+v", dv.Budget)
	}
	bs, err := e.s.SetBudget(e.human, BudgetChange{Window: "5h"})
	e.ok(err)
	if len(bs.Budget) != 0 || bs.Stopped != nil {
		t.Fatalf("after percent 0: %+v", bs)
	}
	if _, err := e.s.SetBudget(e.human, BudgetChange{Window: "1h", Percent: 50}); err == nil {
		t.Error("an unknown window is accepted")
	}
	if _, err := e.s.SetBudget(e.human, BudgetChange{Window: "7d", Percent: 101}); err == nil {
		t.Error("101 percent is accepted")
	}
	if _, err := e.s.Dispatch(c, OpSetBudget, json.RawMessage(`{}`)); err == nil {
		t.Error("an implementer calls budget")
	}
}

// sessions lists the sessions of the project with their roles and tasks.
func TestSessions(t *testing.T) {
	e := setup(t)
	t1 := e.ready(TaskSpec{Title: "one", Priority: 2})
	t2 := e.ready(TaskSpec{Title: "two", Priority: 1})
	a, b := e.caller(RoleImplementer, "a"), e.caller(RoleImplementer, "b")
	e.s.SessionRegistered("a")
	_, err := e.s.NextItem(a)
	e.ok(err)
	_, err = e.s.NextItem(b)
	e.ok(err)
	in := e.caller(RoleInbox, "in1")
	v, err := e.s.Dispatch(in, OpSessions, json.RawMessage(`{}`))
	e.ok(err)
	rows := map[string]SessionRow{}
	for _, r := range v.(SessionList).Sessions {
		rows[r.ID] = r
	}
	if r := rows["a"]; r.Role != RoleImplementer || len(r.Tasks) != 1 || r.Tasks[0] != t1 || !r.Running ||
		len(r.Holds) != 1 {
		t.Errorf("session a: %+v", r)
	}
	if r := rows["b"]; r.Role != RoleImplementer || len(r.Tasks) != 1 || r.Tasks[0] != t2 || r.Running {
		t.Errorf("session b: %+v", r)
	}
	one, err := e.s.Sessions(e.human, t2)
	e.ok(err)
	if len(one.Sessions) != 1 || one.Sessions[0].ID != "b" {
		t.Errorf("the sessions of %s: %+v", t2, one.Sessions)
	}
	if _, err := e.s.Sessions(e.human, "T-9999"); err == nil {
		t.Error("an unknown task is accepted")
	}
	if _, err := e.s.Dispatch(a, OpSessions, json.RawMessage(`{}`)); err == nil {
		t.Error("an implementer calls sessions")
	}
}

// The tokens of the model answers count for the project, the role, the model and the task of the session. At the
// budget of the cost the agents stop until the user gives the next amount.
func TestCostBudget(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "one"})
	c := e.caller(RoleImplementer, "i1")
	in := e.caller(RoleInbox, "in1")
	e.s.NoteSession(SessionInfo{ID: "i1", Role: RoleImplementer, Project: c.Project})
	e.s.NoteSession(SessionInfo{ID: "in1", Role: RoleInbox, Project: c.Project})
	e.s.SessionRegistered("i1")
	// A session without a project is not counted.
	e.ok(e.s.RecordTokens("other", "claude-opus-5-5", TokenUse{Input: 1_000_000}))
	// Before the session has a task: the project and the role, no task. Opus 5.5: 4 dollars for a million input
	// tokens.
	e.ok(e.s.RecordTokens("i1", "claude-opus-5-5", TokenUse{Input: 250_000}))
	_, err := e.s.NextItem(c)
	e.ok(err)
	// 0.1 M input (0.40), 0.05 M output (1.00), 1 M from the cache (0.20), 0.2 M to the cache for 5 minutes (1.00)
	// and 0.1 M for 1 hour (0.80).
	e.ok(e.s.RecordTokens("i1", "claude-opus-5-5-20261001", TokenUse{Input: 100_000, Output: 50_000,
		CacheRead: 1_000_000, CacheWrite: 200_000, CacheWrite1h: 100_000}))
	e.ok(e.s.RecordTokens("in1", "claude-new-9", TokenUse{Output: 10_000}))
	show := func(args string) Budgets {
		t.Helper()
		v, err := e.s.Dispatch(in, OpSetBudget, json.RawMessage(args))
		e.ok(err)
		return v.(Budgets)
	}
	b := show(`{"tasks":true}`)
	sp := b.Spend
	if sp.Total.Requests != 3 || sp.Total.Cost != 4.90 || sp.Roles[RoleImplementer].Cost != 4.40 ||
		sp.Roles[RoleInbox].Cost != 0.50 || sp.Tasks[id].Cost != 3.40 || sp.Tasks[id].CacheRead != 1_000_000 ||
		sp.Models["claude-opus-5-5"].Cost != 1 || len(sp.Unpriced) != 1 || sp.Unpriced[0] != "claude-new-9" {
		t.Fatalf("the count: %+v", sp)
	}
	if b.Cost != (CostBudget{Spent: 4.90}) || b.Stopped != nil {
		t.Fatalf("no budget: %+v %+v", b.Cost, b.Stopped)
	}
	if b := show(`{}`); b.Spend.Tasks != nil {
		t.Fatalf("the tasks without the argument: %+v", b.Spend.Tasks)
	}
	// The limit is reached: the agents stop, and no session gets a task.
	b = show(`{"window":"cost","amount":4.5}`)
	if b.Cost.Limit != 4.5 || b.Cost.Left != -0.4 || b.Stopped == nil || b.Stopped.Window != BudgetCost ||
		b.Stopped.Cost != 4.9 || !b.Stopped.Until.IsZero() {
		t.Fatalf("at the limit: %+v %+v", b.Cost, b.Stopped)
	}
	dv, err := e.s.DispatchView(e.human)
	e.ok(err)
	if dv.Budget == nil || dv.Halt[RoleImplementer] != HaltBudget || dv.Halt[RoleVerifier] != HaltBudget {
		t.Fatalf("the view at the limit: %+v %v", dv.Budget, dv.Halt)
	}
	e.s.SessionGone("i1")
	e.clk.advance(48 * time.Hour)
	e.ok(e.s.Sweep(e.human))
	if e.task(id).Lease == nil {
		t.Fatal("the lease ended while the budget of the cost stopped the agents")
	}
	// The next amount counts from the cost now, not from the old limit.
	b = show(`{"window":"cost","amount":2,"add":true}`)
	if b.Cost.Limit != 6.9 || b.Cost.Left != 2 || b.Stopped != nil {
		t.Fatalf("after the next amount: %+v %+v", b.Cost, b.Stopped)
	}
	dv, err = e.s.DispatchView(e.human)
	e.ok(err)
	if dv.Budget != nil || len(dv.Halt) != 0 {
		t.Fatalf("the view after the next amount: %+v %v", dv.Budget, dv.Halt)
	}
	// Under the limit the next amount adds to the limit.
	if b = show(`{"window":"cost","amount":1,"add":true}`); b.Cost.Limit != 7.9 {
		t.Fatalf("a second amount: %+v", b.Cost)
	}
	// An answer that reaches the limit tells the dispatcher.
	gen := e.s.Generation()
	e.ok(e.s.RecordTokens("i1", "claude-opus-5-5", TokenUse{Input: 1_000_000}))
	if e.s.Generation() == gen {
		t.Error("the stop did not change the generation")
	}
	// The count is a file: a new service has it.
	s2 := New(filepath.Dir(e.dir), e.clk)
	v, err := s2.SetBudget(e.human, BudgetChange{})
	e.ok(err)
	if v.Spend.Total.Cost != 8.9 || v.Stopped == nil {
		t.Fatalf("after a restart: %+v %+v", v.Spend.Total, v.Stopped)
	}
	// amount 0 removes the budget. A bad amount is refused.
	if b = show(`{"window":"cost"}`); b.Cost.Limit != 0 || b.Stopped != nil {
		t.Fatalf("after amount 0: %+v", b)
	}
	for _, bad := range []BudgetChange{{Window: BudgetCost, Amount: -1}, {Window: BudgetCost, Add: true}} {
		if _, err := e.s.SetBudget(e.human, bad); err == nil {
			t.Errorf("accepted: %+v", bad)
		}
	}
}

func TestPrices(t *testing.T) {
	for _, tc := range []struct {
		model string
		use   TokenUse
		micro int64
		known bool
	}{
		{"claude-fable-5-2", TokenUse{Input: 1_000_000, Output: 1_000_000, CacheRead: 1_000_000}, 48_200_000, true},
		{"claude-fable-5", TokenUse{CacheRead: 1_000_000}, 1_000_000, true},
		{"claude-sonnet-5-5", TokenUse{CacheRead: 1_000_000, CacheWrite: 1_000_000}, 2_600_000, true},
		{"claude-haiku-5-5", TokenUse{Input: 100_000, Output: 1_000_000}, 510_000, true},
		{"claude-haiku-5-5", TokenUse{Input: 1, CacheRead: 100_000, Output: 1_000_000}, 2_505_001, true},
		{"mine", TokenUse{Input: 1_000_000}, 500_000, true},
		{"gpt-9", TokenUse{Input: 1_000_000}, 10_000_000, false},
	} {
		p, known := priceOf(tc.model, map[string]Price{"mine": {Input: 0.5, Output: 1}})
		if got := p.micro(tc.use); got != tc.micro || known != tc.known {
			t.Errorf("%s %+v: %d (known %v), want %d", tc.model, tc.use, got, known, tc.micro)
		}
	}
}

// The third run: the session of the user said "the agents are working" while they waited for the limit of the
// provider. The tools sessions and pause show the wait.
func TestSessionsShowTheWaitForTheLimit(t *testing.T) {
	e := setup(t)
	e.ready(TaskSpec{Title: "one"})
	e.claim("i1")
	e.s.SessionRegistered("i1")
	until := e.clk.Now().Add(2 * time.Hour)
	e.s.SetModelLimit(LimitUpstream, "i1", until)
	in := e.caller(RoleInbox, "in1")
	l, err := e.s.Sessions(in, "")
	e.ok(err)
	if l.ModelLimit == nil || !l.ModelLimit.Until.Equal(until) || len(l.Sessions) == 0 {
		t.Fatalf("sessions: %+v", l)
	}
	for _, r := range l.Sessions {
		if r.ID == "i1" && (!r.Running || !r.WaitsForLimit || r.LastCall == nil) {
			t.Fatalf("the row of i1: %+v", r)
		}
	}
	p, err := e.s.SetPause(in, "", "")
	e.ok(err)
	if p.ModelLimit == nil || p.ModelLimit.Reason != LimitUpstream {
		t.Fatalf("pause: %+v", p)
	}
}

// list_items gives a session short rows: the full records of the third run were too large for a tool result.
func TestListItemsShortRows(t *testing.T) {
	e := setup(t)
	long := strings.Repeat("a long acceptance criterion ", 20)
	for i := 0; i < 40; i++ {
		e.ready(TaskSpec{Title: fmt.Sprintf("task %d", i), Acceptance: []string{long, long, long}})
	}
	c, id := e.claim("i1")
	_, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "which?", Options: []string{"a", "b"}, Guess: "a"})
	e.ok(err)
	in := e.caller(RoleInbox, "in1")
	v, err := e.s.Dispatch(in, OpListItems, json.RawMessage(`{"type":"task"}`))
	e.ok(err)
	rows := v.(ItemRows)
	b, _ := json.Marshal(rows)
	if len(rows.Tasks) != 40 || len(b) > 10_000 {
		t.Fatalf("%d rows, %d characters", len(rows.Tasks), len(b))
	}
	for _, r := range rows.Tasks {
		if r.ID == id && (r.Session != "i1" || r.OpenQuestions != 1 || r.State != StateInProgress) {
			t.Fatalf("the row of the held task: %+v", r)
		}
	}
	v, err = e.s.Dispatch(in, OpListItems, json.RawMessage(`{"type":"task","full":true}`))
	e.ok(err)
	if full := v.(Items); len(full.Tasks) != 40 || len(full.Tasks[0].Acceptance) != 3 {
		t.Fatalf("full: %d tasks", len(full.Tasks))
	}
	// The terminal gets the full records.
	v, err = e.s.Dispatch(e.human, OpListItems, json.RawMessage(`{}`))
	e.ok(err)
	if _, ok := v.(Items); !ok {
		t.Fatalf("the terminal: %T", v)
	}
}
