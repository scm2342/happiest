// stub-agent is an ACP agent for the VM tests (plan 03). It has no model: the last line of each prompt is a
// command, and the reply is the result (an unknown command echoes the prompt). Thus, a test can examine the sandbox from the inside without network access and without Claude.
//
//	echo TEXT         TEXT
//	read PATH         the content of the file, or ERR:<error>
//	write PATH TEXT   OK, or ERR:<error>
//	ls PATH           the names, or ERR:<error>
//	kernel            the content of /proc/version
//	id                <uid>:<gid>
//	env NAME          the value, or UNSET
//	connect HOST:PORT OK if a TCP connection opens in 3 s, else ERR:<error>
//	mcp NAME [TOOL [JSON]]  the result of the tool (default get_host_word) of the MCP server NAME (HTTP), with the
//	                  arguments JSON (default {}); a tool error gets the prefix "TOOLERR ", else ERR:<error>
//	mcp NAME -list    TOOLS <the names of tools/list>
//	post PATH [NAME:VALUE…] [JSON]  POST $HAPPIEST_PROXY_URL<PATH> with the session token (X-Happiest-Session), the
//	                  extra headers and the body JSON (default {}): "HTTP <status> <body>"
//	model [PATH]      POST $ANTHROPIC_BASE_URL<PATH> (default /v1/messages) with the token that Claude Code would
//	                  send (CLAUDE_CODE_OAUTH_TOKEN): "HTTP <status> <body>"
//	history           the earlier prompts of this session, separated by " | "
//	permit            sends session/request_permission to the client and waits up to $STUB_AGENT_PERMIT_TIMEOUT
//	                  (default 20 s): "PERMIT <optionId>", "PERMIT cancelled", "PERMIT error <message>" or
//	                  "PERMIT timeout"
//
// With STUB_AGENT_ON_PROMPT=<program>, each prompt runs the program with the text of the prompt on stdin (and the
// ACP session ID in STUB_AGENT_SESSION); the reply is its standard output. The VM test funnel-dispatch uses it for a
// worker of the work funnel. Without the variable, the commands above apply.
//
// With STUB_AGENT_TRACE=<file>, the agent appends one line for each ACP message that it gets: its PID, the method
// (or "response <id>") and the session ID. The file also gets "<pid> start" at each start and "<pid> permit <result>".
//
// The sessions are kept in $CLAUDE_CONFIG_DIR/stub-sessions/<id>.json, as Claude Code keeps its sessions in its
// configuration directory: session/load in a new pod works only with the same configuration directory.
// The agent stops when stdin closes, as claude-agent-acp does.
package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type mcpServer struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Headers []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"headers"`
}

type state struct {
	mcp     []mcpServer
	History []string `json:"history"`
}

var (
	lines    = make(chan []byte, 64)
	sessions = map[string]*state{}
	out      = json.NewEncoder(os.Stdout)
	dir      = filepath.Join(envOr("CLAUDE_CONFIG_DIR", os.TempDir()), "stub-sessions")
)

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func send(m map[string]any) {
	m["jsonrpc"] = "2.0"
	_ = out.Encode(m)
}

func save(id string) {
	_ = os.MkdirAll(dir, 0o700)
	b, _ := json.Marshal(sessions[id])
	_ = os.WriteFile(filepath.Join(dir, id+".json"), b, 0o600)
}

func errText(err error) string { return "ERR:" + err.Error() }

func trace(format string, a ...any) {
	path := os.Getenv("STUB_AGENT_TRACE")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%d "+format+"\n", append([]any{os.Getpid()}, a...)...)
}

// permit asks the client for a permission, as Claude Code does before a tool call. The client must see a tool call
// first (Happier withdraws a request without one). Other messages that arrive while it waits are handled.
func permit(sessionID string) string {
	const toolCallID = "stub-permit-1"
	send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": sessionID,
		"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": toolCallID, "title": "stub permit",
			"kind": "execute", "status": "pending", "rawInput": map[string]any{"command": "true"}}}})
	reqID := "stub-permit-req"
	send(map[string]any{"id": reqID, "method": "session/request_permission", "params": map[string]any{
		"sessionId": sessionID,
		"toolCall": map[string]any{"toolCallId": toolCallID, "title": "stub permit", "kind": "execute",
			"status": "pending", "rawInput": map[string]any{"command": "true"}},
		"options": []any{
			map[string]any{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
			map[string]any{"optionId": "reject", "name": "Reject", "kind": "reject_once"},
		}}})
	timeout := 20 * time.Second
	if d, err := time.ParseDuration(os.Getenv("STUB_AGENT_PERMIT_TIMEOUT")); err == nil {
		timeout = d
	}
	deadline := time.After(timeout)
	for {
		select {
		case <-deadline:
			trace("permit timeout")
			return "PERMIT timeout"
		case line, ok := <-lines:
			if !ok {
				return "PERMIT error stdin closed"
			}
			var m struct {
				ID     any `json:"id"`
				Result struct {
					Outcome struct {
						Outcome  string `json:"outcome"`
						OptionID string `json:"optionId"`
					} `json:"outcome"`
				} `json:"result"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(line, &m) == nil && m.ID == reqID {
				trace("response %s", reqID)
				if m.Error != nil {
					return "PERMIT error " + m.Error.Message
				}
				if m.Result.Outcome.Outcome == "selected" {
					return "PERMIT " + m.Result.Outcome.OptionID
				}
				return "PERMIT " + m.Result.Outcome.Outcome
			}
			handle(line)
		}
	}
}

