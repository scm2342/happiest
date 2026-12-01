// Package login is `happiest login claude` (ADR-0011): the user runs it once on a laptop. It runs the official
// `claude setup-token` (the browser flow of Anthropic), takes the token from its output without showing it, and
// writes the Secret claude-oauth-<user> with kubectl. The token is never in an argument, a log or the terminal.
package login

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// tokenRE matches a setup token of Claude Code.
var tokenRE = regexp.MustCompile(`sk-ant-oat[0-9]{2}-[A-Za-z0-9_-]{20,}`)

const (
	tokenPrefix = "sk-ant-"
	mask        = "sk-ant-oat…(hidden; happiest has it)"
	tokenChars  = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-"
)

// Masker copies output and replaces each setup token with a mask. It keeps back a tail that can be the start of a
// token, so that a token split over two reads is masked too. Last has the last token it saw.
type Masker struct {
	Out  io.Writer
	Last string
	buf  []byte
}

func (m *Masker) Write(p []byte) (int, error) {
	m.buf = append(m.buf, p...)
	keep := m.holdBack()
	emit := m.buf[:len(m.buf)-keep]
	if err := m.emit(emit); err != nil {
		return 0, err
	}
	m.buf = append([]byte(nil), m.buf[len(m.buf)-keep:]...)
	return len(p), nil
}

// Flush writes what is kept back.
func (m *Masker) Flush() error {
	err := m.emit(m.buf)
	m.buf = nil
	return err
}

func (m *Masker) emit(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	out := tokenRE.ReplaceAllFunc(b, func(t []byte) []byte {
		m.Last = string(t)
		return []byte(mask)
	})
	_, err := m.Out.Write(out)
	return err
}

// holdBack is the length of the tail that can still become a token: an unfinished "sk-ant-…" at the end, or a
// prefix of "sk-ant-".
func (m *Masker) holdBack() int {
	b := m.buf
	if i := bytes.LastIndex(b, []byte(tokenPrefix)); i >= 0 {
		tail := b[i+len(tokenPrefix):]
		if bytes.IndexFunc(tail, func(r rune) bool { return !strings.ContainsRune(tokenChars, r) }) < 0 {
			return len(b) - i
		}
	}
	for n := len(tokenPrefix) - 1; n > 0; n-- {
		if len(b) >= n && bytes.HasSuffix(b, []byte(tokenPrefix[:n])) {
			return n
		}
	}
	return 0
}

// Options of a login.
type Options struct {
	User      string
	Namespace string
	Claude    string // the claude command
	Kubectl   string // the kubectl command
	Stdin     *os.File
	Stdout    io.Writer
	// Verify asks happiest-proxy whether it loaded the token (kubectl exec into the proxy container).
	Verify bool
}

// Claude runs the whole login.
func Claude(ctx context.Context, o Options) error {
	token, err := runSetupToken(ctx, o)
	if err != nil {
		return err
	}
	if !tokenRE.MatchString(token) {
		return errors.New("that does not look like a setup token (sk-ant-oat…)")
	}
	fmt.Fprintf(o.Stdout, "\r\nhappiest: writing the Secret claude-oauth-%s in namespace %s …\r\n", o.User, o.Namespace)
	if err := WriteSecret(ctx, o.Kubectl, o.Namespace, o.User, token, time.Now()); err != nil {
		return err
	}
	if !o.Verify {
		return nil
	}
	fmt.Fprintln(o.Stdout, "happiest: waiting until happiest-proxy has the token (the kubelet updates the file within about a minute) …")
	return verify(ctx, o)
}

// runSetupToken runs `claude setup-token` in a pseudo-terminal: the user sees its output (the token masked) and
// can type into it. If no token appears in the output, it asks for the token without echo.
func runSetupToken(ctx context.Context, o Options) (string, error) {
	cmd := exec.CommandContext(ctx, o.Claude, "setup-token")
	master, err := startInPTY(cmd, 1000)
	if err != nil {
		return "", fmt.Errorf("start %s setup-token: %w", o.Claude, err)
	}
	defer master.Close()
	restore := makeRaw(o.Stdin.Fd())
	go func() { _, _ = io.Copy(master, o.Stdin) }()
	m := &Masker{Out: o.Stdout}
	_, _ = io.Copy(m, master) // ends with EIO when claude exits
	_ = m.Flush()
	restore()
	waitErr := cmd.Wait()
	if m.Last != "" {
		return m.Last, nil
	}
	if waitErr != nil {
		fmt.Fprintf(o.Stdout, "happiest: %s setup-token ended: %v\n", o.Claude, waitErr)
	}
	fmt.Fprint(o.Stdout, "happiest: no token in the output. Paste the token (it is not shown): ")
	restoreEcho := noEcho(o.Stdin.Fd())
	line, err := bufio.NewReader(o.Stdin).ReadString('\n')
	restoreEcho()
	fmt.Fprintln(o.Stdout)
	if err != nil && line == "" {
		return "", fmt.Errorf("read the token: %w", err)
	}
	return strings.TrimSpace(line), nil
}

// WriteSecret applies the Secret claude-oauth-<user> with kubectl. The token goes through stdin only.
func WriteSecret(ctx context.Context, kubectl, namespace, user, token string, now time.Time) error {
	secret := map[string]any{
		"apiVersion": "v1",
		"kind":       "Secret",
		"metadata": map[string]any{
			"name":      "claude-oauth-" + user,
			"namespace": namespace,
			"labels": map[string]any{
				"app.kubernetes.io/name": "happiest",
				"happiest.dev/user":      user,
			},
			// For an expiry warning later: a setup token is valid for one year.
			"annotations": map[string]any{"happiest.dev/created": now.UTC().Format(time.RFC3339)},
		},
		"type":       "Opaque",
		"stringData": map[string]any{"token": token},
	}
	body, err := json.Marshal(secret)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, kubectl, "apply", "-f", "-")
	cmd.Stdin = bytes.NewReader(body)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("kubectl apply: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func verify(ctx context.Context, o Options) error {
	deadline := time.Now().Add(3 * time.Minute)
	for {
		cmd := exec.CommandContext(ctx, o.Kubectl, "-n", o.Namespace, "exec", "deploy/happier-daemon-"+o.User, "-c", "proxy",
			"--", "/bin/happiest-proxy", "--status")
		out, err := cmd.Output()
		if err == nil && bytes.Contains(out, []byte(`"claudeToken":true`)) {
			fmt.Fprintf(o.Stdout, "happiest: done. happiest-proxy has the token: %s", out)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("happiest-proxy did not load the token in 3 minutes (status: %s %v)", strings.TrimSpace(string(out)), err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}
