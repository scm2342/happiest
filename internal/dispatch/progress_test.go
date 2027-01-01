package dispatch

import (
	"strings"
	"testing"
	"time"

	"github.com/scm2342/happiest/internal/funnel"
)

// updatesIdle is a session of the user that became the updates session, as the server sees it.
func (e *env) updatesIdle(id string) funnel.Caller {
	e.t.Helper()
	e.bound(id, funnel.RoleInbox)
	in := e.session(id, funnel.RoleInbox)
	e.op(in, funnel.OpStartUpdates, nil)
	up := e.svc.Current(in)
	e.stopTurn(up)
	e.tick() // the title
	return up
}

func (e *env) stopTurn(c funnel.Caller) {
	e.t.Helper()
	if block, _, err := e.svc.HookStop(c, funnel.StopInput{}); err != nil || block {
		e.t.Fatalf("the Stop hook: %v %v", block, err)
	}
}

// Questions 115 and 119: while work runs, the idle updates session gets a progress report each 5 minutes (the default), when
// something changed.
func TestProgressReport(t *testing.T) {
	e := setup(t)
	e.ok(e.svc.ConfigSet(e.human, "progress_report", ""))
	c := e.session("S", funnel.RoleImplementer)
	up := e.updatesIdle("UP")
	task := e.ready("one", funnel.RoleImplementer)
	e.claim(c)
	note := func(s string) { e.op(c, funnel.OpHeartbeat, map[string]any{"task": task, "note": s}) }
	want(t, e.tick())
	note("secret words of an agent")
	e.clk.advance(4 * time.Minute)
	want(t, e.tick())
	e.clk.advance(time.Minute)
	got := e.tick()
	want(t, got, "send UP [happiest] The regular progress report of the project p is due. Call the tool progress with minutes 5.")
	if strings.Contains(got[0], "secret") {
		t.Fatalf("the text of an agent is in the message: %s", got[0])
	}
	// The message did not start a turn yet, and a change comes: no second message.
	note("b")
	e.clk.advance(30 * time.Second)
	want(t, e.tick())
	// The user works with the session: the time starts again at the end of the turn.
	e.svc.HookPrompt(up)
	e.clk.advance(6 * time.Minute)
	want(t, e.tick())
	e.stopTurn(up)
	e.clk.advance(4 * time.Minute)
	want(t, e.tick())
	e.clk.advance(time.Minute)
	want(t, e.tick(), "send UP [happiest] The regular progress report")
	e.svc.HookPrompt(up)
	e.stopTurn(up)
	// Nothing changed: no report.
	e.clk.advance(20 * time.Minute)
	want(t, e.tick())
	note("c")
	want(t, e.tick(), "send UP [happiest] The regular progress report")
	e.svc.HookPrompt(up)
	e.stopTurn(up)
	// Another time, and off.
	e.op(e.human, funnel.OpConfigSet, map[string]any{"key": "progress_report", "value": "15m"})
	note("d")
	e.clk.advance(14 * time.Minute)
	want(t, e.tick())
	e.clk.advance(time.Minute)
	want(t, e.tick(), "send UP [happiest] The regular progress report")
	e.op(e.human, funnel.OpConfigSet, map[string]any{"key": "progress_report", "value": "off"})
	note("e")
	e.clk.advance(time.Hour)
	want(t, e.tick())
}

// A stop of the agents (the limit of the provider) gives no report: the report costs tokens too.
func TestNoProgressReportAtALimit(t *testing.T) {
	e := setup(t)
	e.ok(e.svc.ConfigSet(e.human, "progress_report", "5m"))
	c := e.session("S", funnel.RoleImplementer)
	e.updatesIdle("UP")
	task := e.ready("one", funnel.RoleImplementer)
	e.claim(c)
	want(t, e.tick())
	e.op(c, funnel.OpHeartbeat, map[string]any{"task": task, "note": "x"})
	e.svc.SetModelLimit("limit_day", "", e.clk.t.Add(time.Hour))
	e.clk.advance(10 * time.Minute)
	for _, call := range e.tick() {
		if strings.HasPrefix(call, "send UP") {
			t.Fatalf("a report at the limit: %s", call)
		}
	}
}

