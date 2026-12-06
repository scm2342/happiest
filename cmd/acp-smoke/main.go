// acp-smoke is a minimal ACP client for tests (plan 03). It speaks newline-delimited JSON-RPC over the stdin and
// stdout of the agent command, as the Happier daemon does, and prints one JSON summary.
//
//	acp-smoke [--cwd DIR] [--load ID] [--mcp-http NAME=URL]... [--allow] [--timeout 10m]
//	          --prompt TEXT [--prompt TEXT]... -- COMMAND [ARGS...]
//
// Exit code 0: every prompt ended with stopReason "end_turn".
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, v); return nil }

type toolCall struct {
	T      int64  `json:"t"`
	Title  string `json:"title"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

type summary struct {
	Cmd                string           `json:"cmd"`
	Cwd                string           `json:"cwd"`
	AgentInfo          any              `json:"agentInfo,omitempty"`
	LoadSession        bool             `json:"loadSession"`
	SessionID          string           `json:"sessionId,omitempty"`
	Loaded             bool             `json:"loaded,omitempty"`
	Replies            []string         `json:"replies"`
	StopReasons        []string         `json:"stopReasons"`
	ToolCalls          []toolCall       `json:"toolCalls"`
	PermissionRequests []map[string]any `json:"permissionRequests"`
	Events             []map[string]any `json:"events"`
	InitializeMs       int64            `json:"initializeMs"`
	SessionReadyMs     int64            `json:"sessionReadyMs"`
	TotalMs            int64            `json:"totalMs"`
	Error              string           `json:"error,omitempty"`
	RPCError           map[string]any   `json:"rpcError,omitempty"`
}

type rpcMsg struct {
	ID     any             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  map[string]any  `json:"error"`
}

func main() {
	cwd, _ := os.Getwd()
	flag.StringVar(&cwd, "cwd", cwd, "working directory of the agent and of the session")
	load := flag.String("load", "", "session/load this ID instead of session/new")
	allow := flag.Bool("allow", false, "answer permission requests with allow (default: reject)")
	timeout := flag.Duration("timeout", 10*time.Minute, "limit for the whole run")
	var prompts, mcps list
	flag.Var(&prompts, "prompt", "a prompt (repeat)")
	flag.Var(&mcps, "mcp-http", "an HTTP MCP server NAME=URL (repeat)")
	var mcpHeaders list
	flag.Var(&mcpHeaders, "mcp-header", "a header NAME:VALUE for each HTTP MCP server (repeat), as the launcher sets the session token")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "acp-smoke: missing -- COMMAND")
		os.Exit(2)
	}
	start := time.Now()
	ms := func() int64 { return time.Since(start).Milliseconds() }
	sum := &summary{Cmd: strings.Join(flag.Args(), " "), Cwd: cwd, Replies: []string{}, StopReasons: []string{},
		ToolCalls: []toolCall{}, PermissionRequests: []map[string]any{}, Events: []map[string]any{}}

	cmd := exec.Command(flag.Arg(0), flag.Args()[1:]...)
	cmd.Dir = cwd
	cmd.Stderr = os.Stderr
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()

	finish := func(code int) {
		sum.TotalMs = ms()
		b, _ := json.MarshalIndent(sum, "", "  ")
		fmt.Println(string(b))
		stdin.Close()
		if cmd.Process != nil {
			done := make(chan struct{})
			go func() { _ = cmd.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				_ = cmd.Process.Kill()
			}
		}
		os.Exit(code)
	}
	if err := cmd.Start(); err != nil {
		sum.Error = "agent did not start: " + err.Error()
		cmd.Process = nil
		finish(1)
	}

	var mu sync.Mutex
	nextID := 1
	pending := map[int]chan rpcMsg{}
	var reply strings.Builder
	exited := make(chan struct{})
	write := func(m map[string]any) {
		m["jsonrpc"] = "2.0"
		b, _ := json.Marshal(m)
		mu.Lock()
		defer mu.Unlock()
		_, _ = stdin.Write(append(b, '\n'))
	}
	request := func(method string, params any) (json.RawMessage, error) {
		mu.Lock()
		id := nextID
		nextID++
		ch := make(chan rpcMsg, 1)
		pending[id] = ch
		mu.Unlock()
		write(map[string]any{"id": id, "method": method, "params": params})
		select {
		case m := <-ch:
			if m.Error != nil {
				sum.RPCError = m.Error
				return nil, fmt.Errorf("%s: %v", method, m.Error["message"])
			}
			return m.Result, nil
		case <-exited:
			return nil, fmt.Errorf("%s: agent exited before the answer", method)
		}
	}

	go func() {
		in := bufio.NewReaderSize(stdout, 1<<20)
		for {
			line, err := in.ReadBytes('\n')
			if len(line) > 0 {
				var m rpcMsg
				if json.Unmarshal(line, &m) != nil {
					sum.Events = append(sum.Events, map[string]any{"t": ms(), "nonJson": string(line)})
				} else if m.Method == "" && m.ID != nil {
					if f, ok := m.ID.(float64); ok {
						mu.Lock()
						ch := pending[int(f)]
						delete(pending, int(f))
						mu.Unlock()
						if ch != nil {
							ch <- m
						}
					}
				} else if m.Method == "session/update" {
					var p struct {
						Update struct {
							SessionUpdate string `json:"sessionUpdate"`
							Content       struct {
								Type, Text string
							} `json:"content"`
							Title, Kind, Status string
						} `json:"update"`
					}
					_ = json.Unmarshal(m.Params, &p)
					switch p.Update.SessionUpdate {
					case "agent_message_chunk":
						if p.Update.Content.Type == "text" {
							reply.WriteString(p.Update.Content.Text)
						}
					case "tool_call":
						sum.ToolCalls = append(sum.ToolCalls, toolCall{ms(), p.Update.Title, p.Update.Kind, p.Update.Status})
					}
				} else if m.Method == "session/request_permission" {
					var p struct {
						Options []struct {
							OptionID string `json:"optionId"`
							Kind     string `json:"kind"`
						} `json:"options"`
						ToolCall struct {
							Title string `json:"title"`
						} `json:"toolCall"`
					}
					_ = json.Unmarshal(m.Params, &p)
					want := "reject"
					if *allow {
						want = "allow"
					}
					outcome := map[string]any{"outcome": "cancelled"}
					answered := "cancelled"
					for _, o := range p.Options {
						if strings.HasPrefix(o.Kind, want) {
							outcome = map[string]any{"outcome": "selected", "optionId": o.OptionID}
							answered = o.Kind
							break
						}
					}
					sum.PermissionRequests = append(sum.PermissionRequests, map[string]any{"t": ms(), "tool": p.ToolCall.Title, "answered": answered})
					write(map[string]any{"id": m.ID, "result": map[string]any{"outcome": outcome}})
				} else if m.ID != nil {
					write(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "client does not implement " + m.Method}})
					sum.Events = append(sum.Events, map[string]any{"t": ms(), "refusedClientMethod": m.Method})
				}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					sum.Events = append(sum.Events, map[string]any{"t": ms(), "readError": err.Error()})
				}
				close(exited)
				return
			}
		}
	}()
	go func() {
		<-time.After(*timeout)
		sum.Error = fmt.Sprintf("timeout after %s", *timeout)
		finish(1)
	}()

	fail := func(err error) {
		sum.Error = err.Error()
		finish(1)
	}
	init, err := request("initialize", map[string]any{"protocolVersion": 1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false}})
	if err != nil {
		fail(err)
	}
	sum.InitializeMs = ms()
	var ir struct {
		AgentInfo         any `json:"agentInfo"`
		AgentCapabilities struct {
			LoadSession bool `json:"loadSession"`
		} `json:"agentCapabilities"`
	}
	_ = json.Unmarshal(init, &ir)
	sum.AgentInfo, sum.LoadSession = ir.AgentInfo, ir.AgentCapabilities.LoadSession

	servers := []any{}
	for _, m := range mcps {
		name, url, _ := strings.Cut(m, "=")
		headers := []any{}
		for _, h := range mcpHeaders {
			k, v, _ := strings.Cut(h, ":")
			headers = append(headers, map[string]any{"name": k, "value": v})
		}
		servers = append(servers, map[string]any{"type": "http", "name": name, "url": url, "headers": headers})
	}
	sid := *load
	if sid != "" {
		if _, err := request("session/load", map[string]any{"sessionId": sid, "cwd": cwd, "mcpServers": servers}); err != nil {
			fail(err)
		}
		sum.Loaded = true
	} else {
		r, err := request("session/new", map[string]any{"cwd": cwd, "mcpServers": servers})
		if err != nil {
			fail(err)
		}
		var nr struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(r, &nr)
		sid = nr.SessionID
	}
	sum.SessionID = sid
	sum.SessionReadyMs = ms()

	code := 0
	for _, p := range prompts {
		reply.Reset()
		r, err := request("session/prompt", map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": p}}})
		if err != nil {
			fail(err)
		}
		var pr struct {
			StopReason string `json:"stopReason"`
		}
		_ = json.Unmarshal(r, &pr)
		sum.StopReasons = append(sum.StopReasons, pr.StopReason)
		sum.Replies = append(sum.Replies, reply.String())
		if pr.StopReason != "end_turn" {
			code = 1
		}
	}
	finish(code)
}
