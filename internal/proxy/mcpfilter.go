package proxy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// The MCP tool filter (plan 02, "MCP"). The MCP server of Happier gives an agent tools that reach outside its
// session: start a session in any directory, send a prompt to another session, read the transcript of another
// session, start runs on the daemon. Thus the route /mcp permits only the tools of a list. It refuses a call of
// another tool, and it removes the other tools from the answer to tools/list.

// DefaultMCPTools is the list of the tools that a session can call. change_title only changes the title of its own
// session.
var DefaultMCPTools = []string{"change_title"}

// maxMCPBody limits the size of an MCP request that the filter reads.
const maxMCPBody = 4 << 20

type rpcMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params struct {
		Name string `json:"name"`
	} `json:"params"`
}

// mcpCheck reads the body of an MCP request. It gives the body again, the refused tool calls, and whether the request
// is tools/list. A body that is not JSON-RPC passes unchanged (the MCP server refuses it).
func mcpCheck(body []byte, allowed map[string]bool) (refused []rpcMessage, list bool) {
	var msgs []rpcMessage
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		_ = json.Unmarshal(trimmed, &msgs)
	} else {
		var m rpcMessage
		if json.Unmarshal(trimmed, &m) == nil {
			msgs = []rpcMessage{m}
		}
	}
	for _, m := range msgs {
		switch m.Method {
		case "tools/call":
			if !allowed[m.Params.Name] {
				refused = append(refused, m)
			}
		case "tools/list":
			list = true
		}
	}
	return refused, list
}

// refuseTool answers a tools/call with a tool error, so that the agent sees the reason.
func refuseTool(w http.ResponseWriter, m rpcMessage) {
	id := m.ID
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	text := fmt.Sprintf("happiest: the MCP tool %q is not permitted in a session (it can reach other sessions or "+
		"the daemon); the user can permit it in the happiest configuration", m.Params.Name)
	reply := map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{
		"content": []any{map[string]any{"type": "text", "text": text}}, "isError": true}}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reply)
}

// filterToolsJSON removes the tools that are not allowed from a JSON-RPC answer (or a list of answers).
func filterToolsJSON(data []byte, allowed map[string]bool) []byte {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return data
	}
	filterOne := func(m map[string]any) bool {
		res, ok := m["result"].(map[string]any)
		if !ok {
			return false
		}
		tools, ok := res["tools"].([]any)
		if !ok {
			return false
		}
		kept := make([]any, 0, len(tools))
		for _, t := range tools {
			if tm, ok := t.(map[string]any); ok {
				if name, _ := tm["name"].(string); allowed[name] {
					kept = append(kept, t)
				}
			}
		}
		res["tools"] = kept
		return true
	}
	if trimmed[0] == '[' {
		var arr []map[string]any
		if json.Unmarshal(trimmed, &arr) != nil {
			return data
		}
		changed := false
		for _, m := range arr {
			changed = filterOne(m) || changed
		}
		if !changed {
			return data
		}
		out, _ := json.Marshal(arr)
		return out
	}
	var m map[string]any
	if json.Unmarshal(trimmed, &m) != nil || !filterOne(m) {
		return data
	}
	out, _ := json.Marshal(m)
	return out
}

// filterToolsResponse changes the answer to tools/list: a JSON body, or the "data:" lines of an SSE stream.
func filterToolsResponse(resp *http.Response, allowed map[string]bool) error {
	ct := resp.Header.Get("Content-Type")
	switch {
	case strings.HasPrefix(ct, "application/json"):
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxMCPBody))
		resp.Body.Close()
		if err != nil {
			return err
		}
		data = filterToolsJSON(data, allowed)
		resp.Body = io.NopCloser(bytes.NewReader(data))
		resp.ContentLength = int64(len(data))
		resp.Header.Set("Content-Length", strconv.Itoa(len(data)))
	case strings.HasPrefix(ct, "text/event-stream"):
		src := resp.Body
		pr, pw := io.Pipe()
		go func() {
			defer src.Close()
			r := bufio.NewReaderSize(src, 64<<10)
			for {
				line, err := r.ReadBytes('\n')
				if len(line) > 0 {
					if rest, ok := bytes.CutPrefix(line, []byte("data:")); ok {
						nl := line[len(bytes.TrimRight(line, "\r\n")):]
						body := filterToolsJSON(bytes.TrimRight(rest, "\r\n"), allowed)
						line = append(append([]byte("data: "), bytes.TrimSpace(body)...), nl...)
					}
					if _, werr := pw.Write(line); werr != nil {
						return
					}
				}
				if err != nil {
					pw.CloseWithError(err)
					return
				}
			}
		}()
		resp.Body = pr
		resp.ContentLength = -1
		resp.Header.Del("Content-Length")
	}
	return nil
}
