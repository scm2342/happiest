// happiest-funnel is the work funnel of happiest (plan 06, ADR-0016). `serve` runs the service: the session socket
// for happiest-proxy (the MCP server and the hooks of the sessions) and the local socket for trusted local clients.
// The other commands are the commands of the user in the terminal of the daemon pod. They use the local socket when
// it exists; else they work on the state directory directly (only while no service runs: the service holds a lock).
//
//	happiest-funnel serve [--session-socket PATH] [--local-socket PATH] [--sweep 30s]
//	happiest-funnel dispatch [--happier PATH] [--workspaces DIR]
//	happiest-funnel init PROJECT [--owner USER]
//	happiest-funnel config get [KEY] | config set KEY VALUE
//	happiest-funnel create task --title T [--role R] [--release R] [--priority N] [--accept A]… [--depends ID]… …
//	happiest-funnel create release --name N [--order N] [--target B] [--release-branch B]
//	happiest-funnel update ID KEY=VALUE…
//	happiest-funnel list [--type T] [--state S] [--release R] [--role R] [--kind K]
//	happiest-funnel show ID
//	happiest-funnel mark-ready ID [--adr ADR-0001=Accepted]…
//	happiest-funnel inbox
//	happiest-funnel answer ID TEXT
//	happiest-funnel complete ID RESULT
//	happiest-funnel cancel ID REASON
//	happiest-funnel roadmap
//
// Environment: HAPPIEST_FUNNEL_STATE (the state directory, default /var/lib/happiest-funnel), HAPPIEST_FUNNEL_PROJECT
// (the project when --project is not given), HAPPIEST_USER (the user, default the owner of the project),
// HAPPIEST_FUNNEL_SOCKET (the local socket, default /run/happiest/funnel-local.sock).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/scm2342/happiest/internal/dispatch"
	"github.com/scm2342/happiest/internal/funnel"
	"github.com/scm2342/happiest/internal/funnelsrv"
)

// dispatchCmd runs the dispatcher (plan 06, "The dispatcher"; step F3) until SIGTERM or SIGINT.
func dispatchCmd(socket string, args []string) error {
	f := flag.NewFlagSet("dispatch", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	happier := f.String("happier", env("HAPPIEST_HAPPIER", "happier"), "")
	workspaces := f.String("workspaces", env("HAPPIEST_WORKSPACES", "/workspaces"), "")
	// A finished session stops when its turn ended (the hook Stop), or this time after its last call.
	grace := f.Duration("finish-grace", dispatch.FinishGrace, "")
	if err := f.Parse(args); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	user := env("HAPPIEST_USER", "user")
	d := &dispatch.Dispatcher{Happier: dispatch.CLI{Path: *happier},
		Funnel: dispatch.Local{Client: funnelsrv.Client{Socket: socket}, User: user}, Log: log, Workspaces: *workspaces,
		FinishGraceTime: grace}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	log.Info("dispatcher", "socket", socket, "happier", *happier, "workspaces", *workspaces)
	return d.Run(ctx)
}

const usageText = `usage: happiest-funnel [--state DIR] [--project P] [--socket PATH] [--json] COMMAND …
  serve [--session-socket P] [--local-socket P] [--sweep D]   run the service
  dispatch [--happier PATH] [--workspaces DIR] [--finish-grace D]
                                       run the dispatcher (a client of the local socket)
  init PROJECT [--owner USER]          make a project (its state repository)
  config get [KEY]                     show the configuration, or one key (dotted, for example roles.verifier)
  config set KEY VALUE                 change one key (VALUE is JSON, or a string)
  pause [--now] [ROLE…]                stop the work of roles (default: spec, implementer, verifier): no new task;
                                       with --now the running sessions stop also and keep their tasks.
                                       pause --show: only the state
  resume [ROLE…]                       start the work of the roles again
  budget [WINDOW PERCENT]              show the usage of the subscription, the tokens of the project with their
                                       cost, and the budgets; or set a budget: the agents stop at PERCENT of the
                                       WINDOW (5h or 7d) until it starts again; 0 or off removes it
  budget cost +N | N | off             the agents stop when the cost of the project (dollars at the list prices)
                                       reaches the limit: +N gives N dollars more from now, N sets the limit
  budget tasks                         as budget, with the tokens and the cost of each task
  sessions [TASK]                      the sessions of the project with their roles and tasks (or of one task)
  push [EVENT MODE]                    show what happiest tells you by itself, or set it: EVENT is idle, questions,
                                       blocking, task_done, release_started or budget; MODE is off, notify, session, both or default
  model [ROLE MODEL]                   show the model of each role, or set it: ROLE is a role or all, MODEL is an
                                       alias of Claude Code (opus, sonnet, haiku), a model ID, or default
  create task --title T [options]      make a task in the state draft (create task -h: the options)
  create release --name N [options]    make a release in the state planned
  update ID KEY=VALUE…                 change fields of a task or a release (state=active activates a release,
                                       state=draft holds a ready task back)
  list [--type T] [--state S] [--release R] [--role R] [--kind K]
  show ID                              show one item
  mark-ready ID [--adr ADR-N=STATUS]…  draft -> ready, if the Definition of Ready passes
  inbox [--limit N]                    the open questions (blocking first; N of them), proposals, amendments, tasks
                                       of the role human
  answer ID TEXT [ID TEXT]…            answer questions: TEXT #N is option N, # is the recommendation (* in the
                                       inbox); accept or reject (#1 or #2) for a proposal
  complete ID RESULT                   complete a task of the role human (a release task: RESULT is the tag)
  cancel ID REASON                     cancel a task in draft, ready or blocked, or a release without open tasks
  roadmap                              the releases in order, then the backlog
  ticket ROLE                          a ticket for a session of the role spec, implementer or verifier (5 minutes,
                                       once): HAPPIEST_FUNNEL_TICKET of the session gives the role`

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "happiest-funnel:", err)
		if errors.Is(err, errUsage) {
			fmt.Fprintln(os.Stderr, usageText)
			os.Exit(2)
		}
		os.Exit(1)
	}
}

