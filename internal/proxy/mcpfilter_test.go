package proxy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// The route /mcp permits only the tools of the list: a call of another tool gets a tool error and does not reach
// the MCP server; tools/list shows only the permitted tools (JSON and SSE answers).
func TestMCPToolFilter(t *testing.T) {
	var calls []string
	toolsJSON := `{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"change_title"},{"name":"session_spawn_new"}]}}`
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, string(b))
		switch {
		case strings.Contains(string(b), `"tools/list"`) && r.URL.Query().Get("sse") == "1":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "event: message\ndata: "+toolsJSON+"\n\n")
		case strings.Contains(string(b), `"tools/list"`):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, toolsJSON)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`)
		}
	}))
	defer backend.Close()
	port, _ := strconv.Atoi(backend.URL[len("http://127.0.0.1:"):])

	reg, sock := startRegistry(t)
	reg.MCPTools = map[string]bool{"change_title": true}
	lease, err := Register(sock, Registration{Key: "k1", Pod: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	if err := lease.PermitPort(port); err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(Handler(reg, nil, quiet()))
	defer front.Close()
	post := func(query, body string) (int, string) {
		req, _ := http.NewRequest("POST", front.URL+"/mcp/k1/"+strconv.Itoa(port)+"/mcp"+query, strings.NewReader(body))
		req.Header.Set(SessionHeader, lease.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	call := func(name string) string {
		return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":{}}}`
	}
	if code, _ := post("", call("change_title")); code != 200 || len(calls) != 1 {
		t.Fatalf("permitted tool: %d, calls %d", code, len(calls))
	}
	code, body := post("", call("session_spawn_new"))
	var reply struct {
		ID     int `json:"id"`
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil || code != 200 || !reply.Result.IsError || reply.ID != 1 ||
		!strings.Contains(reply.Result.Content[0].Text, "session_spawn_new") || len(calls) != 1 {
		t.Fatalf("refused tool: %d %s, calls %d", code, body, len(calls))
	}
	if code, _ := post("", "["+call("change_title")+","+call("action_execute")+"]"); code != http.StatusForbidden || len(calls) != 1 {
		t.Fatalf("batch with a refused tool: %d, calls %d", code, len(calls))
	}

	list := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	for _, q := range []string{"", "?sse=1"} {
		code, body := post(q, list)
		if code != 200 || !strings.Contains(body, "change_title") || strings.Contains(body, "session_spawn_new") {
			t.Fatalf("tools/list %q: %d %s", q, code, body)
		}
	}
}
