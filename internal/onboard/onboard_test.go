package onboard

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const (
	claimSecret   = "CLAIM-SECRET-xyz"
	pairingSecret = "PAIRING-SECRET-abc"
	machineToken  = "MACHINE-TOKEN-123"
)

// fake is a cluster with one daemon pod, and optionally a Happier CLI on the laptop.
type fake struct {
	podRunning     bool
	loggedIn       bool // the Happier login of the pod
	daemonAfter    int  // the number of auth status calls after the login until the daemon runs
	claudeLoaded   bool
	laptopLoggedIn bool
	laptopApprove  error
	approved       bool
	calls          []string
}

func (f *fake) run(_ context.Context, name string, args ...string) ([]byte, error) {
	line := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, line)
	switch {
	case name == "happier" && strings.Contains(line, "auth status"):
		if !f.laptopLoggedIn {
			return []byte(`{"ok":false,"kind":"auth_status","error":{"code":"not_authenticated"}}`), nil
		}
		return []byte(`{"ok":true,"data":{"authenticated":true,"accountLabel":"me@laptop"}}`), nil
	case name == "happier" && strings.Contains(line, "auth approve --public-key PK"):
		if f.laptopApprove != nil {
			return nil, f.laptopApprove
		}
		f.approved = true
		return []byte(`{"success":true}`), nil
	case strings.Contains(line, "get pods -l app.kubernetes.io/name=happiest,app.kubernetes.io/component=daemon"):
		if !f.podRunning {
			return []byte(`{"items":[]}`), nil
		}
		return []byte(`{"items":[{"metadata":{"name":"happier-daemon-u-1"},"status":{"phase":"Running",` +
			`"containerStatuses":[{"ready":true,"restartCount":1},{"ready":true,"restartCount":0}]}}]}`), nil
	case strings.Contains(line, "component=session"):
		return []byte("pod/hl-u-a\npod/hl-u-b\n"), nil
	case strings.Contains(line, "-c daemon -- happier auth status --json"):
		if !f.loggedIn {
			return []byte(`{"ok":false,"error":{"code":"not_authenticated"}}`), nil
		}
		running := f.daemonAfter <= 0
		f.daemonAfter--
		if running {
			return []byte(`{"ok":true,"data":{"authenticated":true,"accountLabel":"me","machineId":"m1","daemonRunning":true}}`), nil
		}
		return []byte(`{"ok":true,"data":{"authenticated":true,"accountLabel":"me","machineId":"m1","daemonRunning":false}}`), nil
	case strings.Contains(line, "-c daemon -- happier auth request --json"):
		return []byte(`{"publicKey":"PK","claimSecret":"` + claimSecret + `","pairing":{"secretB64Url":"` + pairingSecret +
			`"},"serverUrl":"https://api.happier.dev","links":{"webUrl":"https://app.happier.dev/terminal#k","mobileUrl":"happier://terminal#k"}}`), nil
	case strings.Contains(line, "-c daemon -- happier auth wait --public-key PK --json"):
		f.loggedIn = true // approved, on the laptop or in the app
		return []byte(`{"success":true,"token":"` + machineToken + `","machineId":"m1"}`), nil
	case strings.Contains(line, "-c proxy -- /bin/happiest-proxy --status"):
		if f.claudeLoaded {
			return []byte(`{"claudeToken":true,"tokenFileModified":"2026-12-01T10:00:00Z"}` + "\n"), nil
		}
		return []byte(`{"claudeToken":false,"error":"no token"}` + "\n"), nil
	case strings.Contains(line, "get secret claude-oauth-u"):
		if f.claudeLoaded {
			return []byte("2026-01-10T10:00:00Z"), nil
		}
		return nil, nil
	}
	return nil, errors.New("unexpected command: " + line)
}

func tool(f *fake, out *bytes.Buffer) *Tool {
	return &Tool{User: "u", Namespace: "happiest", Kubectl: "kubectl", Happier: "happier", Run: f.run, Out: out,
		Poll: time.Millisecond, DaemonWait: time.Second, ApprovalWait: time.Second,
		Now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) },
		ClaudeLogin: func(context.Context) error {
			f.claudeLoaded = true
			return nil
		}}
}

