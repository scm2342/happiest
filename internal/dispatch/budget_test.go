package dispatch

import (
	"strings"
	"testing"
	"time"

	"github.com/scm2342/happiest/internal/funnel"
)

// Question 118: the session of the user hears that the agents stopped at the budget, with the reason and the time, and
// later that they continue. In the app the stop looks like an error of the provider.
func TestBudgetStopIsTold(t *testing.T) {
	for _, mode := range []string{"default", funnel.PushNotify} {
		t.Run(mode, func(t *testing.T) {
			e := setup(t)
			e.op(e.human, funnel.OpSetBudget, map[string]any{"window": "5h", "percent": 95})
			e.op(e.human, funnel.OpSetPush, map[string]any{"event": funnel.PushBudget, "mode": mode})
			c := e.session("S", funnel.RoleImplementer)
			in := e.session("IN", funnel.RoleInbox) // a turn of the user runs
			t1 := e.ready("one", funnel.RoleImplementer)
			e.claim(c)
			var got []string
			tick := func() []string {
				got = nil
				for _, call := range e.tick() {
					if strings.HasPrefix(call, "send IN") {
						got = append(got, call)
					}
				}
				return got
			}
			tick()
			reset := e.clk.Now().Add(135 * time.Minute)
			use := func(p float64, reset time.Time) {
				e.svc.SetUsage(map[string]funnel.UsageWindow{"5h": {Percent: p, Reset: reset, At: e.clk.Now()}})
			}
			use(95, reset)
			want(t, tick()) // the session is not idle: the message waits
			e.svc.SessionGone("S")
			e.stopTurn(in)
			e.clk.advance(PushSettle)
			if tick(); mode == funnel.PushNotify {
				want(t, got)
				return
			}
			want(t, got, "send IN [happiest] The agents of the project p stopped at the budget. This is not a fault.")
			for _, w := range []string{"95 %", "2 h 15 min", t1, funnel.AppError, "<option>Continue now: remove the budget of 5h</option>"} {
				if !strings.Contains(got[0], w) {
					t.Errorf("no %q in: %s", w, got[0])
				}
			}
			// The service says why, for a question of the user.
			list := e.op(in, funnel.OpSessions, nil).(funnel.SessionList)
			if len(list.Stopped) != 2 || !strings.Contains(list.Stopped[0], "5h") {
				t.Errorf("sessions: %q", list.Stopped)
			}
			for _, s := range list.Sessions {
				if (s.ID == "S") != (s.Stopped == funnel.HaltBudget) {
					t.Errorf("session %s: stopped %q", s.ID, s.Stopped)
				}
			}
			p := e.op(in, funnel.OpProgress, nil).(funnel.ProgressView)
			if len(p.Stopped) != 2 || len(p.Running) != 1 || p.Running[0].Stopped != funnel.HaltBudget {
				t.Errorf("progress: %+v", p)
			}
			// Once, also when the user talks to the session and the usage grows.
			e.stopTurn(in)
			use(96, reset)
			e.clk.advance(time.Hour)
			want(t, tick())
			e.clk.advance(76 * time.Minute)
			want(t, tick(), "send IN [happiest] The agents of the project p work again")
			e.stopTurn(in)
			e.clk.advance(time.Minute)
			want(t, tick())
			if l := e.op(in, funnel.OpSessions, nil).(funnel.SessionList); len(l.Stopped) != 0 {
				t.Errorf("after the stop: %q", l.Stopped)
			}
		})
	}
}

// A stop that ended before the session was idle gives no message, and the start after it neither.
func TestShortBudgetStopGivesNoMessage(t *testing.T) {
	e := setup(t)
	e.op(e.human, funnel.OpSetBudget, map[string]any{"window": "5h", "percent": 95})
	c := e.session("S", funnel.RoleImplementer)
	in := e.session("IN", funnel.RoleInbox)
	e.ready("one", funnel.RoleImplementer)
	e.claim(c)
	e.svc.SetUsage(map[string]funnel.UsageWindow{"5h": {Percent: 95, Reset: e.clk.Now().Add(time.Minute), At: e.clk.Now()}})
	e.tick()
	e.clk.advance(2 * time.Minute)
	e.stopTurn(in)
	e.clk.advance(PushSettle)
	for _, call := range e.tick() {
		if strings.HasPrefix(call, "send IN") {
			t.Fatalf("a message: %s", call)
		}
	}
}