var errUsage = errors.New("usage")

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// backend runs one tool as the user: through the local socket of the service, or on the state directory.
type backend interface {
	call(tool string, args any, out any) error
}

type direct struct {
	svc *funnel.Service
	c   funnel.Caller
}

func (d direct) call(tool string, args any, out any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	v, err := d.svc.Dispatch(d.c, tool, raw)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

type remote struct {
	cl            funnelsrv.Client
	project, user string
}

func (r remote) call(tool string, args any, out any) error {
	return r.cl.Call(r.project, r.user, tool, args, out)
}

func run(args []string, out io.Writer) error {
	g := flag.NewFlagSet("happiest-funnel", flag.ContinueOnError)
	g.SetOutput(io.Discard)
	state := g.String("state", env("HAPPIEST_FUNNEL_STATE", "/var/lib/happiest-funnel"), "")
	project := g.String("project", os.Getenv("HAPPIEST_FUNNEL_PROJECT"), "")
	socket := g.String("socket", env("HAPPIEST_FUNNEL_SOCKET", "/run/happiest/funnel-local.sock"), "")
	asJSON := g.Bool("json", false, "")
	if err := g.Parse(args); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	rest := g.Args()
	if len(rest) == 0 {
		return errUsage
	}
	cmd, rest := rest[0], rest[1:]
	if cmd == "serve" {
		return serve(*state, *socket, rest)
	}
	if cmd == "dispatch" {
		return dispatchCmd(*socket, rest)
	}
	c := funnel.Caller{User: os.Getenv("HAPPIEST_USER"), Session: "terminal", Role: funnel.RoleHuman, Project: *project}
	if cmd != "init" && c.Project == "" {
		return errors.New("no project: give --project or HAPPIEST_FUNNEL_PROJECT")
	}
	if c.User == "" {
		c.User = "user"
	}
	var be backend
	if fi, err := os.Stat(*socket); err == nil && fi.Mode()&os.ModeSocket != 0 {
		be = remote{cl: funnelsrv.Client{Socket: *socket}, project: c.Project, user: c.User}
	} else {
		lock, err := funnelsrv.Lock(*state)
		if err != nil {
			return err
		}
		defer lock.Close()
		be = direct{svc: funnel.New(*state, nil), c: c}
	}
	p := printer{out: out, json: *asJSON}
	switch cmd {
	case "init":
		f := flag.NewFlagSet("init", flag.ContinueOnError)
		owner := f.String("owner", env("HAPPIEST_USER", ""), "")
		if err := parse(f, rest, 1); err != nil {
			return err
		}
		if *owner == "" {
			return errors.New("init needs --owner or HAPPIEST_USER")
		}
		if err := be.call(funnel.OpInit, funnel.Args{Project: f.Arg(0), Owner: *owner}, nil); err != nil {
			return err
		}
		fmt.Fprintf(out, "project %s made\n", f.Arg(0))
		return nil
	case "config":
		return configCmd(be, rest, out)
	case "pause", "resume":
		// pause [--now] [ROLE…]: the roles get no task and no new session; a running session finishes its task.
		// With --now the dispatcher also stops the running sessions; each task stays with its session. Without a
		// role: the roles of the dispatcher (spec, implementer, verifier). pause --show: only the state.
		mode, roles := funnel.PauseOn, []string{}
		if cmd == "resume" {
			mode = funnel.PauseOff
		}
		for _, r := range rest {
			switch {
			case r == "--now" && cmd == "pause":
				mode = funnel.PauseNow
			case r == "--show" && cmd == "pause":
				mode = ""
			case strings.HasPrefix(r, "-"):
				return errUsage
			default:
				roles = append(roles, r)
			}
		}
		if len(roles) == 0 {
			roles = []string{"all"}
		}
		var ps funnel.Paused
		for _, r := range roles {
			if err := be.call(funnel.OpPause, funnel.Args{Mode: mode, Role: r}, &ps); err != nil {
				return err
			}
		}
		for _, r := range funnel.WorkerRoles {
			fmt.Fprintf(out, "%-12s %s\n", r, ps.Roles[r])
		}
		if b := ps.Budget; b != nil {
			fmt.Fprintln(out, "stopped by the budget: "+b.Text(time.Now()))
		}
		if ps.Note != "" {
			fmt.Fprintln(out, ps.Note)
		}
		return nil
	case "budget":
		// budget: the budgets, the usage and the tokens. budget tasks: also the tokens of each task. budget WINDOW
		// PERCENT: the agents stop at PERCENT of the window (5h, 7d) until the window starts again; PERCENT 0 or off
		// removes the budget. budget cost +N | N | off: the budget of the cost in dollars.
		a := funnel.Args{}
		switch {
		case len(rest) == 0:
		case len(rest) == 1 && rest[0] == "tasks":
			a.Tasks = true
		case len(rest) == 2 && rest[0] == funnel.BudgetCost:
			a.Window = rest[0]
			if v := strings.TrimPrefix(rest[1], "$"); v != "off" {
				a.Add = strings.HasPrefix(v, "+")
				n, err := strconv.ParseFloat(strings.TrimPrefix(strings.TrimPrefix(v, "+"), "$"), 64)
				if err != nil || n < 0 {
					return errUsage
				}
				a.Amount = n
			}
		case len(rest) == 2:
			a.Window = rest[0]
			if v := strings.TrimSuffix(rest[1], "%"); v != "off" {
				n, err := strconv.Atoi(v)
				if err != nil || n < 0 {
					return errUsage
				}
				a.Percent = n
			}
		default:
			return errUsage
		}
		var bs funnel.Budgets
		if err := be.call(funnel.OpSetBudget, a, &bs); err != nil {
			return err
		}
		for _, w := range funnel.BudgetWindows {
			budget, usage := "no budget", "usage not known"
			if n := bs.Budget[w]; n > 0 {
				budget = fmt.Sprintf("budget %d %%", n)
			}
			if u, ok := bs.Usage[w]; ok {
				usage = fmt.Sprintf("usage %.0f %%", u.Percent)
				if !u.Reset.IsZero() {
					usage += ", starts again at " + u.Reset.Format(time.RFC3339)
				}
			}
			fmt.Fprintf(out, "%-4s %-13s %s\n", w, budget, usage)
		}
		if c := bs.Cost; c.Limit > 0 {
			fmt.Fprintf(out, "%-4s budget $%.2f, spent $%.2f, left $%.2f\n", funnel.BudgetCost, c.Limit, c.Spent, c.Left)
		} else {
			fmt.Fprintf(out, "%-4s no budget, spent $%.2f\n", funnel.BudgetCost, c.Spent)
		}
		if bs.Spend.Total.Requests > 0 {
			fmt.Fprintf(out, "\n%-28s %9s %10s %10s %10s %10s %9s\n", "TOKENS", "REQUESTS", "INPUT", "CACHE-READ",
				"CACHE-WRITE", "OUTPUT", "COST")
			row := func(name string, v funnel.Spent) {
				fmt.Fprintf(out, "%-28s %9d %10d %10d %10d %10d %9s\n", name, v.Requests, v.Input, v.CacheRead,
					v.CacheWrite+v.CacheWrite1h, v.Output, fmt.Sprintf("$%.2f", v.Cost))
			}
			row("project", bs.Spend.Total)
			for _, group := range []map[string]funnel.Spent{bs.Spend.Roles, bs.Spend.Models, bs.Spend.Tasks} {
				names := make([]string, 0, len(group))
				for k := range group {
					names = append(names, k)
				}
				sort.Strings(names)
				for _, k := range names {
					row("  "+k, group[k])
				}
			}
		}
		if len(bs.Spend.Unpriced) > 0 {
			fmt.Fprintln(out, "no price in the table (counted at the highest price): "+strings.Join(bs.Spend.Unpriced, ", "))
		}
		if b := bs.Stopped; b != nil {
			fmt.Fprintln(out, "the agents are stopped: "+b.Text(time.Now()))
		}
		if bs.Note != "" {
			fmt.Fprintln(out, bs.Note)
		}
		return nil
	case "sessions":
		// sessions [TASK]: the sessions of the project with their roles and their tasks.
		if len(rest) > 1 {
			return errUsage
		}
		a := funnel.Args{}
		if len(rest) == 1 {
			a.Task = rest[0]
		}
		var sl funnel.SessionList
		if err := be.call(funnel.OpSessions, a, &sl); err != nil {
			return err
		}
		for _, r := range sl.Sessions {
			state := "ended"
			switch {
			case r.Running && r.WaitsForLimit:
				state = "waits"
			case r.Running:
				state = "runs"
			}
			fmt.Fprintf(out, "%-12s %-6s %s  %s\n", r.Role, state, r.ID, strings.Join(r.Tasks, " "))
		}
		if l := sl.ModelLimit; l != nil {
			fmt.Fprintf(out, "the model requests are refused until %s (%s): the sessions wait and continue by themselves\n",
				l.Until.Format(time.RFC3339), l.Reason)
		}
		return nil
	case "model":
		// model: the models of the roles. model ROLE MODEL: set one (a session uses it from its next start).
		if len(rest) != 0 && len(rest) != 2 {
			return errUsage
		}
		a := funnel.Args{}
		if len(rest) == 2 {
			a.Role, a.Model = rest[0], rest[1]
		}
		var ms funnel.Models
		if err := be.call(funnel.OpSetModel, a, &ms); err != nil {
			return err
		}
		for _, r := range funnel.SessionRoles {
			m := ms.Models[r]
			if m == "" {
				m = "default"
			}
			fmt.Fprintf(out, "%-12s %s\n", r, m)
		}
		if ms.Note != "" {
			fmt.Fprintln(out, ms.Note)
		}
		return nil
	case "push":
		// push: what happiest tells the user by itself. push EVENT MODE: set the mode of an event.
		if len(rest) != 0 && len(rest) != 2 {
			return errUsage
		}
		a := funnel.Args{}
		if len(rest) == 2 {
			a.Event, a.Mode = rest[0], rest[1]
		}
		var ps funnel.Pushes
		if err := be.call(funnel.OpSetPush, a, &ps); err != nil {
			return err
		}
		for _, e := range funnel.PushEvents {
			fmt.Fprintf(out, "%-10s %-8s %s (modes: %s)\n", e.Name, ps.Push[e.Name], e.Text, strings.Join(e.Modes, ", "))
		}
		if ps.Note != "" {
			fmt.Fprintln(out, ps.Note)
		}
		return nil
	case "create":
		return createCmd(be, rest, p)
	case "update":
		if len(rest) < 2 {
			return errUsage
		}
		fields := map[string]string{}
		for _, kv := range rest[1:] {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				return fmt.Errorf("%w: %q is not KEY=VALUE", errUsage, kv)
			}
			fields[k] = v
		}
		if err := be.call(funnel.OpUpdateItem, funnel.Args{ID: rest[0], Fields: fields}, nil); err != nil {
			return err
		}
		fmt.Fprintln(out, "changed", rest[0])
		return nil
	case "list":
		f := flag.NewFlagSet("list", flag.ContinueOnError)
		var a funnel.Args
		f.StringVar(&a.Type, "type", "", "")
		f.StringVar(&a.State, "state", "", "")
		f.StringVar(&a.Release, "release", "", "")
		f.StringVar(&a.Role, "role", "", "")
		f.StringVar(&a.Kind, "kind", "", "")
		if err := parse(f, rest, 0); err != nil {
			return err
		}
		var items funnel.Items
		if err := be.call(funnel.OpListItems, a, &items); err != nil {
			return err
		}
		return p.items(items)
	case "show":
		if len(rest) != 1 {
			return errUsage
		}
		var v json.RawMessage
		if err := be.call(funnel.OpGetItem, funnel.Args{ID: rest[0]}, &v); err != nil {
			return err
		}
		return p.raw(v)
	case "mark-ready":
		f := flag.NewFlagSet("mark-ready", flag.ContinueOnError)
		var adrs multi
		f.Var(&adrs, "adr", "")
		if err := parse(f, rest, 1); err != nil {
			return err
		}
		status := map[string]string{}
		for _, a := range adrs {
			k, v, ok := strings.Cut(a, "=")
			if !ok {
				return fmt.Errorf("%w: --adr %q is not ADR-N=STATUS", errUsage, a)
			}
			status[k] = v
		}
		if err := be.call(funnel.OpMarkReady, funnel.Args{ID: f.Arg(0), ADRs: status}, nil); err != nil {
			return err
		}
		fmt.Fprintln(out, f.Arg(0), "is ready")
		return nil
	case "inbox":
		f := flag.NewFlagSet("inbox", flag.ContinueOnError)
		limit := f.Int("limit", 0, "")
		if err := parse(f, rest, 0); err != nil {
			return err
		}
		var in funnel.Inbox
		if err := be.call(funnel.OpInbox, funnel.Args{Limit: *limit}, &in); err != nil {
			return err
		}
		return p.inbox(in)
	case "answer":
		answers, err := answerPairs(rest)
		if err != nil {
			return err
		}
		var res funnel.Answered
		if err := be.call(funnel.OpAnswer, funnel.Args{Answers: answers}, &res); err != nil {
			return err
		}
		return p.answered(res)
	case "complete", "cancel":
		if len(rest) != 2 {
			return errUsage
		}
		var err error
		switch cmd {
		case "complete":
			var done funnel.Completed
			err = be.call(funnel.OpComplete, funnel.Args{ID: rest[0], Result: rest[1]}, &done)
			if n := done.NextRelease; err == nil && n != nil {
				defer fmt.Fprintf(out, "next: happiest-funnel update %s state=active (%s)\n", n.ID, n.Name)
			}
		case "cancel":
			err = be.call(funnel.OpCancel, funnel.Args{ID: rest[0], Reason: rest[1]}, nil)
		}
		if err != nil {
			return err
		}
		fmt.Fprintln(out, cmd, rest[0], "done")
		return nil
	case "ticket":
		// A ticket for a session of a worker role (question 80), as the dispatcher gets one: for a test, or for a
		// session that the user starts by hand with HAPPIEST_FUNNEL_TICKET.
		if len(rest) != 1 {
			return errUsage
		}
		var tk map[string]string
		if err := be.call(funnel.OpTicket, funnel.Args{Role: rest[0]}, &tk); err != nil {
			return err
		}
		fmt.Fprintln(out, tk["ticket"])
		return nil
	case "roadmap":
		var rm []funnel.ReleaseView
		if err := be.call(funnel.OpRoadmap, funnel.Args{}, &rm); err != nil {
			return err
		}
		return p.roadmap(rm)
	}
	return fmt.Errorf("%w: unknown command %q", errUsage, cmd)
}

