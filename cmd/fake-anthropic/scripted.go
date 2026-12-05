package main

// The scripted mode (spikes F0-1 and F0-2, plan 04): a fake Messages API that the real Claude Code can talk to.
// It answers each request from its content, with no state, and records each request as one JSON line.
//
// Rules, for the last user message of a request:
//   - it has a tool_result: a text "after-tool-<n>";
//   - its text has "SUBTASK": a text "sub-done-<n>" (the request of a sub-agent);
//   - its text has "SUBAGENT" and the request offers the tool Agent or Task: a call of that tool;
//   - its text has "BASH" and the request offers the tool Bash: a call of Bash;
//   - else a text "reply-<n>".

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
)

type block struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Content json.RawMessage `json:"content"`
}

type message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type request struct {
	Model    string          `json:"model"`
	Stream   bool            `json:"stream"`
	System   json.RawMessage `json:"system"`
	Messages []message       `json:"messages"`
	Tools    []struct {
		Name string `json:"name"`
	} `json:"tools"`
}

// blocks returns the content of a message as blocks; a plain string is one text block.
func blocks(raw json.RawMessage) []block {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []block{{Type: "text", Text: s}}
	}
	var bs []block
	_ = json.Unmarshal(raw, &bs)
	return bs
}

// lastUser returns the text of the last user message, and whether it has a tool_result.
func lastUser(msgs []message) (string, bool) {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "user" {
			continue
		}
		var b strings.Builder
		tool := false
		for _, bl := range blocks(msgs[i].Content) {
			switch bl.Type {
			case "text":
				b.WriteString(bl.Text + "\n")
			case "tool_result":
				tool = true
				for _, inner := range blocks(bl.Content) {
					b.WriteString(inner.Text + "\n")
				}
			}
		}
		return b.String(), tool
	}
	return "", false
}

type reply struct {
	text  string
	tool  string
	input map[string]any
}

func decide(r request, n int) reply {
	text, toolResult := lastUser(r.Messages)
	has := func(name string) bool {
		for _, t := range r.Tools {
			if t.Name == name {
				return true
			}
		}
		return false
	}
	switch {
	case toolResult:
		return reply{text: fmt.Sprintf("after-tool-%d", n)}
	case strings.Contains(text, "SUBTASK"):
		return reply{text: fmt.Sprintf("sub-done-%d", n)}
	case strings.Contains(text, "SUBAGENT") && (has("Agent") || has("Task")):
		name := "Agent"
		if !has("Agent") {
			name = "Task"
		}
		return reply{tool: name, input: map[string]any{"description": "sub", "prompt": "SUBTASK: answer done",
			"subagent_type": "general-purpose"}}
	case strings.Contains(text, "BASH") && has("Bash"):
		return reply{tool: "Bash", input: map[string]any{"command": "echo bash-ran", "description": "echo"}}
	}
	return reply{text: fmt.Sprintf("reply-%d", n)}
}

// sse writes one streamed answer in the format of the Messages API.
func sse(w io.Writer, model string, n int, rp reply) {
	ev := func(name string, data map[string]any) {
		b, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
	}
	ev("message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": fmt.Sprintf("msg_fake_%d", n), "type": "message", "role": "assistant", "model": model,
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 1}}})
	stop := "end_turn"
	if rp.tool != "" {
		stop = "tool_use"
		in, _ := json.Marshal(rp.input)
		ev("content_block_start", map[string]any{"type": "content_block_start", "index": 0,
			"content_block": map[string]any{"type": "tool_use", "id": fmt.Sprintf("toolu_fake_%d", n),
				"name": rp.tool, "input": map[string]any{}}})
		ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0,
			"delta": map[string]any{"type": "input_json_delta", "partial_json": string(in)}})
	} else {
		ev("content_block_start", map[string]any{"type": "content_block_start", "index": 0,
			"content_block": map[string]any{"type": "text", "text": ""}})
		ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0,
			"delta": map[string]any{"type": "text_delta", "text": rp.text}})
	}
	ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
	ev("message_delta", map[string]any{"type": "message_delta",
		"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 5}})
	ev("message_stop", map[string]any{"type": "message_stop"})
}

// whole returns the same answer as one JSON message (a request without stream).
func whole(model string, n int, rp reply) map[string]any {
	content := []any{map[string]any{"type": "text", "text": rp.text}}
	stop := "end_turn"
	if rp.tool != "" {
		stop = "tool_use"
		content = []any{map[string]any{"type": "tool_use", "id": fmt.Sprintf("toolu_fake_%d", n),
			"name": rp.tool, "input": rp.input}}
	}
	return map[string]any{"id": fmt.Sprintf("msg_fake_%d", n), "type": "message", "role": "assistant",
		"model": model, "content": content, "stop_reason": stop, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 5}}
}

func scripted(record string) http.Handler {
	var mu sync.Mutex
	n := 0
	var out io.Writer = io.Discard
	if record != "" {
		f, err := os.OpenFile(record, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			log.Fatal(err)
		}
		out = f
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		n++
		i := n
		mu.Unlock()
		line := map[string]any{"n": i, "method": r.Method, "path": r.URL.Path}
		var req request
		if r.Method == http.MethodPost && json.Unmarshal(body, &req) == nil {
			names := []string{}
			for _, t := range req.Tools {
				names = append(names, t.Name)
			}
			line["model"], line["stream"], line["tools"] = req.Model, req.Stream, names
			line["system"], line["messages"] = req.System, req.Messages
		}
		log.Printf("%d %s %s", i, r.Method, r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/messages/count_tokens"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"input_tokens": 10})
		case strings.HasSuffix(r.URL.Path, "/v1/messages") && r.Method == http.MethodPost:
			rp := decide(req, i)
			line["reply"], line["replyTool"] = rp.text, rp.tool
			if req.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				sse(w, req.Model, i, rp)
			} else {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(whole(req.Model, i, rp))
			}
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "error",
				"error": map[string]any{"type": "not_found_error", "message": "fake-anthropic: no such path"}})
		}
		b, _ := json.Marshal(line)
		mu.Lock()
		_, _ = out.Write(append(b, '\n'))
		mu.Unlock()
	})
}
