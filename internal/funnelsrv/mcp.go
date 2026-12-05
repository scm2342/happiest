package funnelsrv

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/scm2342/happiest/internal/funnel"
)

// The MCP server of the funnel: JSON-RPC over POST (streamable HTTP, but each answer is one JSON body; the server
// offers no stream and keeps no MCP session). A session sees only the tools of its `may` list; the service refuses a
// call of another tool in the operation itself.

const protocolVersion = "2025-06-18"

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcErr         `json:"error,omitempty"`
}

func (s *Server) mcp(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	c, err := caller(r)
	if err != nil {
		http.Error(w, "happiest-funnel: "+err.Error(), http.StatusForbidden)
		return
	}
	trimmed := bytes.TrimSpace(body)
	var reqs []rpcReq
	batch := len(trimmed) > 0 && trimmed[0] == '['
	if batch {
		err = json.Unmarshal(trimmed, &reqs)
	} else {
		var one rpcReq
		err = json.Unmarshal(trimmed, &one)
		reqs = []rpcReq{one}
	}
	if err != nil {
		writeJSON(w, rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{-32700, "parse error"}})
		return
	}
	var out []rpcResp
	for _, q := range reqs {
		if resp, ok := s.handleRPC(c, q); ok {
			out = append(out, resp)
		}
	}
	switch {
	case len(out) == 0:
		w.WriteHeader(http.StatusAccepted) // only notifications
	case batch:
		writeJSON(w, out)
	default:
		writeJSON(w, out[0])
	}
}

// handleRPC answers one message; a notification (no ID) gets no answer.
func (s *Server) handleRPC(c funnel.Caller, q rpcReq) (rpcResp, bool) {
	if len(q.ID) == 0 {
		return rpcResp{}, false
	}
	resp := rpcResp{JSONRPC: "2.0", ID: q.ID}
	switch q.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(q.Params, &p)
		v := p.ProtocolVersion
		if v == "" {
			v = protocolVersion
		}
		resp.Result = map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "happiest-funnel", "version": Version},
			"instructions": "The work funnel of happiest: take tasks with next_item, ask with ask, hand over with " +
				"submit. Your role: " + c.Role + "."}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		tools := []map[string]any{}
		for _, t := range funnel.ToolsFor(c.Role) {
			tools = append(tools, map[string]any{"name": t.Name, "description": t.Description, "inputSchema": t.Schema})
		}
		resp.Result = map[string]any{"tools": tools}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(q.Params, &p); err != nil {
			resp.Error = &rpcErr{-32602, "bad params"}
			break
		}
		resp.Result = s.call(c, p.Name, p.Arguments)
	default:
		resp.Error = &rpcErr{-32601, "method not found: " + q.Method}
	}
	return resp, true
}

// call runs a tool and makes the MCP result: the JSON of the result as text, or the error as a tool error (the agent
// sees the reason).
func (s *Server) call(c funnel.Caller, tool string, args json.RawMessage) map[string]any {
	var v any
	var err error
	if _, known := toolNames[tool]; !known {
		err = errors.Join(funnel.ErrRefused, errors.New("no such tool for a session: "+tool))
	} else {
		v, err = s.Svc.Dispatch(c, tool, args)
	}
	if err != nil {
		s.Log.Info("tool refused", "session", c.Session, "role", c.Role, "tool", tool, "err", err)
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": "happiest-funnel: " + err.Error()}},
			"isError": true}
	}
	data, merr := json.Marshal(v)
	if merr != nil {
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": merr.Error()}}, "isError": true}
	}
	s.Log.Info("tool", "session", c.Session, "role", c.Role, "tool", tool)
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(data)}}}
}

// toolNames are the MCP tools; the local operations (init, config, inbox, roadmap, sweep) are not reachable from a
// session, also not for a role whose `may` list would permit them.
var toolNames = func() map[string]bool {
	m := map[string]bool{}
	for _, t := range funnel.Tools {
		m[t.Name] = true
	}
	return m
}()
