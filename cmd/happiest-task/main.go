// happiest-task does the git steps of a task of the work funnel in a session pod (plan 06, "Code"; step F6). The
// answer of next_item names the exact commands (setup, integrate, cleanup); an agent runs them as they are.
//
//	happiest-task worktree [--from REF] [--commit C] PATH BRANCH BASE   the worktree of a task (review: --commit)
//	happiest-task checkout [--from REF] PATH COMMIT                      a detached worktree for a check
//	happiest-task integrate [--from REF] [--method M] PATH TARGET COMMIT MESSAGE
//	happiest-task push PATH TARGET                                       the commit of a check is on the remote
//	happiest-task publish REPO COMMIT BRANCH                             an approved release onto its release branch
//	happiest-task remove PATH                                            delete a worktree (the branch stays)
//
// Exit codes: 0 done, 1 an error, 2 a usage error, 3 a conflict at the integration (the target did not change).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/scm2342/happiest/internal/gittask"
)

const usage = `usage:
  happiest-task worktree [--from REF] [--commit C] PATH BRANCH BASE
  happiest-task checkout [--from REF] PATH COMMIT
  happiest-task integrate [--from REF] [--method rebase|merge] PATH TARGET COMMIT MESSAGE
  happiest-task push PATH TARGET
  happiest-task publish REPO COMMIT BRANCH
  happiest-task remove PATH`

var errUsage = errors.New("usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	err := dispatch(ctx, args, stdout)
	var ce *gittask.ConflictError
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		fmt.Fprintln(stderr, "happiest-task:", err)
		fmt.Fprintln(stderr, usage)
		return 2
	case errors.As(err, &ce):
		fmt.Fprintf(stderr, "happiest-task: %v. The target did not change. Call integration_failed with the reason "+
			"%q.\n", err, err.Error())
		return 3
	default:
		fmt.Fprintln(stderr, "happiest-task:", err)
		return 1
	}
}

func dispatch(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(io.Discard)
	from := f.String("from", "", "")
	commit := f.String("commit", "", "")
	method := f.String("method", "rebase", "")
	if err := f.Parse(args[1:]); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	a := f.Args()
	switch args[0] {
	case "worktree":
		if len(a) != 3 {
			return fmt.Errorf("%w: worktree needs PATH BRANCH BASE", errUsage)
		}
		st, err := gittask.Worktree(ctx, gittask.WorktreeSpec{Path: a[0], Branch: a[1], Base: a[2], From: *from,
			Commit: *commit})
		if err != nil {
			return err
		}
		fmt.Fprint(stdout, st)
		fmt.Fprintf(stdout, "next: cd %s && happiest-env-load\n", a[0])
	case "checkout":
		if len(a) != 2 {
			return fmt.Errorf("%w: checkout needs PATH COMMIT", errUsage)
		}
		c, err := gittask.Checkout(ctx, gittask.CheckoutSpec{Path: a[0], Commit: a[1], From: *from})
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "checked out %s in %s\ncommit %s\n", a[1], a[0], c)
	case "integrate":
		if len(a) != 4 {
			return fmt.Errorf("%w: integrate needs PATH TARGET COMMIT MESSAGE", errUsage)
		}
		c, err := gittask.Integrate(ctx, gittask.IntegrateSpec{Path: a[0], Target: a[1], Commit: a[2], Message: a[3],
			From: *from, Method: *method})
		if err != nil {
			return err
		}
		// The line with the commit is the last one: the session gives it to the tool integrated.
		fmt.Fprint(stdout, gittask.PushTarget(ctx, a[0], a[1]))
		fmt.Fprintf(stdout, "integrated onto %s\ncommit %s\n", a[1], c)
	case "push":
		if len(a) != 2 {
			return fmt.Errorf("%w: push needs PATH TARGET", errUsage)
		}
		c, remote, err := gittask.Push(ctx, a[0], a[1])
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "commit %s\nremote %s\n", c, remote)
	case "publish":
		if len(a) != 3 {
			return fmt.Errorf("%w: publish needs REPO COMMIT BRANCH", errUsage)
		}
		st, err := gittask.Publish(ctx, a[0], a[1], a[2])
		if err != nil {
			return err
		}
		fmt.Fprint(stdout, st)
	case "remove":
		if len(a) != 1 {
			return fmt.Errorf("%w: remove needs PATH", errUsage)
		}
		if err := gittask.Remove(ctx, a[0]); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "removed %s\n", a[0])
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
	}
	return nil
}