func noSecrets(t *testing.T, out string) {
	t.Helper()
	for _, s := range []string{claimSecret, pairingSecret, machineToken} {
		if strings.Contains(out, s) {
			t.Fatalf("output has the secret %q:\n%s", s, out)
		}
	}
}

func TestStatusAllDone(t *testing.T) {
	f := &fake{podRunning: true, loggedIn: true, claudeLoaded: true}
	var out bytes.Buffer
	tl := tool(f, &out)
	st, err := tl.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Done() || st.Pod.Restarts != 1 || st.Sessions != 2 || st.Happier.Account != "me" {
		t.Fatalf("status %+v", st)
	}
	tl.Print(st)
	// Created 2026-01-10: valid until about 2027-01-10, 40 days after "now": no warning yet.
	if strings.Contains(out.String(), "MISSING") || !strings.Contains(out.String(), "valid until about 2027-01-10") {
		t.Fatalf("print:\n%s", out.String())
	}
	if strings.Contains(out.String(), "renew soon") {
		t.Fatalf("warning too early:\n%s", out.String())
	}
}

func TestStatusWarnsBeforeExpiry(t *testing.T) {
	f := &fake{podRunning: true, loggedIn: true, claudeLoaded: true}
	var out bytes.Buffer
	tl := tool(f, &out)
	tl.Now = func() time.Time { return time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC) }
	st, _ := tl.Status(context.Background())
	tl.Print(st)
	if !strings.Contains(out.String(), "renew soon") {
		t.Fatalf("no warning:\n%s", out.String())
	}
}

func TestSetupApprovesWithLaptop(t *testing.T) {
	f := &fake{podRunning: true, laptopLoggedIn: true, daemonAfter: 2}
	var out bytes.Buffer
	if err := tool(f, &out).Setup(context.Background()); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !f.approved || !f.claudeLoaded {
		t.Fatalf("approved %v, claude %v", f.approved, f.claudeLoaded)
	}
	s := out.String()
	noSecrets(t, s)
	if strings.Contains(s, "app.happier.dev/terminal") || !strings.Contains(s, "me@laptop") ||
		!strings.Contains(s, "/bin/happiest-launch") || strings.Contains(s, "MISSING") {
		t.Fatalf("output:\n%s", s)
	}
}

func TestSetupFallsBackToLink(t *testing.T) {
	for name, f := range map[string]*fake{
		"laptop not logged in": {podRunning: true},
		"approval fails":       {podRunning: true, laptopLoggedIn: true, laptopApprove: errors.New("account key")},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := tool(f, &out).Setup(context.Background()); err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
			s := out.String()
			noSecrets(t, s)
			if f.approved || !strings.Contains(s, "https://app.happier.dev/terminal#k") {
				t.Fatalf("output:\n%s", s)
			}
		})
	}
}

func TestSetupSkipsDoneSteps(t *testing.T) {
	f := &fake{podRunning: true, loggedIn: true, claudeLoaded: true}
	var out bytes.Buffer
	tl := tool(f, &out)
	tl.ClaudeLogin = func(context.Context) error { t.Fatal("Claude login again"); return nil }
	if err := tl.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "auth request") || strings.Contains(c, "auth approve") {
			t.Fatalf("login again: %s", c)
		}
	}
}

func TestSetupWithoutPod(t *testing.T) {
	f := &fake{}
	var out bytes.Buffer
	err := tool(f, &out).Setup(context.Background())
	if err == nil || !strings.Contains(err.Error(), "deploy") {
		t.Fatalf("err %v", err)
	}
}

func TestSetupDaemonDoesNotStart(t *testing.T) {
	f := &fake{podRunning: true, laptopLoggedIn: true, daemonAfter: 1 << 30}
	var out bytes.Buffer
	tl := tool(f, &out)
	start := time.Now()
	tl.Now = time.Now
	tl.DaemonWait = 20 * time.Millisecond
	err := tl.Setup(context.Background())
	if err == nil || !strings.Contains(err.Error(), "does not run") || time.Since(start) > 5*time.Second {
		t.Fatalf("err %v", err)
	}
}
