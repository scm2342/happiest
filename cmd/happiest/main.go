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
//	happiest mirror-claude-config --user NAME [--from ~/.claude]   the skills, agents, commands and CLAUDE.md of
//	                                    this laptop into the sessions of the user (plan 02, "Claude configuration")
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/scm2342/happiest/internal/claudeconfig"
	"github.com/scm2342/happiest/internal/login"
	"github.com/scm2342/happiest/internal/onboard"
)

const usageText = `usage:
  happiest setup         [--user NAME] [flags]   do each missing step (Happier login, Claude login, backend values)
  happiest status        [--user NAME] [flags]   show each step: done or missing
  happiest login happier --user NAME [flags]   only the Happier login of the daemon pod
  happiest login claude  --user NAME [flags]   only the Claude login (renew the setup token)
  happiest logout [happier|claude] --user NAME   log out (both without an argument); the data stays
  happiest remove        --user NAME [--yes]   delete everything of the user, also the data (asks first)
  happiest mirror-claude-config --user NAME [--from DIR]   skills, agents, commands, output styles, CLAUDE.md of
                         DIR (default ~/.claude) into the sessions of the user; not settings.json
flags: --namespace-prefix happiest --kubectl kubectl --happier happier --claude claude --no-local-approve --no-verify
KUBECONFIG selects the cluster. Without --user: the only user of the cluster (status: all users).`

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
	case "setup", "status", "login happier", "login claude", "logout", "remove", "mirror-claude-config":
	case "-h", "--help", "help":
		fmt.Println(usageText)
		return
	default:
		usage()
	}

	fs := flag.NewFlagSet("happiest "+cmd, flag.ExitOnError)
	fs.Usage = usage
	user := fs.String("user", os.Getenv("HAPPIEST_USER"), "the happiest user (the name in happier-daemon-NAME)")
	prefix := fs.String("namespace-prefix", "happiest", "the namespace of a user is PREFIX-USER")
	kubectl := fs.String("kubectl", "kubectl", "the kubectl command")
	happier := fs.String("happier", "happier", "the Happier CLI of this laptop (for the approval of the login)")
	noLocal := fs.Bool("no-local-approve", false, "do not approve with the Happier login of this laptop; use the link")
	claude := fs.String("claude", "claude", "the Claude Code command")
	noVerify := fs.Bool("no-verify", false, "login claude: do not wait for happiest-proxy")
	yes := fs.Bool("yes", false, "remove: do not ask")
	home, _ := os.UserHomeDir()
	from := fs.String("from", filepath.Join(home, ".claude"), "mirror-claude-config: the Claude configuration directory")
	_ = fs.Parse(rest)
	if fs.NArg() > 0 {
		usage()
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// Without --user: the users of the cluster. One user is the default; status shows all. remove needs --user.
	users := []string{*user}
	if *user == "" {
		if cmd == "remove" {
			fmt.Fprintln(os.Stderr, "happiest remove: give --user NAME (remove deletes data; no default)")
			os.Exit(2)
		}
		found, err := onboard.Users(ctx, nil, *kubectl, *prefix)
		switch {
		case err != nil:
			fmt.Fprintln(os.Stderr, "happiest: give --user NAME; cannot list the users:", err)
			os.Exit(1)
		case len(found) == 0:
			fmt.Fprintln(os.Stderr, "happiest: no user (no namespace with the label happiest.dev/user); is KUBECONFIG right?")
			os.Exit(1)
		case len(found) > 1 && cmd != "status":
			fmt.Fprintf(os.Stderr, "happiest: more than one user (%s): give --user NAME\n", strings.Join(found, ", "))
			os.Exit(2)
		}
		users = found
		if len(found) == 1 {
			fmt.Printf("user: %s\n", found[0])
		}
	}
	if cmd == "status" {
		missing := false
		for _, u := range users {
			if len(users) > 1 {
				fmt.Printf("== user %s\n", u)
			}
			t := &onboard.Tool{User: u, Namespace: onboard.Namespace(*prefix, u), Kubectl: *kubectl, Out: os.Stdout}
			st, err := t.Status(ctx)
			if err != nil {
				fmt.Fprintln(os.Stderr, "happiest:", err)
				os.Exit(1)
			}
			t.Print(st)
			missing = missing || !st.Done()
		}
		if missing {
			os.Exit(1)
		}
		return
	}
	*user = users[0]
	ns := onboard.Namespace(*prefix, *user)

	claudeLogin := func(ctx context.Context) error {
		return login.Claude(ctx, login.Options{User: *user, Namespace: ns, Claude: *claude, Kubectl: *kubectl,
			Stdin: os.Stdin, Stdout: os.Stdout, Verify: !*noVerify})
	}
	t := &onboard.Tool{User: *user, Namespace: ns, Kubectl: *kubectl, Happier: *happier, Out: os.Stdout,
		ClaudeLogin: claudeLogin}
	if *noLocal {
		t.Happier = ""
	}

	var err error
	switch cmd {
	case "setup":
		err = t.Setup(ctx)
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
	case "mirror-claude-config":
		err = mirrorClaudeConfig(ctx, *kubectl, ns, *user, *from)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "happiest:", err)
		os.Exit(1)
	}
}

// mirrorClaudeConfig makes the ConfigMap happiest-claude-config of the user from dir (internal/claudeconfig). The next
// session of the user gets the files. A ConfigMap that Nix makes (claudeConfig of lib.mkK3sManifest) replaces it at
// the next deploy.
func mirrorClaudeConfig(ctx context.Context, kubectl, ns, user, dir string) error {
	files, skipped, err := claudeconfig.Collect(dir)
	if err != nil {
		return err
	}
	for _, s := range skipped {
		fmt.Printf("left out (not text): %s\n", s)
	}
	b, err := json.Marshal(claudeconfig.ConfigMap(ns, user, files))
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, kubectl, "apply", "-f", "-")
	cmd.Stdin = bytes.NewReader(b)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("kubectl apply: %w", err)
	}
	fmt.Printf("%d files of %s are in the ConfigMap %s/%s. New sessions get them.\n", len(files), dir,
		ns, claudeconfig.ConfigMapName)
	return nil
}
