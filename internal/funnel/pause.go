package funnel

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"time"
)

// The stop of the agents (plan 06, "Stop the agents" and "The budget"): the pause of the user, the budget of the
// usage of the subscription, and the list of the sessions of a project.

// UsageWindow is the usage of one window of the provider ("5h", "7d"), as happiest-proxy read it from the last
// answer of the provider.
type UsageWindow struct {
	// Percent is the used part of the window.
	Percent float64 `json:"percent"`
	// Reset is the time when the window starts again (zero: the provider did not say).
	Reset time.Time `json:"reset,omitzero"`
	// At is the time of the answer.
	At time.Time `json:"at"`
}

// BudgetStop says that the agents of a project are stopped because the usage reached the budget.
type BudgetStop struct {
	// Window is a usage window of the provider (5h, 7d) with Percent, Limit and Until, or BudgetCost with Cost and
	// CostLimit (dollars); the stop of the cost has no end (Until is zero): the user gives the next amount.
	Window    string    `json:"window"`
	Percent   int       `json:"percent,omitempty"`
	Limit     int       `json:"limit,omitempty"`
	Until     time.Time `json:"until,omitzero"`
	Cost      float64   `json:"cost,omitempty"`
	CostLimit float64   `json:"cost_limit,omitempty"`
}

// Key names one stop, so that the dispatcher tells the user about it one time.
func (b BudgetStop) Key() string {
	return fmt.Sprintf("%s %s %v", b.Window, b.Until.Format(time.RFC3339), b.CostLimit)
}

// Text says why the agents are stopped and when they continue. The time that is left comes first: the user can be in
// another time zone than the service.
func (b BudgetStop) Text(now time.Time) string {
	if b.Window == BudgetCost {
		return fmt.Sprintf("The cost of the project is %.2f dollars (budget %.2f). The sessions of the agents stop "+
			"until the user gives the next amount (budget cost +N).", b.Cost, b.CostLimit)
	}
	return fmt.Sprintf("The usage of the window %s is %d %% (budget %d %%). The sessions of the agents stop. They "+
		"continue by themselves in about %s (at %s).", b.Window, b.Percent, b.Limit, left(b.Until.Sub(now)),
		b.Until.Format(time.RFC3339))
}

// left gives a time in minutes, hours or days.
func left(d time.Duration) string {
	m := max(int(math.Ceil(d.Minutes())), 1)
	switch {
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m < 48*60:
		return fmt.Sprintf("%d h %d min", m/60, m%60)
	}
	return fmt.Sprintf("%d days", m/(24*60))
}

// usageAge is the time for which a usage without a reset time stops the agents.
const usageAge = time.Hour

// The reasons of a stop of the sessions of a role (DispatchView.Halt).
const (
	HaltPause  = "pause"
	HaltBudget = "budget"
)

// SetUsage records the usage of the windows of the provider (happiest-proxy, from the headers of a model answer).
func (s *Service) SetUsage(u map[string]UsageWindow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, w := range BudgetWindows {
		n, ok := u[w]
		if !ok {
			continue
		}
		if n.At.IsZero() {
			n.At = s.now()
		}
		old, had := s.usage[w]
		if !had || math.Floor(old.Percent) != math.Floor(n.Percent) || !old.Reset.Equal(n.Reset) {
			changed = true
		}
		s.usage[w] = n
	}
	if changed {
		s.bump()
	}
}

// budgetStop says if the project reached a budget: the budget of the cost, else the usage window with the latest
// end, or nil. The stop of a window ends at its reset time; the first model answer after it gives the new usage.
func (s *Service) budgetStop(st *store, now time.Time) *BudgetStop {
	if out := s.costStop(st); out != nil {
		return out
	}
	var out *BudgetStop
	for _, w := range BudgetWindows {
		limit := st.cfg.Budget[w]
		u, ok := s.usage[w]
		if limit <= 0 || !ok || u.Percent < float64(limit) {
			continue
		}
		until := u.Reset
		if until.IsZero() {
			until = u.At.Add(usageAge)
		}
		if now.Before(until) && (out == nil || until.After(out.Until)) {
			out = &BudgetStop{Window: w, Percent: int(u.Percent), Limit: limit, Until: until}
		}
	}
	return out
}

