package funnel

import (
	"encoding/json"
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
	bs, err := e.s.SetBudget(e.human, "5h", 0)
	e.ok(err)
	if len(bs.Budget) != 0 || bs.Stopped != nil {
		t.Fatalf("after percent 0: %+v", bs)
	}
	if _, err := e.s.SetBudget(e.human, "1h", 50); err == nil {
		t.Error("an unknown window is accepted")
	}
	if _, err := e.s.SetBudget(e.human, "7d", 101); err == nil {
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
