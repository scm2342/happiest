package funnelsrv

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/scm2342/happiest/internal/funnel"
)

func TestLocalSocketAndLock(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	lock, err := Lock(state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(state); !errors.Is(err, ErrLocked) {
		t.Fatalf("a second lock: %v", err)
	}
	srv := &Server{Svc: funnel.New(state, nil), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		SweepEvery: 20 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	local := filepath.Join(dir, "local.sock")
	runErr := make(chan error, 1)
	go func() { runErr <- srv.Run(ctx, filepath.Join(dir, "session.sock"), local) }()
	cl := Client{Socket: local}
	var err2 error
	for i := 0; i < 1000; i++ { // a loaded machine: up to 20 s
		if err2 = cl.Call("p", "scm", funnel.OpInit, funnel.Args{Project: "p", Owner: "scm"}, nil); err2 == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err2 != nil {
		select {
		case err := <-runErr:
			t.Fatalf("run: %v; call: %v", err, err2)
		default:
		}
		t.Fatal(err2)
	}
	var task funnel.Task
	if err := cl.Call("p", "scm", funnel.OpCreateItem, map[string]any{"type": "task", "title": "x",
		"acceptance": []string{"ok"}}, &task); err != nil || task.ID == "" {
		t.Fatalf("create_item: %v %+v", err, task)
	}
	if err := cl.Call("p", "scm", "bogus", nil, nil); err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("unknown tool: %v", err)
	}
	time.Sleep(60 * time.Millisecond) // a sweep runs without an error
	lock.Close()
}

// The hook Stop gets the input of Claude Code: background_tasks reaches the service (spike F0-1).
func TestHookStopInput(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	srv := &Server{Svc: funnel.New(filepath.Join(dir, "state"), nil), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess, local := filepath.Join(dir, "s.sock"), filepath.Join(dir, "l.sock")
	go func() { _ = srv.Run(ctx, sess, local) }()
	cl := Client{Socket: local}
	var err error
	for i := 0; i < 1000; i++ {
		if err = cl.Call("p", "scm", funnel.OpInit, funnel.Args{Project: "p", Owner: "scm"}, nil); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	var task funnel.Task
	if err := cl.Call("p", "scm", funnel.OpCreateItem, map[string]any{"type": "task", "title": "x", "role": "implementer",
		"acceptance": []string{"ok"}}, &task); err != nil {
		t.Fatal(err)
	}
	if err := cl.Call("p", "scm", funnel.OpMarkReady, map[string]any{"id": task.ID}, nil); err != nil {
		t.Fatal(err)
	}
	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sess)
	}}}
	stop := func(body string) string {
		req, _ := http.NewRequest(http.MethodPost, "http://funnel/hook/Stop", strings.NewReader(body))
		req.Header.Set(funnel.HeaderUser, "scm")
		req.Header.Set(funnel.HeaderSession, "S1")
		req.Header.Set(funnel.HeaderRole, funnel.RoleImplementer)
		req.Header.Set(funnel.HeaderProject, "p")
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if out := stop(`{"background_tasks":[{"type":"subagent","status":"running"}]}`); strings.Contains(out, "block") {
		t.Fatalf("a running sub-agent: %s", out)
	}
	if out := stop(`{"background_tasks":[]}`); !strings.Contains(out, `"decision":"block"`) || !strings.Contains(out, "next_item") {
		t.Fatalf("no sub-agent: %s", out)
	}
	if out := stop(`not json`); !strings.Contains(out, `"decision":"block"`) {
		t.Fatalf("input that is not JSON: %s", out)
	}
	// A session of the user (the role inbox): the Stop hook never blocks and makes the session idle for the
	// dispatcher; the hook UserPromptSubmit ends that.
	inbox := func(event string) string {
		req, _ := http.NewRequest(http.MethodPost, "http://funnel/hook/"+event, strings.NewReader(`{}`))
		req.Header.Set(funnel.HeaderUser, "scm")
		req.Header.Set(funnel.HeaderSession, "IN")
		req.Header.Set(funnel.HeaderRole, funnel.RoleInbox)
		req.Header.Set(funnel.HeaderProject, "p")
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return strings.TrimSpace(string(b))
	}
	idle := func() bool {
		var v funnel.DispatchView
		if err := cl.Call("p", "scm", funnel.OpDispatchView, nil, &v); err != nil {
			t.Fatal(err)
		}
		for _, sv := range v.Sessions {
			if sv.ID == "IN" {
				return !sv.IdleSince.IsZero()
			}
		}
		return false
	}
	srv.Svc.NoteSession(funnel.SessionInfo{ID: "IN", Role: funnel.RoleInbox, Project: "p"})
	srv.Svc.SessionRegistered("IN")
	if idle() {
		t.Fatal("a new session of the user is idle before a turn ended")
	}
	if out := inbox("Stop"); out != "{}" || !idle() {
		t.Fatalf("the Stop hook of the inbox: %s, idle %v", out, idle())
	}
	if out := inbox("UserPromptSubmit"); out != "{}" || idle() {
		t.Fatalf("the hook UserPromptSubmit of the inbox: %s, idle %v", out, idle())
	}
}

// Step F5: a session of the role inbox sees inbox and roadmap in tools/list and answers a batch in one tools/call; a
// worker session gets a tool error for inbox.
func TestInboxThroughMCP(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	svc := funnel.New(filepath.Join(dir, "state"), nil)
	srv := &Server{Svc: svc, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess, local := filepath.Join(dir, "s.sock"), filepath.Join(dir, "l.sock")
	go func() { _ = srv.Run(ctx, sess, local) }()
	cl := Client{Socket: local}
	var err error
	for i := 0; i < 1000; i++ {
		if err = cl.Call("p", "scm", funnel.OpInit, funnel.Args{Project: "p", Owner: "scm"}, nil); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	impl := funnel.Caller{User: "scm", Session: "I1", Role: funnel.RoleImplementer, Project: "p"}
	var ids []string
	for _, text := range []string{"a?", "b?"} {
		q, _, err := svc.Ask(impl, funnel.AskSpec{Text: text, Options: []string{"x", "y"}, Guess: "x"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, q.ID)
	}
	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sess)
	}}}
	rpc := func(session, role, body string) string {
		req, _ := http.NewRequest(http.MethodPost, "http://funnel/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(funnel.HeaderUser, "scm")
		req.Header.Set(funnel.HeaderSession, session)
		req.Header.Set(funnel.HeaderRole, role)
		req.Header.Set(funnel.HeaderProject, "p")
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	list := rpc("U1", funnel.RoleInbox, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if !strings.Contains(list, `"name":"inbox"`) || !strings.Contains(list, `"name":"roadmap"`) {
		t.Fatalf("tools/list of the inbox: %s", list)
	}
	in := rpc("U1", funnel.RoleInbox, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"inbox","arguments":{"limit":1}}}`)
	if strings.Contains(in, `"isError":true`) || !strings.Contains(in, `\"more\":1`) {
		t.Fatalf("inbox: %s", in)
	}
	ans := rpc("U1", funnel.RoleInbox, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"answer",
		"arguments":{"answers":[{"id":"`+ids[0]+`","option":2},{"id":"`+ids[1]+`","recommended":true}]}}}`)
	if strings.Contains(ans, `"isError":true`) || strings.Count(ans, `\"ok\":true`) != 2 {
		t.Fatalf("answer: %s", ans)
	}
	worker := rpc("I1", funnel.RoleImplementer, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"inbox","arguments":{}}}`)
	if !strings.Contains(worker, `"isError":true`) {
		t.Fatalf("inbox of an implementer: %s", worker)
	}

	// Question 119: the proxy says inbox for the whole life of the session; after start_updates the service uses the
	// role updates for its tools, its calls and its hooks.
	call := func(tool string) string {
		return rpc("U2", funnel.RoleInbox, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"`+tool+`","arguments":{}}}`)
	}
	if out := call("start_updates"); strings.Contains(out, `"isError":true`) || !strings.Contains(out, "updates session") {
		t.Fatalf("start_updates: %s", out)
	}
	if out := call("progress"); strings.Contains(out, `"isError":true`) {
		t.Fatalf("progress of the updates session: %s", out)
	}
	if out := call("settings"); !strings.Contains(out, `"isError":true`) {
		t.Fatalf("settings of the updates session: %s", out)
	}
	list = rpc("U2", funnel.RoleInbox, `{"jsonrpc":"2.0","id":6,"method":"tools/list"}`)
	if strings.Contains(list, `"name":"answer"`) || !strings.Contains(list, `"name":"progress"`) {
		t.Fatalf("tools/list of the updates session: %s", list)
	}
}
