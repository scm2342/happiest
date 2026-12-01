// happiest is the command for the user, on a laptop (not in the cluster).
//
//	happiest login claude --user NAME [--namespace happiest] [--claude claude] [--kubectl kubectl] [--no-verify]
//
// It runs `claude setup-token` (the browser login of Anthropic), takes the token from its output without showing
// it, writes the Secret claude-oauth-NAME with kubectl (KUBECONFIG applies), and waits until happiest-proxy has the
// token. Run it again to renew the token (a setup token is valid for one year). ADR-0011, plan 02.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/scm2342/happiest/internal/login"
)

func usage() {
	fmt.Fprintln(os.Stderr, "usage: happiest login claude --user NAME [--namespace happiest] [--claude claude] [--kubectl kubectl] [--no-verify]")
	os.Exit(2)
}

func main() {
	if len(os.Args) < 3 || os.Args[1] != "login" || os.Args[2] != "claude" {
		usage()
	}
	fs := flag.NewFlagSet("happiest login claude", flag.ExitOnError)
	user := fs.String("user", os.Getenv("HAPPIEST_USER"), "the happiest user (the name in happier-daemon-NAME)")
	ns := fs.String("namespace", "happiest", "namespace of happiest")
	claude := fs.String("claude", "claude", "the Claude Code command")
	kubectl := fs.String("kubectl", "kubectl", "the kubectl command")
	noVerify := fs.Bool("no-verify", false, "do not wait for happiest-proxy")
	_ = fs.Parse(os.Args[3:])
	if *user == "" {
		usage()
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	err := login.Claude(ctx, login.Options{User: *user, Namespace: *ns, Claude: *claude, Kubectl: *kubectl,
		Stdin: os.Stdin, Stdout: os.Stdout, Verify: !*noVerify})
	if err != nil {
		fmt.Fprintln(os.Stderr, "happiest:", err)
		os.Exit(1)
	}
}
