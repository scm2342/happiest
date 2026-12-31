package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/scm2342/happiest/internal/funnel"
	"github.com/scm2342/happiest/internal/funnelsrv"
)

// funnelEnv is a registry, a real happiest-funnel on a Unix socket, and the routes of the proxy.
type funnelEnv struct {
	t     *testing.T
	reg   *Registry
	sock  string
	svc   *funnel.Service
	srv   *httptest.Server
	fl    *Funnel
	human funnel.Caller
}

func newFunnelEnv(t *testing.T) *funnelEnv {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	reg, sock := startRegistry(t)
	dir := t.TempDir()
	svc := funnel.New(filepath.Join(dir, "state"), nil)
	human := funnel.Caller{User: "u", Session: "terminal", Role: funnel.RoleHuman, Project: "p1"}
	if err := svc.Init(human, "p1", "u"); err != nil {
		t.Fatal(err)
	}
	// These tests give a session more than one task: no limit for the implementer (the default is 1).
	if err := svc.ConfigSet(human, "roles.implementer.tasks_per_session", "0"); err != nil {
		t.Fatal(err)
	}
	fs := &funnelsrv.Server{Svc: svc, Log: quiet()}
	fsock := filepath.Join(dir, "funnel.sock")
	l, err := net.Listen("unix", fsock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: fs.SessionHandler()}
	go func() { _ = hs.Serve(l) }()
	t.Cleanup(func() { hs.Close() })
	fl := &Funnel{Socket: fsock, User: "u", Registry: reg, Log: quiet(), SyncEvery: 50 * time.Millisecond}
	fl.Attach()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go fl.Run(ctx)
	srv := httptest.NewServer(HandlerAll(reg, nil, nil, fl, quiet()))
	t.Cleanup(srv.Close)
	return &funnelEnv{t: t, reg: reg, sock: sock, svc: svc, srv: srv, fl: fl, human: human}
}

// register registers a session as a launcher would (question 80): a worker role through a ticket of the service,
// the role inbox as a session of the user in the project (no ticket), "" outside a project.
func (e *funnelEnv) register(id, role string) *Lease {
	e.t.Helper()
	reg := Registration{Key: "k-" + id, ID: id, Pod: "hl-u-" + id, Project: "p1"}
	switch role {
	case "":
		reg.Project = ""
	case funnel.RoleInbox:
	default:
		tk, err := e.svc.MakeTicket(e.human, role)
		if err != nil {
			e.t.Fatal(err)
		}
		reg.Ticket = tk
	}
	l, err := Register(e.sock, reg)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { l.Close() })
	return l
}

func (e *funnelEnv) post(path, token string, body any, headers map[string]string) (int, string) {
	e.t.Helper()
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", e.srv.URL+path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set(SessionHeader, token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// tool calls an MCP tool and gives the text of the result and isError.
func (e *funnelEnv) tool(token, name string, args any, headers map[string]string) (string, bool) {
	e.t.Helper()
	code, body := e.post("/funnel/mcp", token, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args}}, headers)
	if code != 200 {
		e.t.Fatalf("%s: HTTP %d %s", name, code, body)
	}
	var r struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil || len(r.Result.Content) == 0 {
		e.t.Fatalf("%s: %s", name, body)
	}
	return r.Result.Content[0].Text, r.Result.IsError
}

func (e *funnelEnv) ready(title, role string) string {
	e.t.Helper()
	task, err := e.svc.CreateTask(e.human, funnel.TaskSpec{Title: title, Role: role, Acceptance: []string{"ok"}})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.svc.MarkReady(e.human, task.ID, nil); err != nil {
		e.t.Fatal(err)
	}
	return task.ID
}

