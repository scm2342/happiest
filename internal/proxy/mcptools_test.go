package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The table of the MCP tools of Happier (plan 02, "MCP"; questions 38 and 69): each tool of Happier 0.2.28 has a
// class, and the examples of plan 02 are in their class.
func TestMCPToolTable(t *testing.T) {
	want := map[string]string{
		"change_title":                classNone,
		"session_list":                classNone,
		"session_transcript_get":      classRead,
		"session_spawn_new":           classSpawn,
		"execution_run_start":         classSpawn,
		"review_start":                classSpawn,
		"subagents_delegate_start":    classSpawn,
		"session_message_send":        classControl,
		"session_permission_respond":  classControl,
		"session_user_action_answer":  classControl,
		"session_stop":                classControl,
		"session_permission_mode_set": classControl,
		"action_execute":              classRefused,
		"execution_run_action":        classRefused,
		"session_target_primary_set":  classRefused,
		"session_target_tracked_set":  classRefused,
	}
	for name, class := range want {
		if got := happierTools[name].class; got != class {
			t.Errorf("%s: class %q, want %q", name, got, class)
		}
	}
	names := HappierToolNames()
	if len(names) != 67 || !slices.IsSorted(names) {
		t.Fatalf("HappierToolNames: %d names (want 67, sorted)", len(names))
	}
	for _, n := range names {
		switch happierTools[n].class {
		case classNone, classRead, classControl, classSpawn, classRefused:
		default:
			t.Errorf("%s: unknown class %q", n, happierTools[n].class)
		}
	}
}

// mcpEnv is a fake MCP server of Happier behind the route /mcp, with three registered sessions: "me" (the caller,
// without a role), "worker-session-1" (role implementer) and "other-session" (no role).
type mcpEnv struct {
	t      *testing.T
	front  *httptest.Server
	port   int
	token  string
	mu     sync.Mutex
	bodies []string
}

