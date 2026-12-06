// mcp-test-server is an MCP server (streamable HTTP, JSON responses only) for the tests. It stands in for the MCP
// server of Happier, which listens on the loopback interface of the daemon. Tools: get_host_word -> HOSTWORD-99 (not
// a tool of Happier: happiest-proxy refuses it), session_status_get -> HOSTWORD-99 (a tool of Happier for the own
// session), and session_spawn_new -> "SPAWNED <the arguments as JSON>" (happiest-proxy checks its target and removes
// the fields of the caller).
//
//	mcp-test-server [--listen 127.0.0.1:0]   prints the URL on stdout
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
)

func result(msg map[string]any) (any, bool) {
	params, _ := msg["params"].(map[string]any)
	switch msg["method"] {
	case "initialize":
		v, _ := params["protocolVersion"].(string)
		if v == "" {
			v = "2025-06-18"
		}
		return map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "loopback-test", "version": "1.0.0"}}, true
	case "tools/list":
		schema := map[string]any{"type": "object", "properties": map[string]any{}}
		return map[string]any{"tools": []any{
			map[string]any{"name": "get_host_word",
				"description": "Returns the host word. Call this when asked for the host word.", "inputSchema": schema},
			map[string]any{"name": "session_status_get", "description": "Returns the host word too.", "inputSchema": schema},
			map[string]any{"name": "session_spawn_new", "description": "Starts a session.", "inputSchema": schema},
		}}, true
	case "tools/call":
		args, _ := json.Marshal(params["arguments"])
		log.Printf("tools/call %v %s", params["name"], args)
		text := "HOSTWORD-99"
		if params["name"] == "session_spawn_new" {
			text = "SPAWNED " + string(args)
		}
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}, true
	case "ping":
		return map[string]any{}, true
	}
	return nil, false
}

func main() {
	addr := flag.String("listen", "127.0.0.1:0", "address")
	flag.Parse()
	l, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("http://%s/mcp\n", l.Addr())
	_ = os.Stdout.Sync()
	log.Fatal(http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var msg map[string]any
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		log.Printf("%v (path %s)", msg["method"], r.URL.Path)
		id, hasID := msg["id"]
		if !hasID {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": id}
		if res, ok := result(msg); ok {
			reply["result"] = res
		} else {
			reply["error"] = map[string]any{"code": -32601, "message": fmt.Sprintf("unknown method %v", msg["method"])}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	})))
}
