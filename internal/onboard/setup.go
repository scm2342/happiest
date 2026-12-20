package onboard

import (
	"context"
	"errors"
	"fmt"
)

// authRequest is the JSON of `happier auth request --json`. It has secrets (claimSecret, pairing); only the fields
// below are read, and the output is never printed.
type authRequest struct {
	PublicKey   string `json:"publicKey"`
	ServerURL   string `json:"serverUrl"`
	ExpiresAtMs int64  `json:"expiresAtMs"`
	Links       struct {
		WebURL    string `json:"webUrl"`
		MobileURL string `json:"mobileUrl"`
	} `json:"links"`
}

// Setup does each step that is missing (plan 02, "Onboarding").
func (t *Tool) Setup(ctx context.Context) error {
	t.defaults()
	st, err := t.Status(ctx)
	if err != nil {
		return err
	}
	if st.Pod.Name == "" || st.Pod.Phase != "Running" {
		t.Print(st)
		return fmt.Errorf("the daemon pod of user %s does not run; add this user to the deployment of happiest first", t.User)
	}

	t.printf("== 1/4 Happier login of the daemon pod\n")
	switch {
	case st.Happier.Err != nil:
		return fmt.Errorf("cannot read the Happier login: %w", st.Happier.Err)
	case st.Happier.LoggedIn:
		t.printf("already done (account %s)\n", orDash(st.Happier.Account))
	default:
		if err := t.LoginHappier(ctx); err != nil {
			return err
		}
	}

	t.printf("\n== 2/4 Claude login (setup token)\n")
	switch {
	case st.Claude.Loaded:
		t.printf("already done (happiest-proxy has the token; renew: happiest login claude --user %s)\n", t.User)
	case t.ClaudeLogin == nil:
		return errors.New("no Claude login configured")
	default:
		if err := t.ClaudeLogin(ctx); err != nil {
			return fmt.Errorf("the Claude login: %w", err)
		}
	}

	t.printf("\n== 3/4 Data protection (reclaim policy Retain: only happiest remove deletes the data)\n")
	if st.Data.protected() {
		t.printf("already done\n")
	} else {
		n, err := t.ProtectData(ctx)
		if err != nil {
			return fmt.Errorf("data protection: %w", err)
		}
		t.printf("%d volumes protected\n", n)
	}

	t.printf("\n== 4/4 Custom backend in the Happier app (once for each Happier account)\n")
	t.PrintBackend()

	st, err = t.Status(ctx)
	if err != nil {
		return err
	}
	t.printf("\n== Status\n")
	t.Print(st)
	if !st.Done() {
		return errors.New("a step is still missing (see the status)")
	}
	return nil
}

// PrintBackend prints the values of the custom ACP backend (question 20: Happier has no command for it).
func (t *Tool) PrintBackend() {
	t.printf(`If the agent picker of the app does not show the backend "happiest" yet:
  in the settings of the app, add a custom ACP backend:
    ID:       happiest
    Name:     happiest
    Title:    happiest (Claude Code in a sandbox)
    Command:  /bin/happiest-launch
    Session resume: on
    Environment (optional, instead of the Secret of "happiest login claude"): HAPPIEST_CLAUDE_TOKEN = a saved
      secret with your Claude setup token (from "claude setup-token"). The proxy uses it from the first session on.
Then start a new session on the machine of the daemon pod with this backend (the generic ACP icon).
`)
}

// LoginHappier logs the daemon pod in to Happier (question 19): the approval with the Happier login of the laptop
// when there is one, else through the link in the app.
func (t *Tool) LoginHappier(ctx context.Context) error {
	t.defaults()
	out, err := t.podExec(ctx, "daemon", "happier", "auth", "request", "--json")
	if err != nil {
		return fmt.Errorf("happier auth request in the pod: %w", err)
	}
	var req authRequest
	if err := jsonObject(out, &req); err != nil || req.PublicKey == "" {
		return errors.New("happier auth request in the pod: no public key in the answer")
	}

	if !t.approveLocally(ctx, req) {
		t.printf("Approve the login of the daemon pod in the Happier app (you must be logged in there):\n")
		if req.Links.WebURL != "" {
			t.printf("  web app (browser): %s\n", req.Links.WebURL)
		}
		if req.Links.MobileURL != "" {
			t.printf("  phone app:         %s\n", req.Links.MobileURL)
		}
		t.printf("These links are for you only. Waiting for the approval …\n")
	}

	waitCtx, cancel := context.WithTimeout(ctx, t.ApprovalWait)
	defer cancel()
	// The output of `auth wait` has the credential of the machine: read only "success".
	out, err = t.podExec(waitCtx, "daemon", "happier", "auth", "wait", "--public-key", req.PublicKey, "--json")
	if err != nil {
		if waitCtx.Err() != nil && ctx.Err() == nil {
			return fmt.Errorf("no approval in %s; run happiest setup again", t.ApprovalWait)
		}
		return fmt.Errorf("happier auth wait in the pod: %w", err)
	}
	var res struct {
		Success bool `json:"success"`
	}
	if err := jsonObject(out, &res); err != nil || !res.Success {
		return errors.New("happier auth wait in the pod: no success")
	}
	t.printf("Happier login done. Waiting for the daemon (the pod starts it within about 30 s) …\n")
	return t.waitDaemon(ctx)
}

// approveLocally approves the request with the Happier CLI of the laptop. It reports false when that is not
// possible; then the user approves in the app.
func (t *Tool) approveLocally(ctx context.Context, req authRequest) bool {
	if t.Happier == "" {
		return false
	}
	out, err := t.Run(ctx, t.Happier, "auth", "status", "--json")
	if err != nil {
		return false // no Happier CLI on the laptop
	}
	a, err := parseAuthStatus(out)
	if err != nil || !a.OK || !a.Data.Authenticated {
		t.printf("The Happier CLI on this laptop is not logged in: approval in the app.\n")
		return false
	}
	t.printf("Approving with the Happier login of this laptop (account %s) …\n", orDash(a.account()))
	if _, err := t.Run(ctx, t.Happier, "auth", "approve", "--public-key", req.PublicKey, "--json"); err != nil {
		t.printf("The approval with the laptop failed (%v): approval in the app.\n", err)
		return false
	}
	return true
}

func (t *Tool) waitDaemon(ctx context.Context) error {
	deadline := t.Now().Add(t.DaemonWait)
	for {
		h := t.happierState(ctx)
		if h.LoggedIn && h.DaemonRunning {
			t.printf("The Happier daemon runs (account %s, machine %s).\n", orDash(h.Account), orDash(h.MachineID))
			return nil
		}
		if t.Now().After(deadline) {
			return fmt.Errorf("the Happier daemon does not run after %s (kubectl -n %s logs %s -c daemon)",
				t.DaemonWait, t.Namespace, t.deploy())
		}
		if err := sleep(ctx, t.Poll); err != nil {
			return err
		}
	}
}