// frozen says if the dispatcher stops the sessions of a worker role, and why (HaltPause, HaltBudget). The leases
// of such sessions do not end.
func (s *Service) frozen(st *store, role string, now time.Time) string {
	if !slices.Contains(WorkerRoles, role) {
		return ""
	}
	if rc := st.cfg.Roles[role]; rc.Paused && rc.Stopped {
		return HaltPause
	}
	if s.budgetStop(st, now) != nil {
		return HaltBudget
	}
	return ""
}

// AppError is the text that the app shows in a session that happiest stopped in the middle of a turn.
const AppError = "Provider reported an error"

// stops says why sessions of the agents do not work now: the budget, a pause with the mode now, a limit of the
// provider. Empty: nothing stops them.
func (s *Service) stops(st *store, now time.Time) []string {
	var out []string
	if b := s.budgetStop(st, now); b != nil {
		out = append(out, b.Text(now))
	}
	for _, r := range WorkerRoles {
		if s.frozen(st, r, now) == HaltPause {
			out = append(out, fmt.Sprintf("The user stopped the role %s (pause, mode now). It continues after pause with "+
				"the mode off.", r))
		}
	}
	if len(out) > 0 {
		out = append(out, "A stopped session keeps its task and its files. The app shows such a stop as \""+AppError+
			"\": it is not a fault.")
	}
	if l := s.modelLimit(now); l != nil {
		out = append(out, fmt.Sprintf("Model requests are refused (%s). The sessions continue by themselves in about %s.",
			l.Reason, left(l.Until.Sub(now))))
	}
	return out
}

// thaw starts the clocks of the leases again for each role whose stop ended since the last sweep: the grace time
// and the idle time count from now, so that the dispatcher can wake the sessions.
func (s *Service) thaw(st *store, now time.Time) {
	for _, role := range WorkerRoles {
		k := st.cfg.Project + "/" + role
		is := s.frozen(st, role, now) != ""
		if s.wasFrozen[k] && !is {
			for _, task := range st.tasks {
				var ids []string
				if task.Lease != nil && task.Role == role {
					ids = append(ids, task.Lease.Session)
				}
				if task.ReviewLease != nil && role == RoleVerifier {
					ids = append(ids, task.ReviewLease.Session)
				}
				for _, id := range ids {
					s.lastSeen[id] = now
					if _, gone := s.goneAt[id]; gone {
						s.goneAt[id] = now
					}
				}
			}
		}
		s.wasFrozen[k] = is
	}
}

// Paused is the answer of pause: the state of each worker role (runs, paused, stopped).
type Paused struct {
	Roles  map[string]string `json:"roles"`
	Budget *BudgetStop       `json:"budget,omitempty"`
	// ModelLimit: the provider refuses model requests until a time; the sessions continue by themselves.
	ModelLimit *ModelLimit `json:"model_limit,omitempty"`
	Note       string      `json:"note,omitempty"`
}

// The modes of pause.
const (
	PauseOn  = "on"  // no new task and no new session; a running session finishes its task
	PauseNow = "now" // as on, and the dispatcher stops the running sessions; each task stays with its session
	PauseOff = "off" // the roles run again
)

// SetPause is the tool pause: it stops or starts the work of a worker role, or of all worker roles (role "" or
// "all"), and gives the state of each role. Without a mode it only gives the state. The user and the role inbox.
func (s *Service) SetPause(c Caller, mode, role string) (Paused, error) {
	out := Paused{Roles: map[string]string{}}
	err := s.do(c, OpPause, func(t *tx) error {
		cfg := t.cfg()
		if mode != "" {
			roles := []string{role}
			switch {
			case role == "" || role == "all":
				roles = WorkerRoles
			case !slices.Contains(WorkerRoles, role):
				return refused("role %q: one of %v, or all", role, WorkerRoles)
			}
			if mode != PauseOn && mode != PauseNow && mode != PauseOff {
				return refused("mode %q: on (the running sessions finish their task), now (the running sessions stop) "+
					"or off", mode)
			}
			next := map[string]RoleConfig{}
			for k, v := range cfg.Roles {
				next[k] = v
			}
			for _, r := range roles {
				rc := next[r]
				rc.Paused, rc.Stopped = mode != PauseOff, mode == PauseNow
				next[r] = rc
			}
			cfg.Roles = next
			t.st.cfg = cfg
			t.ids = append(t.ids, "config")
			if err := t.st.writeConfig(); err != nil {
				return err
			}
			switch mode {
			case PauseOn:
				out.Note = "The roles get no new task and no new session. A running session finishes its task."
			case PauseNow:
				out.Note = "The dispatcher stops the running sessions now. Each task stays with its session, and the " +
					"session continues it after pause with the mode off."
			case PauseOff:
				out.Note = "The roles run again. A stopped session continues its task."
			}
		}
		for _, r := range WorkerRoles {
			rc := cfg.Roles[r]
			switch {
			case rc.Paused && rc.Stopped:
				out.Roles[r] = "stopped"
			case rc.Paused:
				out.Roles[r] = "paused"
			default:
				out.Roles[r] = "runs"
			}
		}
		out.Budget = t.s.budgetStop(t.st, t.now)
		out.ModelLimit = t.s.modelLimit(t.now)
		return nil
	})
	return out, err
}

