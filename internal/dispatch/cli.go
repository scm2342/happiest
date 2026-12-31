package dispatch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/scm2342/happiest/internal/funnel"
	"github.com/scm2342/happiest/internal/funnelsrv"
)

// CLI is the Happier CLI (`happier`), in the container of the dispatcher (the home volume of Happier, the network of
// the daemon pod). Each command has a timeout.
type CLI struct {
	// Path is the program (default "happier").
	Path    string
	Timeout time.Duration
}

func (c CLI) run(ctx context.Context, args ...string) ([]byte, error) {
	path := c.Path
	if path == "" {
		path = "happier"
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if len(msg) > 400 {
			msg = msg[:400]
		}
		return out.Bytes(), fmt.Errorf("happier %s: %w: %s", args[0]+" "+args[1], err, msg)
	}
	return out.Bytes(), nil
}

// Create runs `happier session create … --json` and reads the session ID (the first field "sessionId", else "id").
func (c CLI) Create(ctx context.Context, o CreateOptions) (string, error) {
	args := []string{"session", "create", "--backend", "acpBackend:" + o.Backend, "--path", o.Path}
	if o.Tag != "" {
		args = append(args, "--tag", o.Tag)
	}
	if o.Title != "" {
		args = append(args, "--title", o.Title)
	}
	keys := make([]string, 0, len(o.Env))
	for k := range o.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "--env", k+"="+o.Env[k])
	}
	if o.PermissionMode != "" {
		args = append(args, "--permission-mode", o.PermissionMode)
	}
	args = append(args, "--prompt", o.Prompt, "--json")
	out, err := c.run(ctx, args...)
	if err != nil {
		return "", err
	}
	return SessionID(out)
}

// SessionID reads the session ID from the JSON output of `happier session create --json`.
func SessionID(out []byte) (string, error) {
	i := bytes.IndexByte(out, '{')
	if i < 0 {
		return "", fmt.Errorf("session create: no JSON in the output")
	}
	var v any
	if err := json.NewDecoder(bytes.NewReader(out[i:])).Decode(&v); err != nil {
		return "", fmt.Errorf("session create: %w", err)
	}
	for _, k := range []string{"sessionId", "id"} {
		if id := findKey(v, k); id != "" {
			return id, nil
		}
	}
	return "", fmt.Errorf("session create: no session ID in the output")
}

func findKey(v any, key string) string {
	switch x := v.(type) {
	case map[string]any:
		if s, ok := x[key].(string); ok && s != "" {
			return s
		}
		ks := make([]string, 0, len(x))
		for k := range x {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			if s := findKey(x[k], key); s != "" {
				return s
			}
		}
	case []any:
		for _, e := range x {
			if s := findKey(e, key); s != "" {
				return s
			}
		}
	}
	return ""
}

func (c CLI) Send(ctx context.Context, session, message string) error {
	_, err := c.run(ctx, "session", "send", session, message)
	return err
}

func (c CLI) Stop(ctx context.Context, session string) error {
	_, err := c.run(ctx, "session", "stop", session)
	return err
}

func (c CLI) SetTitle(ctx context.Context, session, title string) error {
	_, err := c.run(ctx, "session", "set-title", session, title)
	return err
}

func (c CLI) Archive(ctx context.Context, session string) error {
	_, err := c.run(ctx, "session", "archive", session)
	return err
}

func (c CLI) Notify(ctx context.Context, title, text string) error {
	_, err := c.run(ctx, "notify", "-t", title, "-p", text)
	return err
}

// Local is the local socket of happiest-funnel.
type Local struct {
	Client funnelsrv.Client
	// User is the user of the calls (the commit trailer).
	User string
}

func (l Local) Projects() ([]string, error) {
	var out []string
	err := l.Client.Call("", l.User, funnel.OpProjects, nil, &out)
	return out, err
}

func (l Local) View(project string) (funnel.DispatchView, error) {
	var v funnel.DispatchView
	err := l.Client.Call(project, l.User, funnel.OpDispatchView, nil, &v)
	return v, err
}

func (l Local) MarkNotified(project string, ids []string) error {
	return l.Client.Call(project, l.User, funnel.OpNotified, map[string]any{"ids": ids}, nil)
}

func (l Local) MarkPushed(project string, ids []string) error {
	return l.Client.Call(project, l.User, funnel.OpPushed, map[string]any{"ids": ids}, nil)
}

// MarkStartTold implements Funnel.
func (l Local) MarkStartTold(project string, ids []string) error {
	return l.Client.Call(project, l.User, funnel.OpStartTold, map[string]any{"ids": ids}, nil)
}

func (l Local) MarkArchived(project string, ids []string) error {
	return l.Client.Call(project, l.User, funnel.OpArchived, map[string]any{"ids": ids}, nil)
}

func (l Local) Wait(ctx context.Context, since uint64) (uint64, error) {
	return l.Client.Wait(ctx, since)
}

func (l Local) Ticket(project, role string) (string, error) {
	var out struct {
		Ticket string `json:"ticket"`
	}
	err := l.Client.Call(project, l.User, funnel.OpTicket, map[string]any{"role": role}, &out)
	return out.Ticket, err
}
