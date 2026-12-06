package funnel

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHookStartAndStop(t *testing.T) {
	e := setup(t)
	impl := e.caller(RoleImplementer, "S1")
	ctx, err := e.s.HookStart(impl)
	e.ok(err)
	if !strings.Contains(ctx, "next_item") || !strings.Contains(ctx, "You hold no task") {
		t.Fatalf("start context:\n%s", ctx)
	}
	// Nothing is ready: the stop is permitted.
	block, _, err := e.s.HookStop(impl, StopInput{})
	e.ok(err)
	if block {
		t.Fatal("Stop blocked without work")
	}
	id := e.ready(TaskSpec{Title: "a", Role: RoleImplementer})
	block, reason, err := e.s.HookStop(impl, StopInput{})
	e.ok(err)
	if !block || !strings.Contains(reason, "call next_item") {
		t.Fatalf("Stop with a ready task: %v %q", block, reason)
	}
	// The hook never claims.
	e.state(id, StateReady)
	_, err = e.s.NextItem(impl)
	e.ok(err)
	block, reason, err = e.s.HookStop(impl, StopInput{})
	e.ok(err)
	if !block || !strings.Contains(reason, "You hold "+id) {
		t.Fatalf("Stop with a held task: %v %q", block, reason)
	}
	ctx, err = e.s.HookStart(impl)
	e.ok(err)
	if !strings.Contains(ctx, id) {
		t.Fatalf("start context without the held task:\n%s", ctx)
	}
}

func TestHookLoopGuard(t *testing.T) {
	e := setup(t)
	impl := e.caller(RoleImplementer, "S1")
	id := e.ready(TaskSpec{Title: "a", Role: RoleImplementer})
	_, err := e.s.NextItem(impl)
	e.ok(err)
	for i := 0; i < LoopGuard; i++ {
		block, _, err := e.s.HookStop(impl, StopInput{})
		e.ok(err)
		if !block {
			t.Fatalf("block %d: permitted too early", i)
		}
	}
	if block, _, _ := e.s.HookStop(impl, StopInput{}); block {
		t.Fatal("the loop guard did not permit the stop")
	}
	// Another call of the session resets the guard.
	_, err = e.s.Heartbeat(impl, id, "")
	e.ok(err)
	if block, _, _ := e.s.HookStop(impl, StopInput{}); !block {
		t.Fatal("no block after a heartbeat")
	}
}

func TestHookRoles(t *testing.T) {
	e := setup(t)
	e.ready(TaskSpec{Title: "a", Role: RoleImplementer})
	inbox := e.caller(RoleInbox, "S9")
	if block, _, _ := e.s.HookStop(inbox, StopInput{}); block {
		t.Fatal("the inbox blocked")
	}
	ctx, err := e.s.HookStart(inbox)
	e.ok(err)
	if !strings.Contains(ctx, "inbox") {
		t.Fatalf("inbox context: %s", ctx)
	}
	for _, c := range []Caller{e.caller("", "S2"), e.caller(RoleHuman, "S3"), e.caller(RoleImplementer, "")} {
		ctx, err := e.s.HookStart(c)
		e.ok(err)
		block, _, err := e.s.HookStop(c, StopInput{})
		e.ok(err)
		if ctx != "" || block {
			t.Fatalf("%+v: context %q, block %v", c, ctx, block)
		}
	}
	// A brief of the project replaces the default.
	e.ok(os.MkdirAll(filepath.Join(e.dir, "config", "briefs"), 0o755))
	e.ok(os.WriteFile(filepath.Join(e.dir, "config", "briefs", "implementer.md"), []byte("PROJECT BRIEF"), 0o644))
	ctx, err = e.s.HookStart(e.caller(RoleImplementer, "S4"))
	e.ok(err)
	if !strings.HasPrefix(ctx, "PROJECT BRIEF") {
		t.Fatalf("brief of the project: %s", ctx)
	}
}

