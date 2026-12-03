// happiest-workspace makes and lists the workspaces of the user (plan 02, "Workspaces"; ADR-0015). It runs in the
// terminal of the daemon pod (the Happier app: machine terminal), with the service account of the daemon.
//
//	happiest-workspace new NAME [--size 20Gi]   make the workspace; the daemon pod restarts
//	happiest-workspace list
//
// Environment (from the manifest): HAPPIEST_USER, HAPPIEST_NAMESPACE, HAPPIEST_WORKSPACE_STORAGE_CLASS,
// HAPPIEST_WORKSPACE_SIZE (default size), HAPPIEST_WORKSPACES_PATH (default /workspaces), HAPPIEST_NIX_DEPLOYMENT
// (the Nix builder; empty: none), HAPPIEST_SYNC (1: the container sync mounts the workspaces too).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/scm2342/happiest/internal/kube"
	"github.com/scm2342/happiest/internal/workspace"
)

const usageText = `usage:
  happiest-workspace new NAME [--size SIZE]   make the workspace /workspaces/NAME (one volume); the daemon pod restarts
  happiest-workspace list                     show the workspaces`

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usageText)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if err := run(ctx, os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "happiest-workspace:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cmd string, args []string) error {
	user := os.Getenv("HAPPIEST_USER")
	if user == "" {
		return errors.New("HAPPIEST_USER is not set: run this command in the terminal of the daemon pod")
	}
	ns := os.Getenv("HAPPIEST_NAMESPACE")
	api, err := kube.InCluster()
	if err != nil {
		return err
	}
	if ns == "" {
		if ns, err = kube.Namespace(); err != nil {
			return err
		}
	}
	m := &workspace.Manager{API: api, Namespace: ns, User: user,
		StorageClass:     env("HAPPIEST_WORKSPACE_STORAGE_CLASS", "happiest-retain"),
		Root:             env("HAPPIEST_WORKSPACES_PATH", "/workspaces"),
		DaemonDeployment: "happier-daemon-" + user,
		NixDeployment:    os.Getenv("HAPPIEST_NIX_DEPLOYMENT"),
		SyncContainer:    os.Getenv("HAPPIEST_SYNC") == "1"}

	switch cmd {
	case "list":
		ws, err := m.List(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tSIZE\tSTATE\tMOUNTED")
		for _, w := range ws {
			_, err := os.Stat(m.Root + "/" + w.Name)
			fmt.Fprintf(tw, "%s\t%s\t%s\t%v\n", w.Name, w.Size, w.Phase, err == nil)
		}
		return tw.Flush()
	case "new":
		fs := flag.NewFlagSet("new", flag.ContinueOnError)
		size := fs.String("size", env("HAPPIEST_WORKSPACE_SIZE", "20Gi"), "the size of the volume")
		var name string
		if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
			name, args = args[0], args[1:]
		}
		if err := fs.Parse(args); err != nil {
			return err
		}
		if name == "" && fs.NArg() == 1 {
			name = fs.Arg(0)
		} else if name == "" || fs.NArg() > 0 {
			return errors.New("give one NAME\n" + usageText)
		}
		fmt.Printf("Make the workspace %s (%s) ...\n", name, *size)
		if err := m.New(ctx, name, *size); err != nil {
			return err
		}
		fmt.Printf(`Done. Kubernetes now replaces the daemon pod: this terminal ends in some seconds, and the Happier app
shows the machine as offline for about a minute. Then start sessions in %s/%s.
Running sessions continue (resume).
`, m.Root, name)
		time.Sleep(time.Second)
		return nil
	default:
		return errors.New(usageText)
	}
}
