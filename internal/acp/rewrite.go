// Package acp changes the few ACP messages that the launcher must change on their way to the session pod.
package acp

import (
	"bytes"
	"encoding/json"
	"net"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// MCPRewrite changes the MCP servers of session/new, session/load and session/resume (plan 02, "MCP").
type MCPRewrite struct {
	// Route gives the URL of the proxy route for a loopback port of the daemon pod, for example
	// "http://10.42.0.5:7001/mcp/<session>/<port>".
	Route func(port int) string
	// Header is added to each changed server, so that the proxy knows the session.
	HeaderName, HeaderValue string
	// OnPort is called for each loopback port, before the message goes on (the proxy must permit the port).
	OnPort func(port int) error
	// Add are MCP servers that the launcher adds to each session request (the server "funnel" of a session with a
	// role, plan 06). A server of the client with the same name is replaced.
	Add []map[string]any
	// Cwd, if set, replaces the cwd of each session request: the working directory of the sandbox, when it differs
	// from the session directory of Happier (a directory outside a workspace; the agent refuses a cwd that does not
	// exist).
	Cwd string
}

var sessionMethods = map[string]bool{"session/new": true, "session/load": true, "session/resume": true}

// Line changes one JSON-RPC line. Lines that need no change come back unchanged (the same slice).
// A line that is not JSON, or not a session request with MCP servers, is not changed.
func (r MCPRewrite) Line(line []byte) ([]byte, error) {
	if !bytes.Contains(line, []byte(`"mcpServers"`)) && ((len(r.Add) == 0 && r.Cwd == "") || !bytes.Contains(line, []byte(`"session/`))) {
		return line, nil
	}
	var msg map[string]json.RawMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		return line, nil
	}
	var method string
	if err := json.Unmarshal(msg["method"], &method); err != nil || !sessionMethods[method] {
		return line, nil
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal(msg["params"], &params); err != nil {
		return line, nil
	}
	var servers []map[string]any
	if raw, ok := params["mcpServers"]; ok {
		if err := json.Unmarshal(raw, &servers); err != nil {
			return line, nil
		}
	}
	changed := false
	var err error
	if r.Cwd != "" {
		var cwd string
		if raw, ok := params["cwd"]; ok && json.Unmarshal(raw, &cwd) == nil && cwd != r.Cwd {
			if params["cwd"], err = json.Marshal(r.Cwd); err != nil {
				return nil, err
			}
			changed = true
		}
	}
	for _, s := range servers {
		raw, ok := s["url"].(string)
		if !ok {
			if raw, ok = happierBridgeURL(s); !ok {
				continue // a stdio server: it runs in the session pod
			}
			// The bridge of Happier is a command of the daemon image; the session pod gets its target directly.
			delete(s, "command")
			delete(s, "args")
			delete(s, "env")
			s["type"] = "http"
		}
		u, perr := url.Parse(raw)
		if perr != nil || !isLoopback(u.Hostname()) {
			continue
		}
		port, aerr := strconv.Atoi(u.Port())
		if aerr != nil {
			continue
		}
		if r.OnPort != nil {
			if err := r.OnPort(port); err != nil {
				return nil, err
			}
		}
		p := u.EscapedPath()
		if p == "" {
			p = "/" // as an HTTP client sends it; the proxy route also needs the slash
		}
		target := r.Route(port) + p
		if u.RawQuery != "" {
			target += "?" + u.RawQuery
		}
		s["url"] = target
		headers, _ := s["headers"].([]any)
		s["headers"] = append(headers, map[string]any{"name": r.HeaderName, "value": r.HeaderValue})
		changed = true
	}
	for _, add := range r.Add {
		name, _ := add["name"].(string)
		kept := servers[:0]
		for _, s := range servers {
			if n, _ := s["name"].(string); n != name {
				kept = append(kept, s)
			}
		}
		servers = append(kept, add)
		changed = true
	}
	if !changed {
		return line, nil
	}
	if _, had := params["mcpServers"]; had || servers != nil {
		if servers == nil {
			servers = []map[string]any{}
		}
		if params["mcpServers"], err = json.Marshal(servers); err != nil {
			return nil, err
		}
	}
	if msg["params"], err = json.Marshal(params); err != nil {
		return nil, err
	}
	out, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	if bytes.HasSuffix(line, []byte("\n")) {
		out = append(out, '\n')
	}
	return out, nil
}

// happierBridgeURL gives the target of the stdio MCP bridge of Happier (happyMcpStdioBridge.mjs --url <loopback URL>).
// Happier gives its own MCP server always in this form, also when the agent can use HTTP.
func happierBridgeURL(s map[string]any) (string, bool) {
	args, _ := s["args"].([]any)
	bridge := false
	for i, a := range args {
		v, _ := a.(string)
		if strings.HasPrefix(path.Base(v), "happyMcpStdioBridge.") {
			bridge = true
		}
		if bridge && v == "--url" && i+1 < len(args) {
			u, ok := args[i+1].(string)
			return u, ok
		}
	}
	return "", false
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