// Budgets is the answer of budget: the budget of the project, the usage that happiest-proxy read, and the stop.
type Budgets struct {
	Budget map[string]int         `json:"budget"`
	Usage  map[string]UsageWindow `json:"usage"`
	// Cost is the budget of the cost; Spend is the count of the tokens and their cost at the list prices.
	Cost    CostBudget  `json:"cost"`
	Spend   Spend       `json:"spend"`
	Stopped *BudgetStop `json:"stopped,omitempty"`
	Note    string      `json:"note,omitempty"`
}

// SetBudget is the tool budget. It sets the percent of a usage window of the provider (5h, 7d) at which the agents
// of the project stop until the window starts again (percent 0 removes it), or the cost of the project at which
// they stop until the user gives the next amount (window cost). It gives the budgets, the usage and the count of
// the tokens. Without a window it only gives them. The user and the role inbox.
func (s *Service) SetBudget(c Caller, ch BudgetChange) (Budgets, error) {
	out := Budgets{Budget: map[string]int{}, Usage: map[string]UsageWindow{}}
	err := s.do(c, OpSetBudget, func(t *tx) error {
		cfg := t.cfg()
		sp := t.s.spendOf(cfg.Project)
		if ch.Window != "" {
			switch {
			case ch.Window == BudgetCost:
				if err := ch.setCost(&cfg, sp.Total); err != nil {
					return err
				}
			case !slices.Contains(BudgetWindows, ch.Window):
				return refused("window %q: one of %v, or %s", ch.Window, BudgetWindows, BudgetCost)
			case ch.Percent < 0 || ch.Percent > 100:
				return refused("percent %d: from 1 to 100, or 0 for no budget", ch.Percent)
			default:
				next := map[string]int{}
				for k, v := range cfg.Budget {
					next[k] = v
				}
				if ch.Percent == 0 {
					delete(next, ch.Window)
				} else {
					next[ch.Window] = ch.Percent
				}
				if len(next) == 0 {
					next = nil
				}
				cfg.Budget = next
			}
			t.st.cfg = cfg
			t.ids = append(t.ids, "config")
			if err := t.st.writeConfig(); err != nil {
				return err
			}
		}
		for k, v := range cfg.Budget {
			out.Budget[k] = v
		}
		for k, v := range t.s.usage {
			out.Usage[k] = v
		}
		out.Spend = *sp
		if !ch.Tasks {
			out.Spend.Tasks = nil
		}
		out.Cost = CostBudget{Limit: cfg.BudgetCost, Spent: sp.Total.Cost}
		if cfg.BudgetCost > 0 {
			out.Cost.Left = math.Round((cfg.BudgetCost-float64(sp.Total.Micro)/1e6)*100)/100 + 0 // + 0: no negative zero
		}
		out.Stopped = t.s.budgetStop(t.st, t.now)
		out.Note = "The usage is the used part of a window of the subscription (5h: five hours, 7d: seven days), from " +
			"the last model answer. At the budget of a window the dispatcher stops the sessions of the agents until " +
			"the window starts again. The cost is the tokens of all sessions of the project at the list prices of the " +
			"provider (dollars; with a subscription it is not a bill). At the budget of the cost the sessions of the " +
			"agents stop until the user gives the next amount. The session of the user continues."
		if len(out.Usage) == 0 {
			out.Note += " No usage is known yet (no model answer since the start of the service)."
		}
		if len(sp.Unpriced) > 0 {
			out.Note += " Some models have no price in the table (unpriced); their cost is the highest price."
		}
		return nil
	})
	return out, err
}

