// Package launch is happiest-launch (plan 02, "Launcher"): the custom ACP backend that the Happier daemon starts
// for each session. It registers the session at happiest-proxy, starts the sandbox through a runtime (ADR-0009),
// and connects its own stdin and stdout to the ACP stream of the sandbox.
package launch

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/scm2342/happiest/internal/acp"
	"github.com/scm2342/happiest/internal/proxy"
	"github.com/scm2342/happiest/internal/runtime"
	"github.com/scm2342/happiest/internal/session"
)

// Registrar registers a session at happiest-proxy (proxy.Register; a fake in tests).
type Registrar func(reg proxy.Registration) (Lease, error)

// Lease is a registration (proxy.Lease).
type Lease interface {
	TokenValue() string
	PermitPort(port int) error
	Close() error
}

// Options of one launch.
type Options struct {
	Runtime  runtime.Runtime
	Register Registrar
	Session  session.Session
	Cwd      string
	// ProxyURL is the address of happiest-proxy for the session pod, for example "http://10.42.0.5:7001".
	ProxyURL string
	// Env is set in the sandbox (from the configuration of the launcher).
	Env map[string]string
	// ClaudeToken is the setup token from a Happier saved secret (ADR-0014). It goes to the proxy with the
	// registration, never into the sandbox.
	ClaudeToken string
	// StopTimeout limits the removal of the sandbox (Happier sends SIGKILL about 1 s after SIGTERM).
	StopTimeout time.Duration
	Log         *slog.Logger
}

// ExitSignal is the exit code after a stop by a signal (128 + SIGTERM).
const ExitSignal = 143

// Run serves one session. ctx ends on SIGTERM, SIGINT or SIGHUP. The result is the exit code.
func Run(ctx context.Context, o Options, stdin io.Reader, stdout io.Writer) (int, error) {
	if o.StopTimeout == 0 {
		o.StopTimeout = 5 * time.Second
	}
	s := o.Session
	lease, token, err := register(o)
	if err != nil {
		return 1, err
	}
	defer lease.Close()

	env := map[string]string{}
	for k, v := range o.Env {
		env[k] = v
	}
	env["HAPPIEST_SESSION_TOKEN"] = token
	env["HAPPIEST_PROXY_URL"] = o.ProxyURL
	// Claude Code sends the model requests to happiest-proxy with the session token as its "OAuth token"; the
	// proxy puts in the setup token of the user (ADR-0011, ADR-0012). The sandbox never sees the setup token.
	env["ANTHROPIC_BASE_URL"] = o.ProxyURL + "/model"
	env["CLAUDE_CODE_OAUTH_TOKEN"] = token

	sb, err := o.Runtime.Start(ctx, runtime.Request{Session: s, Cwd: o.Cwd, Env: env})
	if err != nil {
		if ctx.Err() != nil {
			return ExitSignal, nil
		}
		return 1, err
	}
	stop := func() {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), o.StopTimeout)
		defer cancel()
		if err := sb.Stop(stopCtx); err != nil {
			o.Log.Warn("stop sandbox", "err", err)
		}
	}
	stream := sb.Stream()

	rw := acp.MCPRewrite{
		Route: func(port int) string {
			return o.ProxyURL + "/mcp/" + s.Key() + "/" + strconv.Itoa(port)
		},
		HeaderName:  proxy.SessionHeader,
		HeaderValue: token,
		OnPort:      lease.PermitPort,
	}

	var once sync.Once
	done := make(chan error, 2)
	finish := func(err error) { once.Do(func() { done <- err }) }

	go func() { // Happier -> sandbox
		in := bufio.NewReaderSize(stdin, 1<<20)
		for {
			line, err := in.ReadBytes('\n')
			if len(line) > 0 {
				out, rerr := rw.Line(line)
				if rerr != nil {
					finish(fmt.Errorf("launch: %w", rerr))
					return
				}
				if _, werr := stream.Write(out); werr != nil {
					finish(fmt.Errorf("launch: write to the sandbox: %w", werr))
					return
				}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					o.Log.Warn("stdin", "err", err)
				}
				// Happier closed stdin: the agent gets EOF and stops; the stream then ends (below).
				_ = stream.CloseWrite()
				return
			}
		}
	}()
	go func() { // sandbox -> Happier
		_, err := io.Copy(stdout, stream)
		finish(err)
	}()

	select {
	case err := <-done:
		stop()
		if err != nil && !errors.Is(err, io.EOF) {
			return 1, err
		}
		return 0, nil
	case <-ctx.Done():
		stop()
		return ExitSignal, nil
	}
}

func register(o Options) (Lease, string, error) {
	if o.Register == nil {
		return nil, "", errors.New("launch: no registrar")
	}
	reg := proxy.Registration{Key: o.Session.Key(), ID: o.Session.ID, Pod: o.Session.PodName(), ClaudeToken: o.ClaudeToken}
	l, err := o.Register(reg)
	if err != nil {
		return nil, "", err
	}
	return l, l.TokenValue(), nil
}
