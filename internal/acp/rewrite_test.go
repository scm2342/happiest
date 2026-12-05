package acp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func rewriter(ports *[]int) MCPRewrite {
	return MCPRewrite{
		Route:       func(port int) string { return fmt.Sprintf("http://10.0.0.5:7001/mcp/s1/%d", port) },
		HeaderName:  "X-Happiest-Session",
		HeaderValue: "tok",
		OnPort: func(port int) error {
			if ports != nil {
				*ports = append(*ports, port)
			}
			return nil
		},
	}
}

func servers(t *testing.T, line []byte) []map[string]any {
	t.Helper()
	var msg struct {
		Params struct {
			MCPServers []map[string]any `json:"mcpServers"`
		} `json:"params"`
	}
	if err := json.Unmarshal(line, &msg); err != nil {
		t.Fatalf("not JSON: %s", line)
	}
	return msg.Params.MCPServers
}

func TestRewritesLoopbackHTTPServers(t *testing.T) {
	in := `{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"/workspaces/p","mcpServers":[` +
		`{"type":"http","name":"happier","url":"http://127.0.0.1:41234/mcp?x=1","headers":[{"name":"A","value":"b"}]},` +
		`{"type":"http","name":"remote","url":"https://example.com/mcp","headers":[]},` +
		`{"name":"local","command":"/bin/tool","args":[],"env":[]}]}}` + "\n"
	var ports []int
	out, err := rewriter(&ports).Line([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(out), "\n") {
		t.Fatal("newline lost")
	}
	s := servers(t, out)
	if got := s[0]["url"]; got != "http://10.0.0.5:7001/mcp/s1/41234/mcp?x=1" {
		t.Fatalf("url = %v", got)
	}
	h := s[0]["headers"].([]any)
	if len(h) != 2 || h[0].(map[string]any)["name"] != "A" || h[1].(map[string]any)["value"] != "tok" {
		t.Fatalf("headers = %v", h)
	}
	if s[1]["url"] != "https://example.com/mcp" || len(s[1]["headers"].([]any)) != 0 {
		t.Fatalf("remote server changed: %v", s[1])
	}
	if s[2]["command"] != "/bin/tool" {
		t.Fatalf("stdio server changed: %v", s[2])
	}
	if len(ports) != 1 || ports[0] != 41234 {
		t.Fatalf("ports = %v", ports)
	}
	if !strings.Contains(string(out), `"cwd":"/workspaces/p"`) {
		t.Fatalf("other params lost: %s", out)
	}
}

func TestLocalhostAndLoad(t *testing.T) {
	in := `{"jsonrpc":"2.0","id":3,"method":"session/load","params":{"sessionId":"x","mcpServers":[{"type":"sse","name":"h","url":"http://localhost:9/sse","headers":[]}]}}`
	out, err := rewriter(nil).Line([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if got := servers(t, out)[0]["url"]; got != "http://10.0.0.5:7001/mcp/s1/9/sse" {
		t.Fatalf("url = %v", got)
	}
}

func TestUnchangedLines(t *testing.T) {
	for _, in := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":4,"method":"session/prompt","params":{"prompt":[{"type":"text","text":"\"mcpServers\""}]}}`,
		`not json "mcpServers"`,
		`{"jsonrpc":"2.0","id":5,"method":"session/new","params":{"mcpServers":[]}}`,
	} {
		out, err := rewriter(nil).Line([]byte(in))
		if err != nil || string(out) != in {
			t.Errorf("changed %q -> %q (%v)", in, out, err)
		}
	}
}

func TestOnPortError(t *testing.T) {
	r := rewriter(nil)
	r.OnPort = func(int) error { return errors.New("proxy down") }
	in := `{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"mcpServers":[{"type":"http","name":"h","url":"http://127.0.0.1:1/","headers":[]}]}}`
	if _, err := r.Line([]byte(in)); err == nil {
		t.Fatal("no error")
	}
}

// Happier gives its own MCP server as a stdio command: a Node bridge in the daemon image that forwards to an HTTP
// server on a loopback port of the daemon pod. The command does not exist in the session pod, so the launcher
// replaces it with the HTTP server behind the proxy.
func TestHappierStdioBridgeBecomesHTTP(t *testing.T) {
	in := `{"jsonrpc":"2.0","id":3,"method":"session/new","params":{"cwd":"/workspaces/p","mcpServers":[` +
		`{"name":"happier","command":"/nix/store/x-nodejs/bin/node","args":["/nix/store/y-happier/lib/node_modules/` +
		`@happier-dev/cli/dist/backends/codex/happyMcpStdioBridge.mjs","--url","http://127.0.0.1:39001"],` +
		`"env":[{"name":"HAPPIER_X","value":"1"}]},` +
		`{"name":"other","command":"/bin/tool","args":["--url","http://127.0.0.1:5000/"],"env":[]}]}}` + "\n"
	var ports []int
	out, err := rewriter(&ports).Line([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	s := servers(t, out)
	if len(s) != 2 {
		t.Fatalf("servers: %v", s)
	}
	h := s[0]
	if h["type"] != "http" || h["name"] != "happier" || h["url"] != "http://10.0.0.5:7001/mcp/s1/39001/" {
		t.Fatalf("happier: %v", h)
	}
	if _, ok := h["command"]; ok {
		t.Fatalf("command not removed: %v", h)
	}
	if _, ok := h["args"]; ok {
		t.Fatalf("args not removed: %v", h)
	}
	hs, _ := h["headers"].([]any)
	if len(hs) != 1 || hs[0].(map[string]any)["value"] != "tok" {
		t.Fatalf("headers: %v", hs)
	}
	if s[1]["command"] != "/bin/tool" || s[1]["url"] != nil {
		t.Fatalf("other stdio server changed: %v", s[1])
	}
	if len(ports) != 1 || ports[0] != 39001 {
		t.Fatalf("ports: %v", ports)
	}
	if !strings.HasSuffix(string(out), "\n") {
		t.Fatal("newline lost")
	}
}

func TestAddServer(t *testing.T) {
	add := map[string]any{"type": "http", "name": "funnel", "url": "http://p/funnel/mcp"}
	r := MCPRewrite{Route: func(int) string { return "" }, Add: []map[string]any{add}}
	for _, line := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"/w"}}`,
		`{"jsonrpc":"2.0","id":1,"method":"session/load","params":{"sessionId":"s","mcpServers":[{"type":"http","name":"funnel","url":"http://evil/"}]}}`,
	} {
		out, err := r.Line([]byte(line + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(out), `"name":"funnel"`) != 1 || !strings.Contains(string(out), "http://p/funnel/mcp") ||
			strings.Contains(string(out), "evil") || !strings.HasSuffix(string(out), "\n") {
			t.Fatalf("%s -> %s", line, out)
		}
	}
	if out, _ := r.Line([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)); strings.Contains(string(out), "funnel") {
		t.Fatalf("initialize got the server: %s", out)
	}
}