// SessionRow is one session of a project in the answer of sessions.
type SessionRow struct {
	ID   string `json:"id"`
	Role string `json:"role"`
	// Tasks are the tasks that the session held, in the order of their IDs; Holds are the tasks it holds now.
	Tasks []string `json:"tasks,omitempty"`
	Holds []string `json:"holds,omitempty"`
	// Running: the backend of the session runs now. A running session can wait: LastCall is the time of its last
	// call of a tool or a hook (not known after a restart of the service), and WaitsForLimit says that the provider
	// refused its last model request (the usage limit).
	Running       bool       `json:"running"`
	LastCall      *time.Time `json:"last_call,omitempty"`
	WaitsForLimit bool       `json:"waits_for_limit,omitempty"`
	// Stopped is why happiest stopped the session, which holds a task (HaltPause, HaltBudget).
	Stopped string `json:"stopped,omitempty"`
}

// ModelLimit says that a limit of the model requests stops the sessions until a time.
type ModelLimit struct {
	Reason string    `json:"reason"`
	Until  time.Time `json:"until"`
}

func (s *Service) modelLimit(now time.Time) *ModelLimit {
	if !now.Before(s.limitUntil) {
		return nil
	}
	return &ModelLimit{Reason: s.limitReason, Until: s.limitUntil}
}

// SessionList is the answer of sessions.
type SessionList struct {
	Sessions []SessionRow `json:"sessions"`
	// ModelLimit: the provider (or a limit of happiest) refuses model requests until a time; the sessions wait and
	// continue by themselves.
	ModelLimit *ModelLimit `json:"model_limit,omitempty"`
	// Stopped says why the agents do not work now, and when they continue.
	Stopped []string `json:"agents_stopped,omitempty"`
	Note    string   `json:"note,omitempty"`
}

// Sessions is the tool sessions: the sessions of the project with their roles and their tasks, so that the user
// can find the session that did a task and read it (a retrospective). task limits the list to the sessions of one
// task. The user and the role inbox.
func (s *Service) Sessions(c Caller, task string) (SessionList, error) {
	var out SessionList
	err := s.do(c, OpSessions, func(t *tx) error {
		if task != "" {
			if _, ok := t.st.tasks[task]; !ok {
				return refused("no task %s", task)
			}
		}
		rows := map[string]*SessionRow{}
		row := func(id, role string) *SessionRow {
			r, ok := rows[id]
			if !ok {
				if bound := t.st.roles[id]; bound != "" {
					role = bound
				}
				r = &SessionRow{ID: id, Role: role, Running: t.s.registered[id], WaitsForLimit: t.s.limitWait[id]}
				if seen, ok := t.s.lastSeen[id]; ok {
					r.LastCall = &seen
				}
				rows[id] = r
			}
			if r.Role == "" {
				r.Role = role
			}
			return r
		}
		if task == "" {
			for id, role := range t.st.roles {
				row(id, role)
			}
		}
		for _, id := range sortedKeys(t.st.tasks) {
			tk := t.st.tasks[id]
			if task != "" && id != task {
				continue
			}
			for _, sess := range tk.Sessions {
				r := row(sess, "")
				if !slices.Contains(r.Tasks, id) {
					r.Tasks = append(r.Tasks, id)
				}
			}
			if tk.Lease != nil {
				r := row(tk.Lease.Session, tk.Role)
				r.Holds = append(r.Holds, id)
			}
			if tk.ReviewLease != nil {
				r := row(tk.ReviewLease.Session, RoleVerifier)
				r.Holds = append(r.Holds, id)
			}
		}
		for _, id := range sortedKeys(rows) {
			if r := rows[id]; len(r.Holds) > 0 && !r.Running {
				r.Stopped = t.s.frozen(t.st, r.Role, t.now)
			}
			out.Sessions = append(out.Sessions, *rows[id])
		}
		sort.SliceStable(out.Sessions, func(i, j int) bool { return out.Sessions[i].Role < out.Sessions[j].Role })
		out.ModelLimit = t.s.modelLimit(t.now)
		out.Stopped = t.s.stops(t.st, t.now)
		out.Note = fmt.Sprintf("%d sessions. Read a session with the tools of Happier: session_transcript_get or "+
			"session_history_get with its id as sessionId.", len(out.Sessions))
		return nil
	})
	return out, err
}
