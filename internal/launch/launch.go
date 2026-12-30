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
	"path"
	"strconv"
	"strings"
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
	// RoleValue is the role of the work funnel that the service gave ("" for none; question 80).
	RoleValue() string
	// ModelValue is the model of the role ("" for the default of Claude Code; the tool set_model).
	ModelValue() string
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
	// NixbuildToken is the token for the build machines from a saved secret (HAPPIEST_NIXBUILD_TOKEN, question 49).
	// As the Claude token: to the proxy (the build gate), never into the sandbox.
	NixbuildToken string
	// GitTokens are the git credentials from saved secrets, by host name (HAPPIEST_GIT_TOKEN_<NAME>). They go to the
	// proxy with the registration, never into the sandbox.
	GitTokens map[string]string
	// GitHosts are the hosts of the route /git/ (the manifest). The sandbox gets only git configuration for them.
	GitHosts []proxy.GitHost
	// GitName and GitEmail are the author of the commits of the session.
	GitName, GitEmail string
	// Ticket is HAPPIEST_FUNNEL_TICKET of a session of the dispatcher (question 80); it goes to the proxy only.
	// Project is the workspace of the session. The service gives the role; with a role, the session gets the MCP
	// server "funnel".
	Ticket, Project string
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
	role := lease.RoleValue()
	if role != "" {
		o.Log.Info("role of the work funnel", "role", role, "project", o.Project)
	}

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
	// The model of the role (the work funnel, the tool set_model). Claude Code reads ANTHROPIC_MODEL: an alias (for
	// example opus) or a model ID. Without a model of the role, a value of the operator (sessionEnv) stays.
	if m := lease.ModelValue(); m != "" {
		env["ANTHROPIC_MODEL"] = m
		o.Log.Info("model of the role", "model", m)
	}
	for k, v := range GitConfigEnv(o.ProxyURL, o.GitHosts, o.GitName, o.GitEmail) {
		env[k] = v
	}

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
	if role != "" && !s.Probe {
		rw.Add = []map[string]any{FunnelServer(o.ProxyURL, token)}
	}
	// A session directory outside a workspace: the sandbox works in another directory (k8spod: /tmp). The agent
	// gets it as the cwd, else it refuses the session.
	if wd, ok := sb.(runtime.WorkDirer); ok {
		if dir := wd.WorkDir(); dir != "" && dir != path.Clean(o.Cwd) {
			rw.Cwd = dir
		}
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
	reg := proxy.Registration{Key: o.Session.Key(), ID: o.Session.ID, Pod: o.Session.PodName(), ClaudeToken: o.ClaudeToken,
		NixbuildToken: o.NixbuildToken, GitTokens: o.GitTokens, Project: o.Project, Credential: "subscription"}
	if !o.Session.Probe {
		reg.Ticket = o.Ticket
	} else {
		reg.ID = ""
	}
	l, err := o.Register(reg)
	if err != nil {
		return nil, "", err
	}
	return l, l.TokenValue(), nil
}

// FunnelServer is the MCP server "funnel" of a session with a role (plan 06): HTTP, through happiest-proxy, with
// the session token.
func FunnelServer(proxyURL, token string) map[string]any {
	return map[string]any{"type": "http", "name": "funnel", "url": proxyURL + "/funnel/mcp",
		"headers": []any{map[string]any{"name": proxy.SessionHeader, "value": token}}}
}

// NixClaim gives the PVC of the /nix store for the session pod (plan 02, "Environments"). The store hides the /nix of
// the session image; thus it is only for the pod when the builder has put the closure of this image into it: the
// builder writes the marker file then. Without the marker, the result is "" (the session starts without the
// environment, but it starts).
func NixClaim(claim, marker string, exists func(path string) bool) string {
	if claim == "" || marker == "" || !exists(marker) {
		return ""
	}
	return claim
}

// GitConfigEnv is the git configuration of the session pod (plan 02, "Git"), as GIT_CONFIG_* variables: the URLs of
// each host go to the route /git/<name>/ of happiest-proxy, and the credential helper gives the session token. No
// credential of a host is in the pod.
func GitConfigEnv(proxyURL string, hosts []proxy.GitHost, name, email string) map[string]string {
	var kv [][2]string
	for _, h := range hosts {
		route := proxyURL + "/git/" + h.Name + "/"
		froms := []string{"https://" + h.Host + "/", "git@" + h.Host + ":", "ssh://git@" + h.Host + "/"}
		if u := h.SSHUser; u != "" && u != "git" {
			froms = append(froms, u+"@"+h.Host+":", "ssh://"+u+"@"+h.Host+"/")
		}
		for _, from := range froms {
			kv = append(kv, [2]string{"url." + route + ".insteadOf", from})
		}
	}
	if len(hosts) > 0 {
		// Without a path: git matches a credential URL with a path only with useHttpPath.
		kv = append(kv, [2]string{"credential." + proxyURL + ".helper",
			`!f() { if test "$1" = get; then echo username=happiest; echo "password=$HAPPIEST_SESSION_TOKEN"; fi; }; f`})
	}
	if name != "" {
		kv = append(kv, [2]string{"user.name", name})
	}
	if email != "" {
		kv = append(kv, [2]string{"user.email", email})
	}
	env := map[string]string{}
	if len(kv) == 0 {
		return env
	}
	env["GIT_CONFIG_COUNT"] = strconv.Itoa(len(kv))
	for i, p := range kv {
		env["GIT_CONFIG_KEY_"+strconv.Itoa(i)] = p[0]
		env["GIT_CONFIG_VALUE_"+strconv.Itoa(i)] = p[1]
	}
	return env
}

// GitTokensFromEnv takes the variables HAPPIEST_GIT_TOKEN_<NAME> out of environ: the result is by lower-case name,
// and unset is called for each variable.
func GitTokensFromEnv(environ []string, unset func(string) error) map[string]string {
	const prefix = "HAPPIEST_GIT_TOKEN_"
	t := map[string]string{}
	for _, kv := range environ {
		k, v, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(k, prefix) || len(k) == len(prefix) {
			continue
		}
		if v = strings.TrimSpace(v); v != "" {
			t[strings.ToLower(strings.TrimPrefix(k, prefix))] = v
		}
		_ = unset(k)
	}
	return t
}