func TestFunnelRoutes(t *testing.T) {
	e := newFunnelEnv(t)
	t1 := e.ready("first", funnel.RoleImplementer)
	t2 := e.ready("second", funnel.RoleImplementer)
	impl := e.register("S-impl", funnel.RoleImplementer)
	ver := e.register("S-ver", funnel.RoleVerifier)
	plain := e.register("S-plain", "")

	// tools/list: only the tools of the role.
	_, body := e.post("/funnel/mcp", impl.Token, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}, nil)
	if !strings.Contains(body, `"next_item"`) || strings.Contains(body, `"approve"`) || strings.Contains(body, `"answer"`) {
		t.Fatalf("tools of the implementer: %s", body)
	}

	// Claim, heartbeat, a blocking ask parks the first task and gives the second.
	text, isErr := e.tool(impl.Token, "next_item", map[string]any{}, nil)
	if isErr || !strings.Contains(text, t1) {
		t.Fatalf("next_item: %s", text)
	}
	if text, isErr = e.tool(impl.Token, "heartbeat", map[string]any{"task": t1}, nil); isErr {
		t.Fatalf("heartbeat: %s", text)
	}
	text, isErr = e.tool(impl.Token, "ask", map[string]any{"item": t1, "question": "which?", "options": []string{"a", "b"},
		"guess": "a", "blocking": true}, nil)
	if isErr || !strings.Contains(text, t2) {
		t.Fatalf("blocking ask did not give the second task: %s", text)
	}
	if text, isErr = e.tool(impl.Token, "heartbeat", map[string]any{"task": t2}, nil); isErr {
		t.Fatalf("heartbeat t2: %s", text)
	}
	if text, isErr = e.tool(impl.Token, "submit", map[string]any{"task": t2, "branch": "happiest/" + t2,
		"commit": "abc1234def", "tests": "go test ok"}, nil); isErr {
		t.Fatalf("submit: %s", text)
	}
	// A tool outside the `may` list is refused by the service.
	if text, isErr = e.tool(impl.Token, "approve", map[string]any{"task": t2, "commit": "abc1234def"}, nil); !isErr ||
		!strings.Contains(text, "refused") {
		t.Fatalf("approve of an implementer: %v %s", isErr, text)
	}
	// Forged identity headers do not change the role.
	if text, isErr = e.tool(impl.Token, "approve", map[string]any{"task": t2, "commit": "abc1234def"},
		map[string]string{funnel.HeaderRole: "verifier", funnel.HeaderSession: "S-ver", "x-happiest-role": "human"}); !isErr {
		t.Fatalf("a forged role was accepted: %s", text)
	}
	// The verifier approves and integrates.
	if text, isErr = e.tool(ver.Token, "next_item", map[string]any{}, nil); isErr || !strings.Contains(text, t2) {
		t.Fatalf("verifier next_item: %s", text)
	}
	if text, isErr = e.tool(ver.Token, "approve", map[string]any{"task": t2, "commit": "abc1234def"}, nil); isErr {
		t.Fatalf("approve: %s", text)
	}
	if text, isErr = e.tool(ver.Token, "integrated", map[string]any{"task": t2, "commit": "fff0000aaa"}, nil); isErr {
		t.Fatalf("integrated: %s", text)
	}
	v, err := e.svc.GetItem(e.human, t2)
	if err != nil || v.(funnel.Task).State != funnel.StateDone {
		t.Fatalf("t2 is not done: %+v %v", v, err)
	}

	// A session without a role gets no MCP server, and an empty hook answer.
	if code, _ := e.post("/funnel/mcp", plain.Token, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"},
		nil); code != http.StatusForbidden {
		t.Fatalf("a session without a role reached the MCP server: %d", code)
	}
	if code, body := e.post("/funnel/hook/Stop", plain.Token, map[string]any{}, nil); code != 200 ||
		strings.TrimSpace(body) != "{}" {
		t.Fatalf("hook of a session without a role: %d %s", code, body)
	}
	if code, body := e.post("/funnel/hook/SessionStart", plain.Token, map[string]any{}, nil); code != 200 ||
		!strings.Contains(body, "additionalContext") || !strings.Contains(body, "happiest-funnel init") {
		t.Fatalf("the start hook of a session without a role: %d %s", code, body)
	}
	// No token, a wrong token.
	if code, _ := e.post("/funnel/mcp", "", map[string]any{}, nil); code != http.StatusForbidden {
		t.Fatalf("no token: %d", code)
	}
	if code, _ := e.post("/funnel/hook/Stop", "bogus", map[string]any{}, nil); code != http.StatusForbidden {
		t.Fatalf("a wrong token: %d", code)
	}

	// The hooks of a session with a role.
	_, body = e.post("/funnel/hook/SessionStart", impl.Token, map[string]any{}, nil)
	if !strings.Contains(body, "additionalContext") || !strings.Contains(body, "implementer") {
		t.Fatalf("SessionStart: %s", body)
	}
	_, body = e.post("/funnel/hook/Stop", ver.Token, map[string]any{}, nil)
	if strings.Contains(body, "block") {
		t.Fatalf("Stop of a verifier without work: %s", body)
	}
}