// Question 119: without an updates session nobody gets a report; the inbox stays quiet. A new updates session hears only
// what changed after its start, and one last report after the end of the work.
func TestReportsOnlyToTheUpdatesSession(t *testing.T) {
	e := setup(t)
	e.ok(e.svc.ConfigSet(e.human, "progress_report", ""))
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushIdle, "mode": funnel.PushOff})
	e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushTaskDone, "mode": funnel.PushSession})
	c := e.session("S", funnel.RoleImplementer)
	e.inboxIdle("IN")
	t1 := e.ready("one", funnel.RoleImplementer)
	t2 := e.ready("two", funnel.RoleImplementer)
	e.claim(c)
	want(t, e.tick())
	e.op(c, funnel.OpHeartbeat, map[string]any{"task": t1, "note": "a"})
	e.clk.advance(10 * time.Minute)
	want(t, e.tick())
	e.done(c, t1, "V1")
	want(t, e.tick(), "stop V1") // task_done has the mode session: the inbox does not get it
	e.bound("UP", funnel.RoleInbox)
	in := e.session("UP", funnel.RoleInbox)
	e.op(in, funnel.OpStartUpdates, nil)
	up := e.svc.Current(in)
	e.stopTurn(up)
	want(t, e.tick())
	if got := e.h.titles["UP"]; got != "updates: p" {
		t.Fatalf("the title: %q", got)
	}
	e.clk.advance(6 * time.Minute)
	want(t, e.tick())                                                    // nothing changed after its start
	e.op(c, funnel.OpHeartbeat, map[string]any{"task": t2, "note": "b"}) // the answer of submit gave it
	want(t, e.tick(), "send UP [happiest] The regular progress report")
	e.svc.HookPrompt(up)
	e.stopTurn(up)
	e.done(c, t2, "V2")
	e.clk.advance(PushSettle)
	want(t, e.tick(), "send UP [happiest] Done in the work funnel: "+t2, "stop V2")
	e.svc.HookPrompt(up)
	e.stopTurn(up)
	// No work runs: one last report.
	e.clk.advance(5 * time.Minute)
	want(t, e.tick(), "send UP [happiest] The regular progress report")
	e.svc.HookPrompt(up)
	e.stopTurn(up)
	e.ready("three", funnel.RoleSpec)
	e.h.take()
	// The user stops the session: no message to it or to the inbox.
	e.svc.SessionGone("UP")
	e.tick()
	e.clk.advance(20 * time.Minute)
	for _, call := range e.tick() {
		if strings.HasPrefix(call, "send ") {
			t.Fatalf("a message without an updates session: %s", call)
		}
	}
}

// Question 115: the session of the user hears that auto mode started a release, once, also after a restart.
func TestAutoStartOfAReleaseIsTold(t *testing.T) {
	for _, mode := range []string{"default", funnel.PushOff, funnel.PushBoth} {
		t.Run(mode, func(t *testing.T) {
			e := setup(t)
			e.ok(e.svc.ConfigSet(e.human, "release_auto", "true"))
			e.ok(e.svc.ConfigSet(e.human, "release_push", "true"))
			e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushRelease, "mode": mode})
			release := func(name string) (string, string) {
				r := e.op(e.human, funnel.OpCreateItem, map[string]any{"type": "release", "name": name}).(funnel.Release)
				task := e.op(e.human, funnel.OpCreateItem, map[string]any{"title": "work " + name, "role": "implementer",
					"release": r.ID, "acceptance": []string{"x"}}).(funnel.Task)
				e.op(e.human, funnel.OpMarkReady, map[string]any{"id": task.ID})
				return r.ID, task.ID
			}
			r1, t1 := release("one")
			r2, _ := release("two")
			e.op(e.human, funnel.OpUpdateItem, map[string]any{"id": r1, "fields": map[string]string{"state": "active"}})
			c := e.session("S", funnel.RoleImplementer)
			in := e.session("IN", funnel.RoleInbox) // a turn runs
			e.claim(c)
			want(t, e.tick()) // the user started the first release: no message
			e.done(c, t1, "V")
			v := e.session("V2", funnel.RoleVerifier)
			check := e.claim(v)
			e.op(v, funnel.OpReportCheck, map[string]any{"task": check, "commit": "def5678", "passed": true, "summary": "ok",
				"remote": "https://git.example/p.git"})
			// The dispatcher restarts, then the turn of the user ends.
			var got []string
			calls := func() {
				for _, call := range e.tick() {
					if strings.HasPrefix(call, "send IN") || strings.HasPrefix(call, "notify happiest: release") {
						got = append(got, call)
					}
				}
			}
			calls()
			if mode == "default" {
				e.newDispatcher()
				calls()
			}
			e.stopTurn(in)
			e.clk.advance(PushSettle)
			calls()
			e.clk.advance(time.Minute)
			calls()
			switch mode {
			case funnel.PushOff:
				want(t, got)
				return
			case funnel.PushBoth:
				want(t, got[:1], "notify happiest: release "+r2+" started (p)")
				got = got[1:]
			}
			want(t, got, "send IN [happiest] Auto mode: the work on the release "+r2+` ("two") of the project p started by `+
				"itself after "+r1+".")
			if !strings.Contains(got[0], "<option>Push "+r1) {
				t.Fatalf("the release that waits for the user: %s", got[0])
			}
		})
	}
}