func TestHookGivesAnswers(t *testing.T) {
	e := setup(t)
	impl := e.caller(RoleImplementer, "S1")
	id := e.ready(TaskSpec{Title: "a", Role: RoleImplementer})
	_, err := e.s.NextItem(impl)
	e.ok(err)
	_, err = e.s.Heartbeat(impl, id, "")
	e.ok(err)
	q, _, err := e.s.Ask(impl, AskSpec{Item: id, Text: "which?", Options: []string{"x", "y"}, Guess: "x"})
	e.ok(err)
	e.ok(e.s.Answer(e.human, q.ID, "y"))
	_, reason, err := e.s.HookStop(impl, StopInput{})
	e.ok(err)
	if !strings.Contains(reason, q.ID) || !strings.Contains(reason, ": y") {
		t.Fatalf("answer not in the Stop reason: %q", reason)
	}
}

func TestDispatch(t *testing.T) {
	e := setup(t)
	impl := e.caller(RoleImplementer, "S1")
	id := e.ready(TaskSpec{Title: "a", Role: RoleImplementer})
	v, err := e.s.Dispatch(impl, OpNextItem, nil)
	e.ok(err)
	if n := v.(Next); n.Next == nil || n.Next.Task.ID != id {
		t.Fatalf("next_item: %+v", v)
	}
	_, err = e.s.Dispatch(impl, OpHeartbeat, json.RawMessage(`{"task":"`+id+`"}`))
	e.ok(err)
	_, err = e.s.Dispatch(impl, OpCreateItem, json.RawMessage(`{"type":"task","title":"x"}`))
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("create_item of an implementer: %v", err)
	}
	_, err = e.s.Dispatch(impl, "bogus", nil)
	if !errors.Is(err, ErrUnknownTool) {
		t.Fatalf("unknown tool: %v", err)
	}
	v, err = e.s.Dispatch(e.human, OpCreateItem, json.RawMessage(`{"type":"task","title":"y","adrs":["ADR-0016"],
		"acceptance":["ok"]}`))
	e.ok(err)
	if task := v.(Task); len(task.ADRs) != 1 || task.ADRs[0] != "ADR-0016" {
		t.Fatalf("create_item: %+v", task)
	}
	_, err = e.s.Dispatch(e.human, OpMarkReady, json.RawMessage(`{"id":"`+v.(Task).ID+`","adrs":{"ADR-0016":"Accepted"}}`))
	e.ok(err)
	names := map[string]bool{}
	for _, tool := range ToolsFor(RoleInbox) {
		names[tool.Name] = true
	}
	if names[OpNextItem] || !names[OpAnswer] || !names[OpComplete] {
		t.Fatalf("tools of the inbox: %v", names)
	}
}

func TestSyncAll(t *testing.T) {
	e := setup(t)
	impl := e.caller(RoleImplementer, "S1")
	id := e.ready(TaskSpec{Title: "a", Role: RoleImplementer})
	e.s.SessionRegistered("S1")
	_, err := e.s.NextItem(impl)
	e.ok(err)
	// The proxy restarts: its list is empty, the lease gets the grace time.
	e.ok(e.s.SyncAll(nil))
	e.clk.advance(16 * time.Minute)
	e.ok(e.s.Sweep(e.human))
	e.state(id, StateReady)
}

// Spike F0-1: a sub-agent runs in the background, and the main Stop hook gets it in background_tasks. While one
// runs, the hook does not block for "call next_item" (the session waits for its sub-agents first). A held task
// still blocks.
func TestHookStopBackgroundTasks(t *testing.T) {
	e := setup(t)
	impl := e.caller(RoleImplementer, "S1")
	e.ready(TaskSpec{Title: "a", Role: RoleImplementer})
	var running, ended StopInput
	e.ok(json.Unmarshal([]byte(`{"stop_hook_active":false,"background_tasks":[{"type":"subagent","status":"running","agent_type":"general-purpose"}]}`), &running))
	e.ok(json.Unmarshal([]byte(`{"background_tasks":[{"type":"subagent","status":"completed"}]}`), &ended))
	if block, reason, err := e.s.HookStop(impl, running); err != nil || block {
		t.Fatalf("a running sub-agent and a ready task: %v %q %v", block, reason, err)
	}
	if block, reason, _ := e.s.HookStop(impl, ended); !block || !strings.Contains(reason, "call next_item") {
		t.Fatalf("an ended sub-agent: %v %q", block, reason)
	}
	_, err := e.s.NextItem(impl)
	e.ok(err)
	if block, reason, _ := e.s.HookStop(impl, running); !block || !strings.Contains(reason, "You hold ") {
		t.Fatalf("a held task and a running sub-agent: %v %q", block, reason)
	}
}