func TestFunnelRegistration(t *testing.T) {
	e := newFunnelEnv(t)
	roleOf := func(l *Lease) string {
		t.Helper()
		en, ok := e.reg.Lookup(l.Token)
		if !ok {
			t.Fatal("not registered")
		}
		return en.Role
	}
	// A role that the launcher sends is ignored (question 80): outside a project no role, in a project inbox.
	l1, err := Register(e.sock, Registration{Key: "k1", ID: "S1", Pod: "hl-u-1", Role: "human"})
	if err != nil || roleOf(l1) != "" || l1.Role != "" {
		t.Fatalf("a role of the launcher outside a project: %v %q", err, l1.Role)
	}
	defer l1.Close()
	l2, err := Register(e.sock, Registration{Key: "k2", ID: "S2", Pod: "hl-u-2", Role: funnel.RoleVerifier, Project: "p1"})
	if err != nil || roleOf(l2) != funnel.RoleInbox || l2.Role != funnel.RoleInbox {
		t.Fatalf("a role of the launcher in a project: %v %q", err, l2.Role)
	}
	defer l2.Close()
	// A forged ticket gives no role (not inbox).
	l4, err := Register(e.sock, Registration{Key: "k4", ID: "S4", Pod: "hl-u-4", Project: "p1", Ticket: "forged"})
	if err != nil || roleOf(l4) != "" {
		t.Fatalf("a forged ticket: %v %q", err, roleOf(l4))
	}
	defer l4.Close()
	// A ticket gives its role, and the registry does not keep the ticket.
	l5 := e.register("S5", funnel.RoleImplementer)
	if roleOf(l5) != funnel.RoleImplementer || l5.Role != funnel.RoleImplementer {
		t.Fatalf("a ticket: %q", roleOf(l5))
	}
	if en, _ := e.reg.Lookup(l5.Token); en.Ticket != "" {
		t.Fatal("the registry keeps the ticket")
	}
	if _, err := Register(e.sock, Registration{Key: "k3", ID: "S3", Pod: "hl-u-3", Credential: "api-key"}); err == nil {
		t.Fatal("the credential kind api-key was registered (step F2b)")
	}
	probe := e.register("", funnel.RoleImplementer) // a capability probe: no role
	if code, _ := e.post("/funnel/mcp", probe.Token, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"},
		nil); code != http.StatusForbidden {
		t.Fatalf("a probe reached the MCP server: %d", code)
	}
}

// The model of a role (the tool set_model) reaches the launcher with the answer of the registration.
func TestFunnelModelOfTheRole(t *testing.T) {
	e := newFunnelEnv(t)
	if l := e.register("S1", funnel.RoleImplementer); l.ModelValue() != "" {
		t.Fatalf("no model is set: %q", l.ModelValue())
	}
	if _, err := e.svc.SetModel(e.human, funnel.RoleImplementer, "opus"); err != nil {
		t.Fatal(err)
	}
	l2 := e.register("S2", funnel.RoleImplementer)
	if l2.ModelValue() != "opus" {
		t.Fatalf("the model of the implementer: %q", l2.ModelValue())
	}
	if l := e.register("S3", funnel.RoleInbox); l.ModelValue() != "" {
		t.Fatalf("the model of the inbox: %q", l.ModelValue())
	}
	// A session without a role gets no model.
	if _, err := e.svc.SetModel(e.human, "all", "opus"); err != nil {
		t.Fatal(err)
	}
	if l := e.register("S4", ""); l.ModelValue() != "" {
		t.Fatalf("a session outside a project: %q", l.ModelValue())
	}
	// A later session gets the model of that time.
	if _, err := e.svc.SetModel(e.human, funnel.RoleImplementer, "default"); err != nil {
		t.Fatal(err)
	}
	l2.Close()
	if l := e.register("S5", funnel.RoleImplementer); l.ModelValue() != "" {
		t.Fatalf("after default: %q", l.ModelValue())
	}
}

func TestFunnelLeaseAfterProxyRestart(t *testing.T) {
	e := newFunnelEnv(t)
	t1 := e.ready("first", funnel.RoleImplementer)
	impl := e.register("S-impl", funnel.RoleImplementer)
	if text, isErr := e.tool(impl.Token, "next_item", map[string]any{}, nil); isErr || !strings.Contains(text, t1) {
		t.Fatalf("next_item: %s", text)
	}
	// The registration goes away (as when the proxy restarts): the service gets "gone", or the next sync.
	impl.Close()
	waitFor(t, func() bool { return len(e.reg.SessionIDs()) == 0 })
	time.Sleep(200 * time.Millisecond) // the event and a sync reach the service
	if err := e.svc.SyncAll(e.reg.SessionIDs()); err != nil {
		t.Fatal(err)
	}
	v, _ := e.svc.GetItem(e.human, t1)
	if v.(funnel.Task).Lease == nil {
		t.Fatal("the lease ended at once; it must get the grace time")
	}
}

