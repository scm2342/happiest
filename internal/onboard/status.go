package onboard

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Status is the state of the onboarding of one user.
type Status struct {
	Pod      PodState
	Happier  HappierState
	Claude   ClaudeState
	Data     DataState
	Sessions int
}

// DataState is the protection of the volumes of the user (reclaim policy Retain).
type DataState struct {
	Retained, All int
	// Expected is the number of volumes that the user must have: the PVCs of each manifest, and the optional PVCs
	// that exist (the state of the work funnel). Missing are the expected claims without a volume.
	Expected int
	Missing  []string
	Err      error
}

// PodState is the daemon pod.
type PodState struct {
	Name     string
	Phase    string
	Ready    bool // all containers ready
	Restarts int
	Err      error
}

// HappierState is `happier auth status --json` in the container daemon.
type HappierState struct {
	LoggedIn      bool
	Account       string
	MachineID     string
	DaemonRunning bool
	Err           error
}

// ClaudeState is the setup token: happiest-proxy --status, and the annotation of the Secret.
type ClaudeState struct {
	Loaded  bool
	Created time.Time // zero if unknown
	Err     error
}

// tokenLifetime is the validity of a setup token (one year).
const tokenLifetime = 365 * 24 * time.Hour

// Expires is the end of the validity of the token (zero if unknown).
func (c ClaudeState) Expires() time.Time {
	if c.Created.IsZero() {
		return time.Time{}
	}
	return c.Created.Add(tokenLifetime)
}

func (t *Tool) label(component string) string {
	return "app.kubernetes.io/name=happiest,app.kubernetes.io/component=" + component + ",happiest.dev/user=" + t.User
}

// Status reads the state. An error is only returned when the cluster cannot be read at all.
func (t *Tool) Status(ctx context.Context) (Status, error) {
	t.defaults()
	var st Status
	pod, err := t.pod(ctx)
	if err != nil {
		return st, err
	}
	st.Pod = pod
	if pod.Name != "" && pod.Phase == "Running" {
		st.Happier = t.happierState(ctx)
		st.Claude = t.claudeState(ctx)
	} else {
		st.Happier.Err = fmt.Errorf("the daemon pod does not run")
		st.Claude.Err = st.Happier.Err
	}
	st.Data, st.Data.Err = t.dataState(ctx)
	out, err := t.kubectl(ctx, "get", "pods", "-l", t.label("session"), "-o", "name")
	if err == nil {
		st.Sessions = len(strings.Fields(string(out)))
	}
	return st, nil
}

