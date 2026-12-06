package main

import (
	"bufio"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func msgs(t *testing.T, s string) []message {
	t.Helper()
	var m []message
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestDecide(t *testing.T) {
	tools := []struct {
		Name string `json:"name"`
	}{{"Bash"}, {"Agent"}}
	cases := []struct {
		name, msgs, wantText, wantTool string
	}{
		{"plain string", `[{"role":"user","content":"hello"}]`, "reply-1", ""},
		{"bash", `[{"role":"user","content":[{"type":"text","text":"please BASH"}]}]`, "", "Bash"},
		{"subagent", `[{"role":"user","content":"SUBAGENT now"}]`, "", "Agent"},
		{"subtask", `[{"role":"user","content":"SUBTASK: answer done"}]`, "sub-done-1", ""},
		{"tool result", `[{"role":"user","content":"BASH"},{"role":"assistant","content":[{"type":"tool_use"}]},` +
			`{"role":"user","content":[{"type":"tool_result","content":"bash-ran"}]}]`, "after-tool-1", ""},
	}
	for _, c := range cases {
		rp := decide(request{Messages: msgs(t, c.msgs), Tools: tools}, 1)
		if rp.text != c.wantText || rp.tool != c.wantTool {
			t.Errorf("%s: got text %q tool %q", c.name, rp.text, rp.tool)
		}
	}
	// Without the tool in the request: no call.
	if rp := decide(request{Messages: msgs(t, `[{"role":"user","content":"BASH"}]`)}, 2); rp.tool != "" {
		t.Errorf("a tool call without the tool in the request: %v", rp)
	}
}

func TestScriptedStreamAndRecord(t *testing.T) {
	rec := filepath.Join(t.TempDir(), "r.jsonl")
	srv := httptest.NewServer(scripted(rec))
	defer srv.Close()
	body := `{"model":"m","stream":true,"messages":[{"role":"user","content":"BASH"}],"tools":[{"name":"Bash"}]}`
	resp, err := srv.Client().Post(srv.URL+"/v1/messages?beta=true", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if e, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
			events = append(events, e)
		}
	}
	_ = resp.Body.Close()
	want := "message_start content_block_start content_block_delta content_block_stop message_delta message_stop"
	if strings.Join(events, " ") != want {
		t.Errorf("events: %v", events)
	}
	ct, err := srv.Client().Post(srv.URL+"/v1/messages/count_tokens", "application/json", strings.NewReader(body))
	if err != nil || ct.StatusCode != 200 {
		t.Errorf("count_tokens: %v %v", ct, err)
	} else {
		_ = ct.Body.Close()
	}
	other, err := srv.Client().Get(srv.URL + "/api/other")
	if err != nil || other.StatusCode != 404 {
		t.Errorf("other path: %v %v", other, err)
	} else {
		_ = other.Body.Close()
	}
	b, _ := os.ReadFile(rec)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 3 {
		t.Fatalf("record lines: %d", len(lines))
	}
	var first map[string]any
	_ = json.Unmarshal([]byte(lines[0]), &first)
	if first["replyTool"] != "Bash" || first["model"] != "m" {
		t.Errorf("record: %v", first)
	}
}

// The tools of the work funnel (step F4, the VM test funnel-hooks): a stop reason "call next_item" calls next_item;
// a task in its answer gets a heartbeat, then submit; after submit the turn ends (the Stop hook must bring the next
// task); a stop reason "You hold T-n" calls heartbeat for T-n.
func TestDecideFunnel(t *testing.T) {
	tools := []struct {
		Name string `json:"name"`
	}{{"Bash"}, {nextItem}, {heartbeat}, {submit}}
	use := func(name string) string {
		return `{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"` + name + `","input":{"task":"T-7"}}]}`
	}
	cases := []struct {
		name, msgs, wantTool, wantTask string
	}{
		{"stop reason: call next_item", `[{"role":"user","content":"hi"},{"role":"assistant","content":"reply-1"},` +
			`{"role":"user","content":[{"type":"text","text":"Stop hook feedback: A task is ready for your role: call next_item."}]}]`, nextItem, ""},
		{"a task from next_item", `[{"role":"user","content":"x"},` + use(nextItem) + `,` +
			`{"role":"user","content":[{"type":"tool_result","content":[{"type":"text","text":"{\"next\":{\"task\":{\"id\":\"T-7\",\"state\":\"claimed\"}}}"}]}]}]`, heartbeat, "T-7"},
		{"after heartbeat", `[{"role":"user","content":"x"},` + use(heartbeat) + `,` +
			`{"role":"user","content":[{"type":"tool_result","content":"{\"ok\":true}"}]}]`, submit, "T-7"},
		{"no task from next_item", `[{"role":"user","content":"x"},` + use(nextItem) + `,` +
			`{"role":"user","content":[{"type":"tool_result","content":"{\"next\":null}"}]}]`, "", ""},
		{"after submit", `[{"role":"user","content":"x"},` + use(submit) + `,` +
			`{"role":"user","content":[{"type":"tool_result","content":"{\"next\":{\"task\":{\"id\":\"T-8\"}}}"}]}]`, "", ""},
		{"stop reason: a held task", `[{"role":"user","content":"Stop hook feedback: You hold T-8 [claimed] \"b\". Continue the work, or call submit, or call ask."}]`, heartbeat, "T-8"},
	}
	for _, c := range cases {
		rp := decide(request{Messages: msgs(t, c.msgs), Tools: tools}, 1)
		task, _ := rp.input["task"].(string)
		if rp.tool != c.wantTool || task != c.wantTask {
			t.Errorf("%s: got tool %q input %v text %q", c.name, rp.tool, rp.input, rp.text)
		}
	}
}