func TestRoleMCPTools(t *testing.T) {
	reg, sock := startRegistry(t)
	reg.MCPTools = map[string]bool{"change_title": true, "session_list": true}
	reg.RoleMCPTools = map[string]bool{"change_title": true}
	var got []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, string(b))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
	}))
	defer upstream.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "http://"))
	srv := httptest.NewServer(Handler(reg, nil, quiet()))
	defer srv.Close()
	call := func(l *Lease, key, tool string) string {
		if err := l.PermitPort(atoi(port)); err != nil {
			t.Fatal(err)
		}
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `"}}`
		req, _ := http.NewRequest("POST", srv.URL+"/mcp/"+key+"/"+port+"/", strings.NewReader(body))
		req.Header.Set(SessionHeader, l.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	reg.Bind = func(session, _, _ string) string { // the service (question 80)
		if session == "SR" {
			return funnel.RoleImplementer
		}
		return ""
	}
	plain, _ := Register(sock, Registration{Key: "kp", ID: "SP", Pod: "hl-u-p"})
	defer plain.Close()
	role, _ := Register(sock, Registration{Key: "kr", ID: "SR", Pod: "hl-u-r", Project: "p1"})
	defer role.Close()
	if out := call(plain, "kp", "session_list"); strings.Contains(out, "not permitted") {
		t.Fatalf("a session without a role: %s", out)
	}
	if out := call(role, "kr", "session_list"); !strings.Contains(out, "not permitted") {
		t.Fatalf("a session with a role called session_list: %s", out)
	}
	if out := call(role, "kr", "change_title"); !strings.Contains(out, "not permitted") {
		t.Fatalf("a session of an agent replaced the title of the dispatcher: %s", out)
	}
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

// The dispatcher (step F3) needs the role and the project of each session, and the refusals of the model limits.
func TestFunnelEventsForTheDispatcher(t *testing.T) {
	e := newFunnelEnv(t)
	e.register("S-v", funnel.RoleVerifier)
	view := func() funnel.DispatchView {
		v, err := e.svc.DispatchView(e.human)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	waitFor(t, func() bool {
		for _, s := range view().Sessions {
			if s.ID == "S-v" && s.Role == funnel.RoleVerifier && s.Registered {
				return true
			}
		}
		return false
	})
	until := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	model := &Model{Registry: e.reg, Paths: DefaultModelPaths, Log: quiet(), Limits: Limits{PerDay: 1},
		Now: func() time.Time { return until.Add(-time.Hour) }}
	var gotReason string
	var gotUntil time.Time
	model.OnLimit = func(reason string, en *Entry, u time.Time) {
		gotReason, gotUntil = reason, u
		e.fl.Limit(reason, en, u)
	}
	lease := e.register("S-i", funnel.RoleImplementer)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("POST", "/model/v1/messages", strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+lease.Token)
		model.ServeHTTP(httptest.NewRecorder(), req)
	}
	if gotReason != "limit_day" || !gotUntil.Equal(until) {
		t.Fatalf("OnLimit: %q %v", gotReason, gotUntil)
	}
	// The service gets the refusal: the dispatcher stops until the end of the day.
	waitFor(t, func() bool { return view().ModelLimitUntil.Equal(until) })
}

// An instance without the work funnel (funnel.enable false) has the same session image, with the hooks. The proxy
// answers each hook with {}: no context, and the stop is permitted, without an error in the session.
func TestHookWithoutFunnel(t *testing.T) {
	reg, _ := startRegistry(t)
	front := httptest.NewServer(HandlerAll(reg, nil, nil, nil, quiet()))
	t.Cleanup(front.Close)
	for _, ev := range []string{"SessionStart", "Stop"} {
		resp, err := http.Post(front.URL+"/funnel/hook/"+ev, "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || strings.TrimSpace(string(b)) != "{}" {
			t.Fatalf("%s: %d %q", ev, resp.StatusCode, b)
		}
	}
}

// The start of a session gets the text about its sandbox, made from the configuration of the proxy: without the
// work funnel, without a role, and after the brief of a role.
func TestSessionStartTellsAboutTheSandbox(t *testing.T) {
	hook := func(url, token string) string {
		t.Helper()
		req, _ := http.NewRequest("POST", url+"/funnel/hook/SessionStart", strings.NewReader(`{}`))
		req.Header.Set(SessionHeader, token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			H struct {
				Event string `json:"hookEventName"`
				Ctx   string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != 200 {
			t.Fatalf("%d %v", resp.StatusCode, err)
		}
		if out.H.Ctx != "" && out.H.Event != "SessionStart" {
			t.Fatalf("event %q", out.H.Event)
		}
		return out.H.Ctx
	}
	git := &Git{Hosts: []GitHost{{Name: "a", Host: "git-a.example"}, {Name: "b", Host: "git-b.example"}}, PushPrefix: "refs/heads/agents/"}
	git.SetGitTokens(map[string]string{"a": "tok"})
	gate := &Gate{Machines: []BuildMachine{{Host: "m", Features: []string{"kvm", "nixos-test"}, AllBuilds: true}},
		Workspaces: []string{"p1"}, MaxParallel: 3}
	about := &About{Git: git, Gate: gate, Notes: "The build machine is the host itself."}

	// With the work funnel.
	e := newFunnelEnv(t)
	e.reg.About = about
	inbox, plain := e.register("s-inbox", funnel.RoleInbox), e.register("s-plain", "")
	ctx := hook(e.srv.URL, inbox.Token)
	for _, want := range []string{"Your role: inbox", "About this sandbox", "git-a.example (with the token of the user)",
		"git-b.example (no token of the user", `"agents/"`, "each build of this workspace runs on a build machine",
		"kvm, nixos-test", "At most 3 builds", "The build machine is the host itself."} {
		if !strings.Contains(ctx, want) {
			t.Errorf("a session with a role: no %q in:\n%s", want, ctx)
		}
	}
	if strings.Index(ctx, "Your role: inbox") > strings.Index(ctx, "About this sandbox") {
		t.Error("the brief of the role is not first")
	}
	ctx = hook(e.srv.URL, plain.Token)
	// The session without a role is in no workspace of the list.
	if !strings.Contains(ctx, funnel.NoRoleContext) || !strings.Contains(ctx, "this workspace is not on its list") {
		t.Errorf("a session without a role:\n%s", ctx)
	}

	// Without the work funnel, and without a build gate and a git host.
	reg, sock := startRegistry(t)
	reg.About = &About{}
	front := httptest.NewServer(HandlerAll(reg, nil, nil, nil, quiet()))
	t.Cleanup(front.Close)
	lease, err := Register(sock, Registration{Key: "k", ID: "S", Pod: "p"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lease.Close() })
	ctx = hook(front.URL, lease.Token)
	if !strings.Contains(ctx, "no git host is configured") || !strings.Contains(ctx, "a pod without KVM") ||
		strings.Contains(ctx, "Notes of the operator") {
		t.Errorf("without the funnel:\n%s", ctx)
	}
	if ctx = hook(front.URL, "nope"); ctx != "" {
		t.Errorf("a caller without a session got the text: %q", ctx)
	}
}

// Question 69: the proxy asks the service whether a session had a role, also after the session ended.
func TestFunnelSessionRole(t *testing.T) {
	e := newFunnelEnv(t)
	impl := e.register("S-impl", funnel.RoleImplementer)
	plain := e.register("S-plain", "")
	defer plain.Close()
	impl.Close()
	if e.reg.SessionRole == nil {
		t.Fatal("Attach did not set SessionRole")
	}
	ctx := context.Background()
	for id, want := range map[string]string{"S-impl": funnel.RoleImplementer, "S-im": funnel.RoleImplementer, "S-plain": ""} {
		got, err := e.reg.SessionRole(ctx, id)
		if err != nil || got != want {
			t.Errorf("SessionRole(%q) = %q, %v; want %q", id, got, err, want)
		}
	}
	// Question 80: the proxy asks whether a workspace is a project (a spawn there is refused).
	if e.reg.IsProject == nil {
		t.Fatal("Attach did not set IsProject")
	}
	for ws, want := range map[string]bool{"p1": true, "other": false} {
		got, err := e.reg.IsProject(ctx, ws)
		if err != nil || got != want {
			t.Errorf("IsProject(%q) = %v, %v; want %v", ws, got, err, want)
		}
	}
}
