package nixfwd

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// A client on the Unix socket of Connect reaches a command of Serve, both directions, and EOF reaches the command.
func TestConnectToServe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	// The command answers each line in upper case and, at EOF, writes "bye".
	go func() {
		_ = Serve(ctx, tl, []string{"sh", "-c", `while read -r l; do echo "$l" | tr a-z A-Z; done; echo bye`}, quiet)
	}()

	sock := filepath.Join(t.TempDir(), "nix.sock")
	ul, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = Connect(ctx, ul, tl.Addr().String(), quiet) }()

	for i := 0; i < 2; i++ { // two connections one after the other: a new command for each
		c, err := net.Dial("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		in := bufio.NewReader(c)
		if _, err := io.WriteString(c, "hello\n"); err != nil {
			t.Fatal(err)
		}
		if l, _ := in.ReadString('\n'); l != "HELLO\n" {
			t.Fatalf("connection %d: got %q", i, l)
		}
		_ = c.(*net.UnixConn).CloseWrite()
		rest, _ := io.ReadAll(in)
		if strings.TrimSpace(string(rest)) != "bye" {
			t.Fatalf("connection %d: after EOF got %q", i, rest)
		}
		c.Close()
	}
}

// Connect closes the client connection when the builder is not reachable.
func TestConnectWithoutBuilder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tl, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := tl.Addr().String()
	tl.Close()

	sock := filepath.Join(t.TempDir(), "nix.sock")
	ul, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = Connect(ctx, ul, addr, quiet) }()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if b, err := io.ReadAll(c); err != nil || len(b) != 0 {
		t.Fatalf("want a closed connection, got %q, %v", b, err)
	}
}

func TestServeStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	tl, _ := net.Listen("tcp", "127.0.0.1:0")
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, tl, []string{"cat"}, quiet) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not stop")
	}
}