func newMCPEnv(t *testing.T, setup func(*Registry), callerRole string) *mcpEnv {
	t.Helper()
	e := &mcpEnv{t: t}
	tools := `{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"change_title"},{"name":"session_list"},` +
		`{"name":"action_execute"},{"name":"not_a_happier_tool"},{"name":"session_spawn_new"}]}}`
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(string(b), `"tools/list"`) {
			_, _ = io.WriteString(w, tools)
			return
		}
		e.mu.Lock()
		e.bodies = append(e.bodies, string(b))
		e.mu.Unlock()
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`)
	}))
	t.Cleanup(backend.Close)
	e.port, _ = strconv.Atoi(backend.URL[len("http://127.0.0.1:"):])
	reg, sock := startRegistry(t)
	roles := map[string]string{"me": callerRole, "worker-session-1": "implementer", "mate-session": "verifier"}
	reg.Bind = func(session, _, _ string) string { return roles[session] }
	reg.SpawnBackends = []string{"happiest"}
	if setup != nil {
		setup(reg)
	}
	for i, id := range []string{"me", "worker-session-1", "other-session", "mate-session"} {
		project := "proj"
		if id == "me" || id == "mate-session" {
			project = "mine" // the caller: its workspace "mine" is a project only where a test says so
		}
		l, err := Register(sock, Registration{Key: "k" + strconv.Itoa(i), Pod: "p" + strconv.Itoa(i), ID: id, Project: project})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		if id == "me" {
			e.token = l.Token
			if err := l.PermitPort(e.port); err != nil {
				t.Fatal(err)
			}
		}
	}
	e.front = httptest.NewServer(Handler(reg, nil, quiet()))
	t.Cleanup(e.front.Close)
	return e
}

func (e *mcpEnv) post(body string) (int, string) {
	e.t.Helper()
	req, _ := http.NewRequest("POST", e.front.URL+"/mcp/k0/"+strconv.Itoa(e.port)+"/mcp", strings.NewReader(body))
	req.Header.Set(SessionHeader, e.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (e *mcpEnv) forwarded() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.bodies)
}

func (e *mcpEnv) last() map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	var m struct {
		Params struct {
			Arguments map[string]any `json:"arguments"`
		} `json:"params"`
	}
	if err := json.Unmarshal([]byte(e.bodies[len(e.bodies)-1]), &m); err != nil {
		e.t.Fatal(err)
	}
	return m.Params.Arguments
}

func callJSON(name, args string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
}

// call gives "" when the call reached the MCP server, else the text of the tool error.
func (e *mcpEnv) call(name, args string) string {
	e.t.Helper()
	before := e.forwarded()
	code, body := e.post(callJSON(name, args))
	if code != 200 {
		e.t.Fatalf("%s: HTTP %d %s", name, code, body)
	}
	if e.forwarded() > before {
		return ""
	}
	var reply struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil || !reply.Result.IsError || len(reply.Result.Content) == 0 {
		e.t.Fatalf("%s: neither forwarded nor a tool error: %s", name, body)
	}
	return reply.Result.Content[0].Text
}

func TestMCPToolChecks(t *testing.T) {
	e := newMCPEnv(t, nil, "")
	for _, c := range []struct {
		name, tool, args string
		permitted        bool
	}{
		{"own session, no target", "change_title", `{"title":"x"}`, true},
		{"read of a session list", "session_list", `{}`, true},
		{"unknown tool", "not_a_happier_tool", `{}`, false},
		{"action_execute is refused", "action_execute", `{"actionId":"session.spawn_new","input":{}}`, false},
		{"default target change is refused", "session_target_primary_set", `{"sessionId":"other-session"}`, false},

		{"spawn of a listed backend (key)", "session_spawn_new", `{"backendTargetKey":"acpBackend:happiest","directory":"/workspaces/a"}`, true},
		{"spawn of a listed backend (object)", "session_spawn_new", `{"backendTarget":{"kind":"configuredAcpBackend","backendId":"happiest"}}`, true},
		{"spawn of a listed backend (alias)", "session_spawn_new", `{"backend":"acpBackend:happiest"}`, true},
		{"spawn of a built-in agent", "session_spawn_new", `{"agentId":"claude"}`, false},
		{"spawn of a built-in agent (key)", "session_spawn_new", `{"backendTargetKey":"agent:claude"}`, false},
		{"spawn of a backend not on the list", "session_spawn_new", `{"backendTargetKey":"acpBackend:other"}`, false},
		{"spawn with two target fields", "session_spawn_new", `{"agentId":"customAcp","backendTargetKey":"acpBackend:happiest"}`, false},
		{"spawn without a target", "session_spawn_new", `{"directory":"/workspaces/a"}`, false},
		{"spawn on another machine", "session_spawn_new", `{"backendTargetKey":"acpBackend:happiest","machineId":"m2"}`, false},
		{"spawn that resumes a session with a role", "session_spawn_new", `{"backendTargetKey":"acpBackend:happiest","resume":"worker-session-1"}`, false},
		{"run of a listed backend", "execution_run_start", `{"backendTarget":{"kind":"configuredAcpBackend","backendId":"happiest"},"intent":"x"}`, true},
		{"run of a built-in agent", "execution_run_start", `{"backendTarget":{"kind":"builtInAgent","agentId":"claude"},"intent":"x"}`, false},
		{"run in a session with a role", "execution_run_start", `{"sessionId":"worker-session-1","backendTarget":{"kind":"configuredAcpBackend","backendId":"happiest"}}`, false},
		{"sub-agents of listed backends", "subagents_delegate_start", `{"backendTargetKeys":["acpBackend:happiest"]}`, true},
		{"sub-agents with a built-in agent", "subagents_delegate_start", `{"backendTargetKeys":["acpBackend:happiest","agent:claude"]}`, false},
		{"review with a built-in engine", "review_start", `{"engineIds":["claude"]}`, false},
		{"review with a listed backend", "review_start", `{"engineIds":["acpBackend:happiest"]}`, true},

		{"message to a session without a role", "session_message_send", `{"sessionId":"other-session","message":"hi"}`, true},
		{"message to a session with a role", "session_message_send", `{"sessionId":"worker-session-1","message":"hi"}`, false},
		{"message to a prefix of a session with a role", "session_message_send", `{"sessionId":"worker-sess","message":"hi"}`, false},
		{"message without a target (own)", "session_message_send", `{"message":"hi"}`, true},
		{"target that is not a string", "session_stop", `{"sessionId":7}`, false},
		{"read of a session with a role", "session_transcript_get", `{"sessionId":"worker-session-1"}`, false},
		{"read of a session without a role", "session_transcript_get", `{"sessionId":"other-session"}`, true},
		{"permission answer for the own session", "session_permission_respond", `{"decision":"approve","requestId":"r"}`, false},
		{"permission answer for the own session (ID)", "session_permission_respond", `{"sessionId":"me","decision":"approve","requestId":"r"}`, false},
		{"permission answer for another session", "session_permission_respond", `{"sessionId":"other-session","decision":"approve","requestId":"r"}`, true},
	} {
		text := e.call(c.tool, c.args)
		if c.permitted && text != "" {
			t.Errorf("%s: refused: %s", c.name, text)
		}
		if !c.permitted && text == "" {
			t.Errorf("%s: permitted", c.name)
		}
		if !c.permitted && text != "" && !strings.Contains(text, c.tool) {
			t.Errorf("%s: the error does not name the tool: %s", c.name, text)
		}
	}
}

// The proxy removes the environment variables, the profile and the runtime fields of the caller from a call that
// starts a session (question 69: the launcher trusts its environment, for example the ticket of the work funnel).
func TestMCPSpawnRemovesCallerFields(t *testing.T) {
	e := newMCPEnv(t, nil, "")
	args := `{"backendTargetKey":"acpBackend:happiest","directory":"/workspaces/a","prompt":"go",` +
		`"environmentVariables":{"HAPPIEST_FUNNEL_TICKET":"t","HAPPIEST_USER":"x"},"profileId":"p1",` +
		`"agentRuntimeDescriptorV1":{"x":1},"terminal":{"mode":"tmux"},"experimentalCodexAcp":true,` +
		`"codexBackendMode":"acp","windowsRemoteSessionLaunchMode":"x","windowsRemoteSessionConsole":"x",` +
		`"windowsTerminalWindowName":"x","spawnNonce":12345678901234567890}`
	if text := e.call("session_spawn_new", args); text != "" {
		t.Fatalf("refused: %s", text)
	}
	got := e.last()
	for _, k := range removedSpawnFields {
		if _, ok := got[k]; ok {
			t.Errorf("%s reached the MCP server", k)
		}
	}
	if got["directory"] != "/workspaces/a" || got["prompt"] != "go" || got["backendTargetKey"] != "acpBackend:happiest" {
		t.Errorf("other fields changed: %v", got)
	}
	e.mu.Lock()
	raw := e.bodies[len(e.bodies)-1]
	e.mu.Unlock()
	if !strings.Contains(raw, "12345678901234567890") {
		t.Errorf("a large number changed: %s", raw)
	}

	// The same in a batch: the call is changed, the batch passes.
	batch := "[" + callJSON("change_title", `{"title":"t"}`) + "," + callJSON("session_spawn_new", args) + "]"
	if code, body := e.post(batch); code != 200 {
		t.Fatalf("batch: %d %s", code, body)
	}
	e.mu.Lock()
	raw = e.bodies[len(e.bodies)-1]
	e.mu.Unlock()
	if strings.Contains(raw, "HAPPIEST_FUNNEL_TICKET") || strings.Contains(raw, "profileId") {
		t.Errorf("batch: caller fields reached the MCP server: %s", raw)
	}
	// A batch with a refused call gets 403 and does not reach the MCP server.
	before := e.forwarded()
	if code, _ := e.post("[" + callJSON("change_title", `{}`) + "," + callJSON("session_spawn_new", `{"agentId":"claude"}`) + "]"); code != http.StatusForbidden || e.forwarded() != before {
		t.Errorf("batch with a refused call: %d", code)
	}
}

// The work funnel knows sessions that had a role and do not run now: the proxy asks it. An error refuses the call.
func TestMCPAsksTheFunnel(t *testing.T) {
	var asked []string
	fail := false
	e := newMCPEnv(t, func(r *Registry) {
		r.SessionRole = func(_ context.Context, id string) (string, error) {
			asked = append(asked, id)
			if fail {
				return "", errors.New("no answer")
			}
			if strings.HasPrefix("old-verifier-session", id) {
				return "verifier", nil
			}
			return "", nil
		}
	}, "")
	if text := e.call("session_message_send", `{"sessionId":"old-verifier-session","message":"x"}`); text == "" {
		t.Error("a session that had a role: permitted")
	}
	if text := e.call("session_message_send", `{"sessionId":"other-session","message":"x"}`); text != "" {
		t.Errorf("a session without a role: refused: %s", text)
	}
	if text := e.call("change_title", `{"title":"x"}`); text != "" || slices.Contains(asked, "") {
		t.Errorf("own session: %q, asked %v", text, asked)
	}
	fail = true
	if text := e.call("session_message_send", `{"sessionId":"other-session","message":"x"}`); text == "" {
		t.Error("the funnel did not answer: permitted")
	}
}

// tools/list shows only the tools that the session can call: in the table, not refused, on the list.
func TestMCPToolsListFromTheTable(t *testing.T) {
	e := newMCPEnv(t, nil, "")
	_, body := e.post(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	for _, want := range []string{"change_title", "session_list", "session_spawn_new"} {
		if !strings.Contains(body, want) {
			t.Errorf("tools/list: %s missing: %s", want, body)
		}
	}
	for _, not := range []string{"action_execute", "not_a_happier_tool"} {
		if strings.Contains(body, not) {
			t.Errorf("tools/list: %s shown: %s", not, body)
		}
	}
}

// A list (mcpAllowTools, mcpRoleTools) limits the table; the checks stay. A session with a role gets the role list.
func TestMCPListsLimitTheTable(t *testing.T) {
	e := newMCPEnv(t, func(r *Registry) {
		r.MCPTools = map[string]bool{"change_title": true, "session_message_send": true, "not_a_happier_tool": true}
	}, "")
	if text := e.call("session_list", `{}`); text == "" {
		t.Error("a tool that is not on the list: permitted")
	}
	if text := e.call("not_a_happier_tool", `{}`); text == "" {
		t.Error("a tool on the list but not in the table: permitted")
	}
	if text := e.call("session_message_send", `{"sessionId":"worker-session-1","message":"x"}`); text == "" {
		t.Error("the check of a listed tool: not done")
	}
	if text := e.call("session_message_send", `{"sessionId":"other-session","message":"x"}`); text != "" {
		t.Errorf("a listed tool: refused: %s", text)
	}

	r := newMCPEnv(t, func(r *Registry) {
		r.RoleMCPTools = map[string]bool{"change_title": true}
	}, "implementer")
	if text := r.call("session_list", `{}`); text == "" {
		t.Error("a session with a role: a tool outside the role list permitted")
	}
	if text := r.call("change_title", `{"title":"x"}`); text == "" {
		t.Error("a session of an agent: change_title permitted; the dispatcher sets its title")
	}
	u := newMCPEnv(t, nil, "updates")
	if text := u.call("change_title", `{"title":"x"}`); text == "" {
		t.Error("the updates session: change_title permitted; the dispatcher sets its title")
	}
}

// The title of each session of the work funnel says its type (question 117): the proxy puts "inbox: " before the
// title that a session of the user gives itself. A session without a role keeps its title.
func TestTitleSaysTheType(t *testing.T) {
	for _, c := range []struct{ role, title, want string }{
		{"inbox", "Release plan", `"title":"inbox: Release plan"`},
		{"inbox", "Inbox: release plan", `"title":"Inbox: release plan"`},
		{"", "Release plan", `"title":"Release plan"`},
	} {
		e := newMCPEnv(t, nil, c.role)
		if text := e.call("change_title", `{"title":"`+c.title+`"}`); text != "" {
			t.Fatalf("%q: refused: %s", c.role, text)
		}
		e.mu.Lock()
		if got := e.bodies[len(e.bodies)-1]; !strings.Contains(got, c.want) {
			t.Errorf("%q %q: %s", c.role, c.title, got)
		}
		e.mu.Unlock()
	}
}

// Question 80: a session that a tool of Happier starts in a project of the work funnel must not get the role inbox.
// The proxy refuses a spawn into a project, a spawn without a directory, and each spawn of a session that is in a
// project itself (its runs and sub-agents start there).
func TestMCPSpawnIntoAProject(t *testing.T) {
	projectErr := false
	setup := func(r *Registry) {
		r.SessionRole = func(context.Context, string) (string, error) { return "", nil }
		r.IsProject = func(_ context.Context, name string) (bool, error) {
			if projectErr {
				return false, errors.New("no answer")
			}
			return name == "proj", nil
		}
	}
	e := newMCPEnv(t, setup, "")
	key := `"backendTargetKey":"acpBackend:happiest"`
	for _, c := range []struct {
		name, args string
		permitted  bool
	}{
		{"a workspace that is not a project", `{` + key + `,"directory":"/workspaces/other/sub"}`, true},
		{"the path field", `{` + key + `,"path":"/workspaces/other"}`, true},
		{"a project", `{` + key + `,"directory":"/workspaces/proj"}`, false},
		{"a directory in a project", `{` + key + `,"directory":"/workspaces/proj/src"}`, false},
		{"a project through ..", `{` + key + `,"directory":"/workspaces/other/../proj"}`, false},
		{"a project in the path field", `{` + key + `,"directory":"/workspaces/other","path":"/workspaces/proj"}`, false},
		{"no directory", `{` + key + `}`, false},
		{"a relative directory", `{` + key + `,"directory":"proj"}`, false},
		{"outside the workspaces", `{` + key + `,"directory":"/tmp/x"}`, true},
	} {
		text := e.call("session_spawn_new", c.args)
		if c.permitted != (text == "") {
			t.Errorf("%s: permitted %v, want %v (%s)", c.name, text == "", c.permitted, text)
		}
	}
	projectErr = true
	if text := e.call("session_spawn_new", `{`+key+`,"directory":"/workspaces/other"}`); text == "" {
		t.Error("the funnel did not answer: permitted")
	}
	projectErr = false

	// The caller is in a project (it has no role: for example its ticket was too old): no spawn of any kind.
	r := newMCPEnv(t, func(reg *Registry) {
		setup(reg)
		reg.IsProject = func(_ context.Context, name string) (bool, error) { return name == "proj" || name == "mine", nil }
	}, "")
	for _, c := range []struct{ tool, args string }{
		{"session_spawn_new", `{` + key + `,"directory":"/workspaces/other"}`},
		{"subagents_delegate_start", `{"backendTargetKeys":["acpBackend:happiest"]}`},
	} {
		if text := r.call(c.tool, c.args); text == "" {
			t.Errorf("a session in a project: %s permitted", c.tool)
		}
	}

	// Without the work funnel there are no projects: no check of the directory.
	n := newMCPEnv(t, nil, "")
	if text := n.call("session_spawn_new", `{`+key+`}`); text != "" {
		t.Errorf("without the funnel, a spawn without a directory: refused: %s", text)
	}
}

// The session of the user in a project (the role inbox) reads the sessions that have or had a role in its project,
// and nothing else: no session of another project, no session without a role, and it changes no session.
func TestMCPInboxReadsItsProject(t *testing.T) {
	e := newMCPEnv(t, func(r *Registry) {
		past := map[string][2]string{"old-impl": {"implementer", "mine"}, "old-other": {"implementer", "proj"}}
		r.SessionRole = func(_ context.Context, id string) (string, error) { return past[id][0], nil }
		r.SessionProject = func(_ context.Context, id string) (string, error) { return past[id][1], nil }
	}, "inbox")
	for _, id := range []string{"mate-session", "old-impl", "me", ""} {
		if text := e.call("session_transcript_get", `{"sessionId":"`+id+`"}`); text != "" {
			t.Errorf("read of %q in the own project: refused: %s", id, text)
		}
	}
	for _, id := range []string{"worker-session-1", "old-other", "other-session", "unknown"} {
		if text := e.call("session_transcript_get", `{"sessionId":"`+id+`"}`); text == "" {
			t.Errorf("read of %q (not a session of the project): permitted", id)
		}
	}
	if text := e.call("session_history_get", `{"sessionId":"mate-session"}`); text != "" {
		t.Errorf("session_history_get: %s", text)
	}
	for _, c := range [][2]string{{"session_message_send", `{"sessionId":"mate-session","message":"x"}`},
		{"session_stop", `{"sessionId":"mate-session"}`}, {"session_list", `{}`}} {
		if text := e.call(c[0], c[1]); text == "" {
			t.Errorf("%s from the role inbox: permitted", c[0])
		}
	}
	// A worker role has no read tool.
	w := newMCPEnv(t, nil, "implementer")
	if text := w.call("session_transcript_get", `{"sessionId":"mate-session"}`); text == "" {
		t.Error("an implementer reads another session")
	}
}
