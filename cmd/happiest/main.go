// happiest is the command for the user, on a laptop (not in the cluster, not in an agent sandbox). It uses kubectl
// with the current KUBECONFIG. Plan 02, "Onboarding" and "The setup token".
//
//	happiest setup        --user NAME   do each missing step: Happier login of the daemon pod, Claude login,
//	                                    the values of the custom backend; safe to run again
//	happiest status       --user NAME   show each step: done or missing
//	happiest login happier --user NAME  only the Happier login of the daemon pod
//	happiest login claude  --user NAME  only the Claude login (renews the setup token; valid for one year)
//	happiest logout [happier|claude] --user NAME   log out (both without an argument); the data stays
//	happiest remove       --user NAME [--yes]   delete everything of the user, also the data (asks first)
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/scm2342/happiest/internal/login"
	"github.com/scm2342/happiest/internal/onboard"
)

const usageText = `usage:
  happiest setup         --user NAME [flags]   do each missing step (Happier login, Claude login, backend values)
  happiest status        --user NAME [flags]   show each step: done or missing
  happiest login happier --user NAME [flags]   only the Happier login of the daemon pod
  happiest login claude  --user NAME [flags]   only the Claude login (renew the setup token)
  happiest logout [happier|claude] --user NAME   log out (both without an argument); the data stays
  happiest remove        --user NAME [--yes]   delete everything of the user, also the data (asks first)
flags: --namespace happiest --kubectl kubectl --happier happier --claude claude --no-local-approve --no-verify
KUBECONFIG selects the cluster.`

func usage() {
	fmt.Fprintln(os.Stderr, usageText)
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, rest := os.Args[1], os.Args[2:]
	if cmd == "login" {
		if len(rest) < 1 || (rest[0] != "happier" && rest[0] != "claude") {
			usage()
		}
		cmd, rest = "login "+rest[0], rest[1:]
	}
	logoutWhat := "both"
	if cmd == "logout" && len(rest) > 0 && (rest[0] == "happier" || rest[0] == "claude") {
		logoutWhat, rest = rest[0], rest[1:]
	}
	switch cmd {
	case "setup", "status", "login happier", "login claude", "logout", "remove":
	case "-h", "--help", "help":
		fmt.Println(usageText)
		return
	default:
		usage()
	}

	fs := flag.NewFlagSet("happiest "+cmd, flag.ExitOnError)
	fs.Usage = usage
	user := fs.String("user", os.Getenv("HAPPIEST_USER"), "the happiest user (the name in happier-daemon-NAME)")
	ns := fs.String("namespace", "happiest", "namespace of happiest")
	kubectl := fs.String("kubectl", "kubectl", "the kubectl command")
	happier := fs.String("happier", "happier", "the Happier CLI of this laptop (for the approval of the login)")
	noLocal := fs.Bool("no-local-approve", false, "do not approve with the Happier login of this laptop; use the link")
	claude := fs.String("claude", "claude", "the Claude Code command")
	noVerify := fs.Bool("no-verify", false, "login claude: do not wait for happiest-proxy")
	yes := fs.Bool("yes", false, "remove: do not ask")
	_ = fs.Parse(rest)
	if *user == "" || fs.NArg() > 0 {
		usage()
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	claudeLogin := func(ctx context.Context) error {
		return login.Claude(ctx, login.Options{User: *user, Namespace: *ns, Claude: *claude, Kubectl: *kubectl,
			Stdin: os.Stdin, Stdout: os.Stdout, Verify: !*noVerify})
	}
	t := &onboard.Tool{User: *user, Namespace: *ns, Kubectl: *kubectl, Happier: *happier, Out: os.Stdout,
		ClaudeLogin: claudeLogin}
	if *noLocal {
		t.Happier = ""
	}

	var err error
	switch cmd {
	case "setup":
		err = t.Setup(ctx)
	case "status":
		var st onboard.Status
		if st, err = t.Status(ctx); err == nil {
			t.Print(st)
			if !st.Done() {
				os.Exit(1)
			}
		}
	case "login happier":
		var st onboard.Status
		if st, err = t.Status(ctx); err == nil {
			if st.Happier.LoggedIn {
				fmt.Printf("the daemon pod is already logged in to Happier (account %s)\n", st.Happier.Account)
				return
			}
			err = t.LoginHappier(ctx)
		}
	case "login claude":
		err = claudeLogin(ctx)
	case "logout":
		if logoutWhat != "happier" {
			err = t.LogoutClaude(ctx)
		}
		if err == nil && logoutWhat != "claude" {
			err = t.LogoutHappier(ctx)
		}
	case "remove":
		err = t.Remove(ctx, *yes, os.Stdin)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "happiest:", err)
		os.Exit(1)
	}
}
