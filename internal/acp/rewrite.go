// Package acp changes the few ACP messages that the launcher must change on their way to the session pod.
package acp

import (
	"bytes"
	"encoding/json"
	"net"
	"net/url"
	"strconv"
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
}

var sessionMethods = map[string]bool{"session/new": true, "session/load": true, "session/resume": true}

// Line changes one JSON-RPC line. Lines that need no change come back unchanged (the same slice).
// A line that is not JSON, or not a session request with MCP servers, is not changed.
func (r MCPRewrite) Line(line []byte) ([]byte, error) {
	if !bytes.Contains(line, []byte(`"mcpServers"`)) {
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
	if err := json.Unmarshal(params["mcpServers"], &servers); err != nil {
		return line, nil
	}
	changed := false
	var err error
	for _, s := range servers {
		raw, ok := s["url"].(string)
		if !ok {
			continue // a stdio server: it runs in the session pod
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
		target := r.Route(port) + u.EscapedPath()
		if u.RawQuery != "" {
			target += "?" + u.RawQuery
		}
		s["url"] = target
		headers, _ := s["headers"].([]any)
		s["headers"] = append(headers, map[string]any{"name": r.HeaderName, "value": r.HeaderValue})
		changed = true
	}
	if !changed {
		return line, nil
	}
	if params["mcpServers"], err = json.Marshal(servers); err != nil {
		return nil, err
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

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