// serve runs the service until SIGTERM or SIGINT.
func serve(state, localDefault string, rest []string) error {
	f := flag.NewFlagSet("serve", flag.ContinueOnError)
	sessionSocket := f.String("session-socket", "/run/happiest/funnel.sock", "")
	localSocket := f.String("local-socket", localDefault, "")
	sweep := f.Duration("sweep", 30*time.Second, "")
	if err := parse(f, rest, 0); err != nil {
		return err
	}
	lock, err := funnelsrv.Lock(state)
	if err != nil {
		return err
	}
	defer lock.Close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("component", "happiest-funnel")
	srv := &funnelsrv.Server{Svc: funnel.New(state, nil), Log: log, SweepEvery: *sweep}
	return srv.Run(ctx, *sessionSocket, *localSocket)
}

// parse parses the flags of a command, also flags after the arguments, and checks the number of arguments.
func parse(f *flag.FlagSet, args []string, nargs int) error {
	f.SetOutput(io.Discard)
	var pos []string
	for {
		if err := f.Parse(args); err != nil {
			return fmt.Errorf("%w: %s: %v", errUsage, f.Name(), err)
		}
		args = f.Args()
		if len(args) == 0 {
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	if len(pos) != nargs {
		return fmt.Errorf("%w: %s needs %d arguments", errUsage, f.Name(), nargs)
	}
	return f.Parse(pos)
}

func configCmd(be backend, rest []string, out io.Writer) error {
	switch {
	case len(rest) >= 1 && len(rest) <= 2 && rest[0] == "get":
		key := ""
		if len(rest) == 2 {
			key = rest[1]
		}
		var v struct {
			Value string `json:"value"`
		}
		if err := be.call(funnel.OpConfigGet, funnel.Args{Key: key}, &v); err != nil {
			return err
		}
		fmt.Fprintln(out, v.Value)
		return nil
	case len(rest) == 3 && rest[0] == "set":
		if err := be.call(funnel.OpConfigSet, funnel.Args{Key: rest[1], Value: funnel.Text(rest[2])}, nil); err != nil {
			return err
		}
		fmt.Fprintln(out, "set", rest[1])
		return nil
	}
	return errUsage
}

// createArgs is the argument of create_item ("adrs" is a list there).
type createArgs struct {
	Type       string   `json:"type"`
	Title      string   `json:"title,omitempty"`
	Body       string   `json:"body,omitempty"`
	Kind       string   `json:"kind,omitempty"`
	Role       string   `json:"role,omitempty"`
	Release    string   `json:"release,omitempty"`
	Priority   int      `json:"priority,omitempty"`
	Severity   string   `json:"severity,omitempty"`
	Parent     string   `json:"parent,omitempty"`
	DependsOn  []string `json:"depends_on,omitempty"`
	Acceptance []string `json:"acceptance,omitempty"`
	ADRs       []string `json:"adrs,omitempty"`
	Checks     []string `json:"checks,omitempty"`
	Aliases    []string `json:"aliases,omitempty"`
	Base       string   `json:"base,omitempty"`
	Target     string   `json:"target,omitempty"`
	Name       string   `json:"name,omitempty"`
	Order      int      `json:"order,omitempty"`
	RelBranch  string   `json:"release_branch,omitempty"`
}

func createCmd(be backend, rest []string, p printer) error {
	if len(rest) == 0 {
		return errUsage
	}
	switch rest[0] {
	case "task":
		f := flag.NewFlagSet("create task", flag.ContinueOnError)
		s := createArgs{Type: funnel.TypeTask}
		var acc, deps, adrs, checks, aliases multi
		f.StringVar(&s.Title, "title", "", "")
		f.StringVar(&s.Body, "body", "", "")
		f.StringVar(&s.Kind, "kind", "", "")
		f.StringVar(&s.Role, "role", "", "")
		f.StringVar(&s.Release, "release", "", "")
		f.IntVar(&s.Priority, "priority", 0, "")
		f.StringVar(&s.Severity, "severity", "", "")
		f.StringVar(&s.Parent, "parent", "", "")
		f.StringVar(&s.Base, "base", "", "")
		f.StringVar(&s.Target, "target", "", "")
		f.Var(&acc, "accept", "")
		f.Var(&deps, "depends", "")
		f.Var(&adrs, "adr", "")
		f.Var(&checks, "check", "")
		f.Var(&aliases, "alias", "")
		if err := parse(f, rest[1:], 0); err != nil {
			return err
		}
		s.Acceptance, s.DependsOn, s.ADRs, s.Checks, s.Aliases = acc, deps, adrs, checks, aliases
		var task funnel.Task
		if err := be.call(funnel.OpCreateItem, s, &task); err != nil {
			return err
		}
		return p.made(task.ID, task)
	case "release":
		f := flag.NewFlagSet("create release", flag.ContinueOnError)
		s := createArgs{Type: funnel.TypeRelease}
		var aliases multi
		f.StringVar(&s.Name, "name", "", "")
		f.IntVar(&s.Order, "order", 0, "")
		f.StringVar(&s.Target, "target", "", "")
		f.StringVar(&s.RelBranch, "release-branch", "", "")
		f.StringVar(&s.Body, "body", "", "")
		f.Var(&aliases, "alias", "")
		if err := parse(f, rest[1:], 0); err != nil {
			return err
		}
		s.Aliases = aliases
		var r funnel.Release
		if err := be.call(funnel.OpCreateItem, s, &r); err != nil {
			return err
		}
		return p.made(r.ID, r)
	}
	return fmt.Errorf("%w: create task|release", errUsage)
}

type printer struct {
	out  io.Writer
	json bool
}

func (p printer) raw(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintln(p.out, string(b))
	return nil
}

func (p printer) made(id string, v any) error {
	if p.json {
		return p.raw(v)
	}
	fmt.Fprintln(p.out, "made", id)
	return nil
}

func (p printer) items(items funnel.Items) error {
	if p.json {
		return p.raw(items)
	}
	w := tabwriter.NewWriter(p.out, 0, 4, 2, ' ', 0)
	for _, r := range items.Releases {
		fmt.Fprintf(w, "%s\trelease\t%s\t%s\torder %d, target %s\n", r.ID, r.State, r.Name, r.Order, r.Target)
	}
	for _, t := range items.Tasks {
		title := t.Title
		if len(t.WaitsFor) > 0 {
			title += " (waits for " + strings.Join(t.WaitsFor, ", ") + ")"
		}
		fmt.Fprintf(w, "%s\t%s/%s\t%s\t%s\t%s\n", t.ID, t.Kind, t.Role, t.State, t.Release, title)
	}
	for _, q := range items.Questions {
		fmt.Fprintf(w, "%s\tquestion\t%s\t%s\t%s\n", q.ID, q.State, q.Item, q.Text)
	}
	return w.Flush()
}

// answerPairs reads ID TEXT pairs: #N is option N, # is the recommendation, other text is the answer.
func answerPairs(rest []string) ([]funnel.AnswerSpec, error) {
	if len(rest) == 0 || len(rest)%2 != 0 {
		return nil, fmt.Errorf("%w: answer needs ID TEXT pairs", errUsage)
	}
	var out []funnel.AnswerSpec
	for i := 0; i < len(rest); i += 2 {
		a := funnel.AnswerSpec{ID: rest[i]}
		text := strings.TrimSpace(rest[i+1])
		switch {
		case text == "#":
			a.Recommended = true
		case strings.HasPrefix(text, "#"):
			n, err := strconv.Atoi(text[1:])
			if err != nil || n < 1 {
				return nil, fmt.Errorf("%w: %q is not #N (an option) or # (the recommendation)", errUsage, text)
			}
			a.Option = n
		default:
			a.Text = text
		}
		out = append(out, a)
	}
	return out, nil
}

func (p printer) answered(res funnel.Answered) error {
	if p.json {
		return p.raw(res)
	}
	var failed int
	for _, r := range res.Results {
		if !r.OK {
			failed++
			fmt.Fprintf(p.out, "%s: not recorded: %s\n", r.ID, r.Error)
			continue
		}
		var effect []string
		if r.Ready != "" {
			effect = append(effect, r.Ready+" is ready")
		}
		if r.Flagged != "" {
			effect = append(effect, r.Flagged+" is flagged for the verifier (against the guess)")
		}
		if r.Finding != "" {
			effect = append(effect, "finding "+r.Finding)
		}
		line := fmt.Sprintf("%s: %s", r.ID, r.Answer)
		if len(effect) > 0 {
			line += " (" + strings.Join(effect, "; ") + ")"
		}
		fmt.Fprintln(p.out, line)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d answers not recorded", failed, len(res.Results))
	}
	return nil
}

func (p printer) inbox(in funnel.Inbox) error {
	if p.json {
		return p.raw(in)
	}
	section := func(title string, n int) {
		if n > 0 {
			fmt.Fprintf(p.out, "\n%s (%d)\n", title, n)
		}
	}
	section("Questions", in.Open)
	for _, q := range in.Questions {
		block := ""
		if q.Blocking {
			block = " [blocking]"
		}
		about := q.AskedRole
		if q.Item != "" {
			about = q.Item
			if title := in.Titles[q.Item]; title != "" {
				about += " " + title
			}
		}
		fmt.Fprintf(p.out, "  %s%s (%s): %s\n", q.ID, block, about, q.Text)
		for i, o := range q.Options {
			mark := ""
			if strings.EqualFold(strings.TrimSpace(o), strings.TrimSpace(q.Guess)) {
				mark = " *"
			}
			fmt.Fprintf(p.out, "    %d) %s%s\n", i+1, o, mark)
		}
		if !slices.ContainsFunc(q.Options, func(o string) bool { return strings.EqualFold(strings.TrimSpace(o), strings.TrimSpace(q.Guess)) }) {
			fmt.Fprintf(p.out, "    recommendation: %s\n", q.Guess)
		}
	}
	if in.More > 0 {
		word := "questions"
		if in.More == 1 {
			word = "question"
		}
		fmt.Fprintf(p.out, "  … %d more %s\n", in.More, word)
	}
	section("Proposals", len(in.Proposals))
	for _, q := range in.Proposals {
		fmt.Fprintf(p.out, "  %s (%s): %s  (answer accept or reject)\n", q.ID, q.AskedBy, q.Text)
	}
	section("Amendments", len(in.Amendments))
	for _, t := range in.Amendments {
		fmt.Fprintf(p.out, "  %s: %s\n", t.ID, t.Title)
	}
	section("Your tasks", len(in.HumanTasks))
	for _, t := range in.HumanTasks {
		fmt.Fprintf(p.out, "  %s [%s]: %s\n", t.ID, t.State, t.Title)
	}
	section("Answers against the guess of the agent", len(in.Flagged))
	for _, t := range in.Flagged {
		fmt.Fprintf(p.out, "  %s [%s]: %s (%s)\n", t.ID, t.State, t.Title, strings.Join(t.GuessContradict, ", "))
	}
	if in.Open+len(in.Proposals)+len(in.Amendments)+len(in.HumanTasks)+len(in.Flagged) == 0 {
		fmt.Fprintln(p.out, "nothing for you")
	}
	return nil
}

func (p printer) roadmap(rm []funnel.ReleaseView) error {
	if p.json {
		return p.raw(rm)
	}
	for _, v := range rm {
		name := v.Release.Name
		if v.Release.ID != "" {
			name = fmt.Sprintf("%s %s [%s]", v.Release.ID, v.Release.Name, v.Release.State)
		}
		states := make([]string, 0, len(v.Tasks))
		for st, n := range v.Tasks {
			states = append(states, fmt.Sprintf("%s %d", st, n))
		}
		sort.Strings(states)
		fmt.Fprintf(p.out, "%s: %s\n", name, strings.Join(states, ", "))
		if len(v.OpenBlocking) > 0 {
			fmt.Fprintf(p.out, "  open blocking questions: %s\n", strings.Join(v.OpenBlocking, ", "))
		}
		if len(v.HumanTasks) > 0 {
			fmt.Fprintf(p.out, "  your tasks: %s\n", strings.Join(v.HumanTasks, ", "))
		}
		if len(v.DoneProblems) > 0 {
			fmt.Fprintf(p.out, "  not done: %s\n", strings.Join(v.DoneProblems, "; "))
		}
	}
	return nil
}
