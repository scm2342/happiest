// happiest-funnel is the work funnel of happiest (plan 06, ADR-0016). In step F1 it is the command of the user in the
// terminal of the daemon pod; it works on the state directory directly. The service for the sessions (the sockets,
// the MCP server, the hooks) comes in step F2 and uses the same operations.
//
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
// (the project when --project is not given), HAPPIEST_USER (the user, default the owner of the project).
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/scm2342/happiest/internal/funnel"
)

const usageText = `usage: happiest-funnel [--state DIR] [--project P] [--json] COMMAND …
  init PROJECT [--owner USER]          make a project (its state repository)
  config get [KEY]                     show the configuration, or one key (dotted, for example roles.verifier)
  config set KEY VALUE                 change one key (VALUE is JSON, or a string)
  create task --title T [options]      make a task in the state draft (create task -h: the options)
  create release --name N [options]    make a release in the state planned
  update ID KEY=VALUE…                 change fields of a task or a release (state=active activates a release)
  list [--type T] [--state S] [--release R] [--role R] [--kind K]
  show ID                              show one item
  mark-ready ID [--adr ADR-N=STATUS]…  draft -> ready, if the Definition of Ready passes
  inbox                                the open questions, proposals, amendments, tasks of the role human
  answer ID TEXT                       answer a question (accept or reject for a proposal)
  complete ID RESULT                   complete a task of the role human (a release task: RESULT is the tag)
  cancel ID REASON                     cancel a task in draft, ready or blocked
  roadmap                              the releases in order, then the backlog`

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

func run(args []string, out io.Writer) error {
	g := flag.NewFlagSet("happiest-funnel", flag.ContinueOnError)
	g.SetOutput(io.Discard)
	state := g.String("state", env("HAPPIEST_FUNNEL_STATE", "/var/lib/happiest-funnel"), "")
	project := g.String("project", os.Getenv("HAPPIEST_FUNNEL_PROJECT"), "")
	asJSON := g.Bool("json", false, "")
	if err := g.Parse(args); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	rest := g.Args()
	if len(rest) == 0 {
		return errUsage
	}
	svc := funnel.New(*state, nil)
	c := funnel.Caller{User: os.Getenv("HAPPIEST_USER"), Session: "terminal", Role: funnel.RoleHuman, Project: *project}
	cmd, rest := rest[0], rest[1:]
	if cmd != "init" && c.Project == "" {
		return errors.New("no project: give --project or HAPPIEST_FUNNEL_PROJECT")
	}
	if c.User == "" {
		c.User = "user"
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
		if err := svc.Init(c, f.Arg(0), *owner); err != nil {
			return err
		}
		fmt.Fprintf(out, "project %s made in %s\n", f.Arg(0), *state)
		return nil
	case "config":
		return configCmd(svc, c, rest, out)
	case "create":
		return createCmd(svc, c, rest, p)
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
		if _, err := svc.UpdateItem(c, rest[0], fields); err != nil {
			return err
		}
		fmt.Fprintln(out, "changed", rest[0])
		return nil
	case "list":
		f := flag.NewFlagSet("list", flag.ContinueOnError)
		var flt funnel.Filter
		f.StringVar(&flt.Type, "type", "", "")
		f.StringVar(&flt.State, "state", "", "")
		f.StringVar(&flt.Release, "release", "", "")
		f.StringVar(&flt.Role, "role", "", "")
		f.StringVar(&flt.Kind, "kind", "", "")
		if err := parse(f, rest, 0); err != nil {
			return err
		}
		items, err := svc.ListItems(c, flt)
		if err != nil {
			return err
		}
		return p.items(items)
	case "show":
		if len(rest) != 1 {
			return errUsage
		}
		v, err := svc.GetItem(c, rest[0])
		if err != nil {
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
		if err := svc.MarkReady(c, f.Arg(0), status); err != nil {
			return err
		}
		fmt.Fprintln(out, f.Arg(0), "is ready")
		return nil
	case "inbox":
		in, err := svc.Inbox(c)
		if err != nil {
			return err
		}
		return p.inbox(in)
	case "answer", "complete", "cancel":
		if len(rest) != 2 {
			return errUsage
		}
		var err error
		switch cmd {
		case "answer":
			err = svc.Answer(c, rest[0], rest[1])
		case "complete":
			err = svc.Complete(c, rest[0], rest[1])
		case "cancel":
			err = svc.Cancel(c, rest[0], rest[1])
		}
		if err != nil {
			return err
		}
		fmt.Fprintln(out, cmd, rest[0], "done")
		return nil
	case "roadmap":
		rm, err := svc.Roadmap(c)
		if err != nil {
			return err
		}
		return p.roadmap(rm)
	}
	return fmt.Errorf("%w: unknown command %q", errUsage, cmd)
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

func configCmd(svc *funnel.Service, c funnel.Caller, rest []string, out io.Writer) error {
	switch {
	case len(rest) >= 1 && len(rest) <= 2 && rest[0] == "get":
		key := ""
		if len(rest) == 2 {
			key = rest[1]
		}
		v, err := svc.ConfigGet(c, key)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, v)
		return nil
	case len(rest) == 3 && rest[0] == "set":
		if err := svc.ConfigSet(c, rest[1], rest[2]); err != nil {
			return err
		}
		fmt.Fprintln(out, "set", rest[1])
		return nil
	}
	return errUsage
}

func createCmd(svc *funnel.Service, c funnel.Caller, rest []string, p printer) error {
	if len(rest) == 0 {
		return errUsage
	}
	switch rest[0] {
	case "task":
		f := flag.NewFlagSet("create task", flag.ContinueOnError)
		var s funnel.TaskSpec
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
		task, err := svc.CreateTask(c, s)
		if err != nil {
			return err
		}
		return p.made(task.ID, task)
	case "release":
		f := flag.NewFlagSet("create release", flag.ContinueOnError)
		var s funnel.ReleaseSpec
		var aliases multi
		f.StringVar(&s.Name, "name", "", "")
		f.IntVar(&s.Order, "order", 0, "")
		f.StringVar(&s.Target, "target", "", "")
		f.StringVar(&s.ReleaseBranch, "release-branch", "", "")
		f.StringVar(&s.Body, "body", "", "")
		f.Var(&aliases, "alias", "")
		if err := parse(f, rest[1:], 0); err != nil {
			return err
		}
		s.Aliases = aliases
		r, err := svc.CreateRelease(c, s)
		if err != nil {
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
		fmt.Fprintf(w, "%s\t%s/%s\t%s\t%s\t%s\n", t.ID, t.Kind, t.Role, t.State, t.Release, t.Title)
	}
	for _, q := range items.Questions {
		fmt.Fprintf(w, "%s\tquestion\t%s\t%s\t%s\n", q.ID, q.State, q.Item, q.Text)
	}
	return w.Flush()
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
	section("Questions", len(in.Questions))
	for _, q := range in.Questions {
		block := ""
		if q.Blocking {
			block = " [blocking]"
		}
		fmt.Fprintf(p.out, "  %s%s (%s, %s): %s\n    options: %s\n    recommendation: %s\n", q.ID, block, q.Item,
			q.AskedRole, q.Text, strings.Join(q.Options, " | "), q.Guess)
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
	if len(in.Questions)+len(in.Proposals)+len(in.Amendments)+len(in.HumanTasks)+len(in.Flagged) == 0 {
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
