// Package onboard is `happiest setup` and `happiest status` (plan 02, "Onboarding"; questions 18 to 20). The tool
// runs on the laptop of the user. It uses kubectl (the current KUBECONFIG) and, for the approval of the Happier
// login, the Happier CLI of the laptop when it is logged in.
package onboard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

// Runner runs a command and gives its stdout. The error has stderr, never stdout: the stdout of some Happier
// commands has secrets.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Exec is the Runner for real commands.
func Exec(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 600 {
			msg = msg[len(msg)-600:]
		}
		if msg != "" {
			return stdout.Bytes(), fmt.Errorf("%s %s: %w: %s", name, firstArgs(args), err, msg)
		}
		return stdout.Bytes(), fmt.Errorf("%s %s: %w", name, firstArgs(args), err)
	}
	return stdout.Bytes(), nil
}

func firstArgs(args []string) string {
	if len(args) > 6 {
		args = args[:6]
	}
	return strings.Join(args, " ")
}

// Tool has the configuration of one run.
type Tool struct {
	User, Namespace string
	Kubectl         string // the kubectl command
	Happier         string // the Happier CLI of the laptop; "" switches off the approval with it
	Run             Runner
	Out             io.Writer
	// ClaudeLogin is `happiest login claude` (login.Claude).
	ClaudeLogin func(ctx context.Context) error
	Now         func() time.Time
	// Poll is the interval of the waits.
	Poll time.Duration
	// DaemonWait limits the wait for the daemon after the Happier login (the entry script checks every 30 s).
	DaemonWait time.Duration
	// ApprovalWait limits the wait for the approval in the app.
	ApprovalWait time.Duration
}

func (t *Tool) defaults() {
	if t.Run == nil {
		t.Run = Exec
	}
	if t.Now == nil {
		t.Now = time.Now
	}
	if t.Poll == 0 {
		t.Poll = 5 * time.Second
	}
	if t.DaemonWait == 0 {
		t.DaemonWait = 2 * time.Minute
	}
	if t.ApprovalWait == 0 {
		t.ApprovalWait = 15 * time.Minute
	}
}

func (t *Tool) printf(format string, a ...any) { fmt.Fprintf(t.Out, format, a...) }

func (t *Tool) deploy() string { return "deploy/happier-daemon-" + t.User }

func (t *Tool) kubectl(ctx context.Context, args ...string) ([]byte, error) {
	return t.Run(ctx, t.Kubectl, append([]string{"-n", t.Namespace}, args...)...)
}

// podExec runs a command in a container of the daemon pod.
func (t *Tool) podExec(ctx context.Context, container string, args ...string) ([]byte, error) {
	return t.kubectl(ctx, append([]string{"exec", t.deploy(), "-c", container, "--"}, args...)...)
}

// jsonObject decodes the first JSON object in out (a CLI can print other lines before it).
func jsonObject(out []byte, v any) error {
	i := bytes.IndexByte(out, '{')
	if i < 0 {
		return errors.New("no JSON in the output")
	}
	return json.NewDecoder(bytes.NewReader(out[i:])).Decode(v)
}

// sleep waits for d or the end of ctx.
func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// Namespace gives the namespace of a user (ADR-0014): "<prefix>-<user>".
func Namespace(prefix, user string) string { return prefix + "-" + user }

// Users lists the users that have a namespace of the instance (by the label happiest.dev/user). The namespaces of an
// instance have the label app.kubernetes.io/name=<instance>; the instance is the namespace prefix (plan 02,
// "Delivery").
func Users(ctx context.Context, run Runner, kubectl, prefix string) ([]string, error) {
	if run == nil {
		run = Exec
	}
	out, err := run(ctx, kubectl, "get", "namespaces",
		"-l", "app.kubernetes.io/name="+prefix+",app.kubernetes.io/component=namespace",
		"-o", `jsonpath={range .items[*]}{.metadata.labels.happiest\.dev/user}{"\n"}{end}`)
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}