func (t *Tool) pod(ctx context.Context) (PodState, error) {
	out, err := t.kubectl(ctx, "get", "pods", "-l", t.label("daemon"), "-o", "json")
	if err != nil {
		return PodState{}, err
	}
	var list struct {
		Items []struct {
			Metadata struct {
				Name              string  `json:"name"`
				DeletionTimestamp *string `json:"deletionTimestamp"`
			} `json:"metadata"`
			Status struct {
				Phase             string `json:"phase"`
				ContainerStatuses []struct {
					Ready        bool `json:"ready"`
					RestartCount int  `json:"restartCount"`
				} `json:"containerStatuses"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := jsonObject(out, &list); err != nil {
		return PodState{}, fmt.Errorf("kubectl get pods: %w", err)
	}
	for _, it := range list.Items {
		if it.Metadata.DeletionTimestamp != nil {
			continue
		}
		p := PodState{Name: it.Metadata.Name, Phase: it.Status.Phase, Ready: len(it.Status.ContainerStatuses) > 0}
		for _, c := range it.Status.ContainerStatuses {
			p.Ready = p.Ready && c.Ready
			p.Restarts += c.RestartCount
		}
		return p, nil
	}
	return PodState{}, nil
}

// authStatus is the JSON of `happier auth status --json`.
type authStatus struct {
	OK   bool `json:"ok"`
	Data struct {
		Authenticated bool   `json:"authenticated"`
		AccountLabel  string `json:"accountLabel"`
		AccountID     string `json:"accountId"`
		RelayHost     string `json:"relayHost"`
		MachineID     string `json:"machineId"`
		DaemonRunning bool   `json:"daemonRunning"`
	} `json:"data"`
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

func (a authStatus) account() string {
	if a.Data.AccountLabel != "" {
		return a.Data.AccountLabel
	}
	return a.Data.AccountID
}

func parseAuthStatus(out []byte) (authStatus, error) {
	var a authStatus
	err := jsonObject(out, &a)
	return a, err
}

func (t *Tool) happierState(ctx context.Context) HappierState {
	// Happier gives the exit status 1 with the JSON when there is no login (seen with 0.2.28). Thus the JSON
	// decides, and the exit status is an error only without an answer in the JSON.
	out, execErr := t.podExec(ctx, "daemon", "happier", "auth", "status", "--json")
	a, err := parseAuthStatus(out)
	if execErr != nil && (err != nil || a.OK || a.Error.Code != "not_authenticated") {
		return HappierState{Err: execErr}
	}
	if err != nil {
		return HappierState{Err: fmt.Errorf("happier auth status: %w", err)}
	}
	if !a.OK || !a.Data.Authenticated {
		return HappierState{}
	}
	return HappierState{LoggedIn: true, Account: a.account(), MachineID: a.Data.MachineID, DaemonRunning: a.Data.DaemonRunning}
}

func (t *Tool) claudeState(ctx context.Context) ClaudeState {
	var c ClaudeState
	out, err := t.podExec(ctx, "proxy", "/bin/happiest-proxy", "--status")
	if err != nil {
		c.Err = err
		return c
	}
	var ps struct {
		ClaudeToken bool `json:"claudeToken"`
	}
	if err := jsonObject(out, &ps); err != nil {
		c.Err = fmt.Errorf("happiest-proxy --status: %w", err)
		return c
	}
	c.Loaded = ps.ClaudeToken
	// Only the annotation, never the data of the Secret.
	out, err = t.kubectl(ctx, "get", "secret", "claude-oauth-"+t.User, "--ignore-not-found",
		"-o", `jsonpath={.metadata.annotations.happiest\.dev/created}`)
	if err == nil {
		if ts, perr := time.Parse(time.RFC3339, strings.TrimSpace(string(out))); perr == nil {
			c.Created = ts
		}
	}
	return c
}

// expiryWarning is the time before the end of the token from which status warns.
const expiryWarning = 30 * 24 * time.Hour

// Done reports whether nothing is missing (the custom backend cannot be checked).
func (s Status) Done() bool {
	return s.Pod.Ready && s.Happier.LoggedIn && s.Happier.DaemonRunning && s.Claude.Loaded && s.Data.protected()
}

func (d DataState) protected() bool {
	return d.Err == nil && d.Expected > 0 && len(d.Missing) == 0 && d.Retained == d.All
}

// Print writes the status for a human.
func (t *Tool) Print(s Status) {
	t.defaults()
	mark := func(ok bool) string {
		if ok {
			return "ok     "
		}
		return "MISSING"
	}
	switch {
	case s.Pod.Name == "":
		t.printf("%s daemon pod: none for user %s in namespace %s (add this user to the deployment of happiest)\n", mark(false), t.User, t.Namespace)
	default:
		t.printf("%s daemon pod: %s %s, ready %v, restarts %d\n", mark(s.Pod.Ready), s.Pod.Name, s.Pod.Phase, s.Pod.Ready, s.Pod.Restarts)
	}
	switch {
	case s.Happier.Err != nil:
		t.printf("%s Happier login: unknown (%v)\n", mark(false), s.Happier.Err)
	case !s.Happier.LoggedIn:
		t.printf("%s Happier login: not logged in (happiest setup --user %s)\n", mark(false), t.User)
	default:
		t.printf("%s Happier login: account %s, machine %s\n", mark(true), orDash(s.Happier.Account), orDash(s.Happier.MachineID))
		t.printf("%s Happier daemon: running %v\n", mark(s.Happier.DaemonRunning), s.Happier.DaemonRunning)
	}
	switch {
	case s.Claude.Err != nil:
		t.printf("%s Claude token: unknown (%v)\n", mark(false), s.Claude.Err)
	case !s.Claude.Loaded:
		t.printf("%s Claude token: happiest-proxy has none (happiest setup --user %s)\n", mark(false), t.User)
	case s.Claude.Created.IsZero():
		t.printf("%s Claude token: loaded (age unknown)\n", mark(true))
	default:
		left := s.Claude.Expires().Sub(t.Now())
		line := fmt.Sprintf("loaded, created %s, valid until about %s", s.Claude.Created.Format("2006-01-02"),
			s.Claude.Expires().Format("2006-01-02"))
		switch {
		case left <= 0:
			t.printf("%s Claude token: %s: EXPIRED (happiest login claude --user %s)\n", mark(false), line, t.User)
		case left < expiryWarning:
			t.printf("%s Claude token: %s: renew soon (happiest login claude --user %s)\n", mark(true), line, t.User)
		default:
			t.printf("%s Claude token: %s\n", mark(true), line)
		}
	}
	switch {
	case s.Data.Err != nil:
		t.printf("%s data protection: unknown (%v)\n", mark(false), s.Data.Err)
	case !s.Data.protected():
		t.printf("%s data protection: %d of %d volumes have the reclaim policy Retain; without a volume: %v (happiest setup --user %s)\n",
			mark(false), s.Data.Retained, s.Data.All, s.Data.Missing, t.User)
	default:
		t.printf("%s data protection: the %d volumes have the reclaim policy Retain\n", mark(true), s.Data.All)
	}
	t.printf("        session pods: %d\n", s.Sessions)
	t.printf("        custom backend in the app: happiest cannot check it (happiest setup prints the values)\n")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