// post sends a POST through happiest-proxy with the session token and extra headers (a test can forge a header).
func post(arg string) string {
	path, rest, _ := strings.Cut(arg, " ")
	var headers [][2]string
	body := "{}"
	for rest != "" {
		rest = strings.TrimSpace(rest)
		if strings.HasPrefix(rest, "{") || strings.HasPrefix(rest, "[") {
			body = rest
			break
		}
		var tok string
		tok, rest, _ = strings.Cut(rest, " ")
		if k, v, ok := strings.Cut(tok, ":"); ok {
			headers = append(headers, [2]string{k, v})
		}
	}
	req, err := http.NewRequest("POST", os.Getenv("HAPPIEST_PROXY_URL")+path, strings.NewReader(body))
	if err != nil {
		return errText(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Happiest-Session", os.Getenv("HAPPIEST_SESSION_TOKEN"))
	for _, h := range headers {
		req.Header.Set(h[0], h[1])
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return errText(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	return fmt.Sprintf("HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(b)))
}

func callMCPArgs(s mcpServer, tool, args string) (string, error) {
	post := func(id int, method string, params any) (map[string]any, error) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		req, _ := http.NewRequest("POST", s.URL, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		for _, h := range s.Headers {
			req.Header.Set(h.Name, h.Value)
		}
		resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		var r map[string]any
		return r, json.NewDecoder(resp.Body).Decode(&r)
	}
	if _, err := post(1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "stub", "version": "1"}}); err != nil {
		return "", err
	}
	if tool == "" {
		r, err := post(2, "tools/list", map[string]any{})
		if err != nil {
			return "", err
		}
		res, _ := r["result"].(map[string]any)
		tools, _ := res["tools"].([]any)
		var names []string
		for _, t := range tools {
			tm, _ := t.(map[string]any)
			n, _ := tm["name"].(string)
			names = append(names, n)
		}
		return "TOOLS " + strings.Join(names, ","), nil
	}
	var arguments any = map[string]any{}
	if args != "" {
		if err := json.Unmarshal([]byte(args), &arguments); err != nil {
			return "", fmt.Errorf("arguments: %w", err)
		}
	}
	r, err := post(2, "tools/call", map[string]any{"name": tool, "arguments": arguments})
	if err != nil {
		return "", err
	}
	res, _ := r["result"].(map[string]any)
	content, _ := res["content"].([]any)
	if len(content) == 0 {
		return "", errors.New("no content")
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	if isErr, _ := res["isError"].(bool); isErr {
		return "TOOLERR " + text, nil
	}
	return text, nil
}

// command is the last non-empty line of the prompt: Happier puts its own text (for example a context block that
// starts with "#") before the message of the user.
// onPrompt runs the program of STUB_AGENT_ON_PROMPT for one prompt.
func onPrompt(prog, sessionID, text string) string {
	cmd := exec.Command(prog)
	cmd.Stdin = strings.NewReader(text)
	cmd.Env = append(os.Environ(), "STUB_AGENT_SESSION="+sessionID)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return strings.TrimSpace(string(out)) + " ERR:" + err.Error()
	}
	return strings.TrimSpace(string(out))
}

func command(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

func run(st *state, sessionID, text string) string {
	if prog := os.Getenv("STUB_AGENT_ON_PROMPT"); prog != "" {
		return onPrompt(prog, sessionID, text)
	}
	cmd, arg, _ := strings.Cut(command(text), " ")
	switch cmd {
	case "echo":
		return arg
	case "read":
		b, err := os.ReadFile(arg)
		if err != nil {
			return errText(err)
		}
		return strings.TrimSpace(string(b))
	case "write":
		p, content, _ := strings.Cut(arg, " ")
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			return errText(err)
		}
		return "OK"
	case "ls":
		es, err := os.ReadDir(arg)
		if err != nil {
			return errText(err)
		}
		var names []string
		for _, e := range es {
			names = append(names, e.Name())
		}
		sort.Strings(names)
		return strings.Join(names, " ")
	case "kernel":
		b, err := os.ReadFile("/proc/version")
		if err != nil {
			return errText(err)
		}
		return strings.TrimSpace(string(b))
	case "id":
		return fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	case "env":
		if v, ok := os.LookupEnv(arg); ok {
			return v
		}
		return "UNSET"
	case "connect":
		c, err := net.DialTimeout("tcp", arg, 3*time.Second)
		if err != nil {
			return errText(err)
		}
		c.Close()
		return "OK"
	case "model":
		path := arg
		if path == "" {
			path = "/v1/messages"
		}
		req, _ := http.NewRequest("POST", os.Getenv("ANTHROPIC_BASE_URL")+path, strings.NewReader(`{"model":"stub"}`))
		req.Header.Set("Authorization", "Bearer "+os.Getenv("CLAUDE_CODE_OAUTH_TOKEN"))
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		if err != nil {
			return errText(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Sprintf("HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(b)))
	case "permit":
		r := permit(sessionID)
		trace("permit %s", r)
		return r
	case "history":
		h := st.History
		if len(h) > 0 {
			h = h[:len(h)-1]
		}
		return strings.Join(h, " | ")
	case "post":
		return post(arg)
	case "mcp":
		server, tool, _ := strings.Cut(arg, " ")
		tool, args, _ := strings.Cut(tool, " ")
		if tool == "" {
			tool = "get_host_word"
		}
		if tool == "-list" {
			tool = ""
		}
		for _, s := range st.mcp {
			if s.Name == server {
				r, err := callMCPArgs(s, tool, args)
				if err != nil {
					return errText(err)
				}
				return r
			}
		}
		return "ERR:no such server"
	}
	const max = 2000
	if len(text) > max {
		text = text[:max] + "…"
	}
	return "ERR:unknown command " + cmd + "\n\nThe prompt as the stub agent got it:\n\n" + text
}

func handle(line []byte) {
	var msg struct {
		ID     any             `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(line, &msg); err != nil {
		return
	}
	var p struct {
		SessionID  string      `json:"sessionId"`
		MCPServers []mcpServer `json:"mcpServers"`
		Prompt     []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"prompt"`
	}
	_ = json.Unmarshal(msg.Params, &p)
	if msg.Method != "" {
		trace("%s %s", msg.Method, p.SessionID)
	} else if msg.ID != nil {
		trace("response %v", msg.ID)
	}
	switch msg.Method {
	case "initialize":
		send(map[string]any{"id": msg.ID, "result": map[string]any{"protocolVersion": 1,
			"agentInfo":         map[string]any{"name": "stub-agent", "version": "1"},
			"agentCapabilities": map[string]any{"loadSession": true, "mcpCapabilities": map[string]any{"http": true}},
			"authMethods":       []any{}}})
	case "session/new":
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		id := hex.EncodeToString(b)
		sessions[id] = &state{mcp: p.MCPServers}
		save(id)
		send(map[string]any{"id": msg.ID, "result": map[string]any{"sessionId": id}})
	case "session/load":
		b, err := os.ReadFile(filepath.Join(dir, p.SessionID+".json"))
		st := &state{}
		if err == nil {
			err = json.Unmarshal(b, st)
		}
		if err != nil {
			send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32002, "message": "session not found: " + err.Error()}})
			return
		}
		st.mcp = p.MCPServers
		sessions[p.SessionID] = st
		send(map[string]any{"id": msg.ID, "result": map[string]any{}})
	case "session/prompt":
		st, ok := sessions[p.SessionID]
		if !ok {
			send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32002, "message": "unknown session"}})
			return
		}
		var text strings.Builder
		for _, part := range p.Prompt {
			if part.Type == "text" {
				text.WriteString(part.Text)
			}
		}
		st.History = append(st.History, text.String())
		save(p.SessionID)
		reply := run(st, p.SessionID, text.String())
		send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": p.SessionID,
			"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": reply}}}})
		send(map[string]any{"id": msg.ID, "result": map[string]any{"stopReason": "end_turn"}})
	default:
		if msg.ID != nil {
			send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32601, "message": "unknown method " + msg.Method}})
		}
	}
}

func main() {
	trace("start")
	go func() {
		in := bufio.NewReaderSize(os.Stdin, 1<<20)
		for {
			line, err := in.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				lines <- line
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					fmt.Fprintln(os.Stderr, "stub-agent:", err)
				}
				close(lines)
				return
			}
		}
	}()
	for line := range lines {
		handle(line)
	}
}
