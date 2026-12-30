package launch

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/scm2342/happiest/internal/proxy"
	"github.com/scm2342/happiest/internal/runtime"
	"github.com/scm2342/happiest/internal/session"
)

// fakeRuntime gives a TCP stream to an in-test "agent" and records Stop.
type fakeRuntime struct {
	agent   func(c net.Conn)
	mu      sync.Mutex
	stopped bool
	req     runtime.Request
	dir     string // the working directory that the sandbox reports (runtime.WorkDirer); "" reports none
}

func (f *fakeRuntime) Start(_ context.Context, req runtime.Request) (runtime.Sandbox, error) {
	f.req = req
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	go func() {
		c, err := l.Accept()
		l.Close()
		if err == nil {
			f.agent(c)
		}
	}()
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		return nil, err
	}
	return &fakeSandbox{f: f, c: c.(*net.TCPConn)}, nil
}

func (f *fakeRuntime) wasStopped() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopped
}

type fakeSandbox struct {
	f *fakeRuntime
	c *net.TCPConn
}

func (s *fakeSandbox) WorkDir() string { return s.f.dir }

func (s *fakeSandbox) Stream() runtime.Stream { return s.c }
func (s *fakeSandbox) Stop(context.Context) error {
	s.f.mu.Lock()
	s.f.stopped = true
	s.f.mu.Unlock()
	return s.c.Close()
}

