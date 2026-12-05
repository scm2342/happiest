package funnelsrv

import (
	"context"
	"errors"
	"io"
	"log/slog"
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