func realProxy(t *testing.T) (*proxy.Registry, Registrar) {
	t.Helper()
	reg := proxy.NewRegistry(slog.New(slog.NewTextHandler(io.Discard, nil)))
	sock := filepath.Join(t.TempDir(), "p.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() { _ = reg.Serve(l) }()
	return reg, func(r proxy.Registration) (Lease, error) { return proxy.Register(sock, r) }
}

func opts(rt runtime.Runtime, r Registrar) Options {
	return Options{Runtime: rt, Register: r, Session: session.Session{ID: "S1", User: "u"}, Cwd: "/workspaces/p",
		ProxyURL: "http://10.0.0.5:7001", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestSessionRoundTrip(t *testing.T) {
	reg, register := realProxy(t)
	var got []string
	rt := &fakeRuntime{agent: func(c net.Conn) { // reads until EOF, answers each line, then closes
		in := bufio.NewScanner(c)
		for in.Scan() {
			got = append(got, in.Text())
			_, _ = c.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n"))
		}
		c.Close()
	}}
	stdin := strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"/workspaces/p","mcpServers":[{"type":"http","name":"h","url":"http://127.0.0.1:4242/mcp","headers":[]}]}}` + "\n")
	var stdout strings.Builder
	code, err := Run(context.Background(), opts(rt, register), stdin, &stdout)
	if err != nil || code != 0 {
		t.Fatalf("Run = %d %v", code, err)
	}
	if len(got) != 2 || !strings.Contains(got[1], `"url":"http://10.0.0.5:7001/mcp/S1-`) &&
		!strings.Contains(got[1], `"url":"http://10.0.0.5:7001/mcp/`+session.Session{ID: "S1"}.Key()+`/4242/mcp"`) {
		t.Fatalf("agent got %v", got)
	}
	if !strings.Contains(got[1], proxy.SessionHeader) {
		t.Fatalf("no session header: %s", got[1])
	}
	if strings.Count(stdout.String(), "\n") != 2 {
		t.Fatalf("stdout %q", stdout.String())
	}
	if !rt.wasStopped() {
		t.Fatal("sandbox not stopped")
	}
	tok := rt.req.Env["HAPPIEST_SESSION_TOKEN"]
	if tok == "" || rt.req.Env["HAPPIEST_PROXY_URL"] != "http://10.0.0.5:7001" ||
		rt.req.Env["ANTHROPIC_BASE_URL"] != "http://10.0.0.5:7001/model" || rt.req.Env["CLAUDE_CODE_OAUTH_TOKEN"] != tok {
		t.Fatalf("env %v", rt.req.Env)
	}
	// The lease ended with the session: the token no longer works.
	for i := 0; i < 100 && reg.HasPod(rt.req.Session.PodName()); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if _, ok := reg.Lookup(tok); ok {
		t.Fatal("token still registered after the session")
	}
}

func TestSignalStopsAtOnce(t *testing.T) {
	_, register := realProxy(t)
	rt := &fakeRuntime{agent: func(c net.Conn) { _, _ = io.Copy(io.Discard, c) }}
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	defer pw.Close()
	res := make(chan int, 1)
	go func() {
		code, _ := Run(ctx, opts(rt, register), pr, io.Discard)
		res <- code
	}()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	cancel()
	select {
	case code := <-res:
		if code != ExitSignal || !rt.wasStopped() || time.Since(start) > 500*time.Millisecond {
			t.Fatalf("code %d stopped %v after %s", code, rt.wasStopped(), time.Since(start))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestNoProxyNoStart(t *testing.T) {
	rt := &fakeRuntime{agent: func(c net.Conn) {}}
	o := opts(rt, func(proxy.Registration) (Lease, error) {
		return proxy.Register("/nonexistent.sock", proxy.Registration{})
	})
	code, err := Run(context.Background(), o, strings.NewReader(""), io.Discard)
	if code != 1 || err == nil || rt.req.Session.ID != "" {
		t.Fatalf("code %d err %v started %v", code, err, rt.req.Session.ID != "")
	}
}

// Question 49: the token for the build machines (HAPPIEST_NIXBUILD_TOKEN) goes to the proxy, not to the session pod.
func TestNixbuildTokenGoesToTheProxy(t *testing.T) {
	var reg proxy.Registration
	register := func(r proxy.Registration) (Lease, error) {
		reg = r
		return nil, errors.New("stop here")
	}
	o := opts(&fakeRuntime{}, register)
	o.NixbuildToken = "nbt-saved"
	_, _ = Run(context.Background(), o, strings.NewReader(""), io.Discard)
	if reg.NixbuildToken != "nbt-saved" {
		t.Fatalf("registration: %+v", reg)
	}
	for k, v := range o.Env {
		if strings.Contains(v, "nbt-saved") {
			t.Fatalf("the token is in the env of the session pod: %s", k)
		}
	}
}

// ADR-0014: the launcher gives the Claude token (a Happier saved secret in its environment) to the proxy with the
// registration, not to the session pod.
func TestClaudeTokenGoesToTheProxy(t *testing.T) {
	var reg proxy.Registration
	register := func(r proxy.Registration) (Lease, error) {
		reg = r
		return nil, errors.New("stop here")
	}
	o := opts(&fakeRuntime{}, register)
	o.ClaudeToken = "sk-ant-oat01-saved"
	_, _ = Run(context.Background(), o, strings.NewReader(""), io.Discard)
	if reg.ClaudeToken != "sk-ant-oat01-saved" {
		t.Fatalf("registration: %+v", reg)
	}
	for k, v := range o.Env {
		if strings.Contains(v, "oat01") {
			t.Fatalf("the token is in the env of the session pod: %s", k)
		}
	}
}

func TestNixClaimNeedsTheMarker(t *testing.T) {
	has := func(p string) bool { return p == "/nix-user/var/happiest/seeded/abc" }
	cases := []struct{ claim, marker, want string }{
		{"happiest-nix-u", "/nix-user/var/happiest/seeded/abc", "happiest-nix-u"},
		{"happiest-nix-u", "/nix-user/var/happiest/seeded/old", ""},
		{"happiest-nix-u", "", ""},
		{"", "/nix-user/var/happiest/seeded/abc", ""},
	}
	for _, c := range cases {
		if got := NixClaim(c.claim, c.marker, has); got != c.want {
			t.Errorf("NixClaim(%q, %q) = %q, want %q", c.claim, c.marker, got, c.want)
		}
	}
}

func TestGitConfigEnv(t *testing.T) {
	env := GitConfigEnv("http://10.0.0.5:7001", []proxy.GitHost{{Name: "gitlab", Host: "gitlab.com"},
		{Name: "gitea", Host: "git.example", SSHUser: "gitea"}}, "Sven", "s@example.org")
	got := map[string]string{}
	for i := 0; ; i++ {
		k, ok := env["GIT_CONFIG_KEY_"+strconv.Itoa(i)]
		if !ok {
			break
		}
		got[k+"="+env["GIT_CONFIG_VALUE_"+strconv.Itoa(i)]] = "x"
	}
	if env["GIT_CONFIG_COUNT"] != strconv.Itoa(len(got)) {
		t.Fatalf("count %s, %d pairs", env["GIT_CONFIG_COUNT"], len(got))
	}
	for _, want := range []string{
		"url.http://10.0.0.5:7001/git/gitlab/.insteadOf=https://gitlab.com/",
		"url.http://10.0.0.5:7001/git/gitlab/.insteadOf=git@gitlab.com:",
		"url.http://10.0.0.5:7001/git/gitea/.insteadOf=git@git.example:",
		"url.http://10.0.0.5:7001/git/gitea/.insteadOf=gitea@git.example:",
		"url.http://10.0.0.5:7001/git/gitea/.insteadOf=ssh://gitea@git.example/",
		"user.name=Sven",
		"user.email=s@example.org",
	} {
		if got[want] == "" {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	for k := range got {
		if strings.Contains(k, "token") && !strings.Contains(k, "HAPPIEST_SESSION_TOKEN") {
			t.Errorf("a token in the git configuration: %s", k)
		}
	}
	if e := GitConfigEnv("http://p", nil, "", ""); len(e) != 0 {
		t.Errorf("no hosts, no author: %v", e)
	}
}

func TestGitTokensFromEnv(t *testing.T) {
	var unset []string
	got := GitTokensFromEnv([]string{"HAPPIEST_GIT_TOKEN_GITLAB=glpat-1", "HAPPIEST_GIT_TOKEN_GITEA= sven:t ",
		"HAPPIEST_GIT_TOKEN_=x", "PATH=/bin"}, func(k string) error { unset = append(unset, k); return nil })
	if len(got) != 2 || got["gitlab"] != "glpat-1" || got["gitea"] != "sven:t" {
		t.Fatalf("tokens %v", got)
	}
	if len(unset) != 2 {
		t.Fatalf("unset %v", unset)
	}
}

// Question 80: the service gives the role (proxy.Registry.Bind), from the ticket of the dispatcher or from the
// project; the launcher sends the ticket and adds the MCP server "funnel" only for a session with a role.
func TestRoleAndFunnelServer(t *testing.T) {
	reg, register := realProxy(t)
	var binds []string
	reg.Bind = func(session, project, ticket string) string {
		binds = append(binds, session+"|"+project+"|"+ticket)
		switch {
		case project == "":
			return ""
		case ticket == "tk":
			return "implementer"
		case ticket == "":
			return "inbox"
		}
		return ""
	}
	reg.Model = func(session string) string { return "opus" }
	runs := 0
	var env map[string]string
	run := func(o Options) (proxy.Registration, []string) {
		t.Helper()
		runs++
		o.Session = session.Session{ID: fmt.Sprintf("S%d", runs), User: "u"}
		var got []string
		rt := &fakeRuntime{agent: func(c net.Conn) {
			in := bufio.NewScanner(c)
			for in.Scan() {
				got = append(got, in.Text())
				_, _ = c.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n"))
			}
			c.Close()
		}}
		var entries []proxy.Registration
		reg.OnRegister = func(e *proxy.Entry) { entries = append(entries, e.Registration) }
		o.Runtime = rt
		stdin := strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"/workspaces/p","mcpServers":[]}}` + "\n")
		var stdout strings.Builder
		if code, err := Run(context.Background(), o, stdin, &stdout); err != nil || code != 0 {
			t.Fatalf("Run = %d %v", code, err)
		}
		env = rt.req.Env
		var e proxy.Registration
		if len(entries) > 0 {
			e = entries[0]
		}
		return e, got
	}
	funnelIn := func(got []string) bool { return len(got) == 1 && strings.Contains(got[0], `"name":"funnel"`) }

	o := opts(nil, register)
	o.Ticket, o.Project = "tk", "p"
	e, got := run(o)
	if e.Role != "implementer" || e.Ticket != "" || e.Project != "p" || e.Credential != "subscription" {
		t.Fatalf("a session with a ticket: registration %+v", e)
	}
	if !funnelIn(got) || !strings.Contains(got[0], "http://10.0.0.5:7001/funnel/mcp") {
		t.Fatalf("a session with a ticket: agent got %v", got)
	}
	if env["ANTHROPIC_MODEL"] != "opus" {
		t.Fatalf("the model of the role is not in the sandbox: %v", env["ANTHROPIC_MODEL"])
	}

	o.Ticket = ""
	if e, got = run(o); e.Role != "inbox" || !funnelIn(got) {
		t.Fatalf("a session of the user in a project: %+v %v", e, got)
	}

	o.Project = ""
	if e, got = run(o); e.Role != "" || funnelIn(got) {
		t.Fatalf("a session outside a project: %+v %v", e, got)
	}
	if _, ok := env["ANTHROPIC_MODEL"]; ok {
		t.Fatalf("a session without a role got a model: %v", env)
	}

	// A probe registers without an ID: the proxy does not ask the service, and the probe gets no server.
	n := len(binds)
	o.Project, o.Ticket = "p", "tk"
	o.Session = session.Session{ID: "123-probe", User: "u", Probe: true}
	var got2 []string
	rt := &fakeRuntime{agent: func(c net.Conn) {
		in := bufio.NewScanner(c)
		for in.Scan() {
			got2 = append(got2, in.Text())
			_, _ = c.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n"))
		}
		c.Close()
	}}
	o.Runtime = rt
	var stdout strings.Builder
	if code, err := Run(context.Background(), o, strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"mcpServers":[]}}`+"\n"), &stdout); err != nil || code != 0 {
		t.Fatalf("probe Run = %d %v", code, err)
	}
	if len(binds) != n || len(got2) != 1 || strings.Contains(got2[0], "funnel") {
		t.Fatalf("probe: binds %v, agent got %v", binds[n:], got2)
	}
}

// A session directory outside a workspace (the home of the daemon, /home/happier): the sandbox works in /tmp. The
// agent must get /tmp as the cwd too, else claude-agent-acp refuses the session ("cwd does not exist", dc1,
// 2026-12-06).
func TestCwdOutside(t *testing.T) {
	_, register := realProxy(t)
	var got []string
	rt := &fakeRuntime{dir: "/tmp", agent: func(c net.Conn) {
		in := bufio.NewScanner(c)
		for in.Scan() {
			got = append(got, in.Text())
			_, _ = c.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n"))
		}
		c.Close()
	}}
	o := opts(rt, register)
	o.Cwd = "/home/happier"
	stdin := strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/home/happier","mcpServers":[]}}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"session/load","params":{"sessionId":"x","cwd":"/home/happier","mcpServers":[]}}` + "\n" +
			`{"jsonrpc":"2.0","id":3,"method":"session/prompt","params":{"sessionId":"x","prompt":[{"type":"text","text":"/home/happier"}]}}` + "\n")
	var stdout strings.Builder
	if code, err := Run(context.Background(), o, stdin, &stdout); err != nil || code != 0 {
		t.Fatalf("Run = %d %v", code, err)
	}
	if len(got) != 3 || !strings.Contains(got[0], `"cwd":"/tmp"`) || !strings.Contains(got[1], `"cwd":"/tmp"`) {
		t.Fatalf("agent got %v", got)
	}
	if !strings.Contains(got[2], `"text":"/home/happier"`) {
		t.Fatalf("a prompt was changed: %s", got[2])
	}
}

// A session in a workspace: the cwd stays as Happier gave it.
func TestCwdInside(t *testing.T) {
	_, register := realProxy(t)
	var got []string
	rt := &fakeRuntime{dir: "/workspaces/p", agent: func(c net.Conn) {
		in := bufio.NewScanner(c)
		for in.Scan() {
			got = append(got, in.Text())
			_, _ = c.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n"))
		}
		c.Close()
	}}
	stdin := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/workspaces/p","mcpServers":[]}}` + "\n")
	var stdout strings.Builder
	if code, err := Run(context.Background(), opts(rt, register), stdin, &stdout); err != nil || code != 0 {
		t.Fatalf("Run = %d %v", code, err)
	}
	if len(got) != 1 || !strings.Contains(got[0], `"cwd":"/workspaces/p"`) {
		t.Fatalf("agent got %v", got)
	}
}
