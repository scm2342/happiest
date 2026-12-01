// Package bridge is acp-bridge, the first process of a session pod (plan 02): it accepts one TCP connection on
// the ACP port, starts the agent (claude-agent-acp) and connects the connection to the stdin and stdout of the
// agent. The adapter speaks only stdio (spike claude-agent-acp-host).
//
// One connection, one agent: when the connection closes, the agent gets EOF on stdin and stops (the adapter stops
// at once on EOF); when the agent stops, the connection closes. Then the bridge ends, and the pod ends
// (restartPolicy Never).
package bridge

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync/atomic"
	"time"
)

// Config of the bridge.
type Config struct {
	ACPAddr   string // ":7000"
	ReadyAddr string // ":7002", HTTP GET /ready for the readiness probe
	// ReadyCheckURL, if set, must answer 200 before /ready does (once). The session pod is new, and the
	// NetworkPolicy controller admits its IP only after some time; without this check, the first requests of the
	// agent to happiest-proxy can fail (spike k3s-vm).
	ReadyCheckURL string
	Command       []string
	// StopGrace is the time the agent has to stop after stdin EOF, before SIGKILL.
	StopGrace time.Duration
	Log       *slog.Logger
}

// Run serves one session and returns the exit code of the agent.
func Run(ctx context.Context, cfg Config) (int, error) {
	if len(cfg.Command) == 0 {
		return 2, errors.New("bridge: no agent command")
	}
	if cfg.StopGrace == 0 {
		cfg.StopGrace = 5 * time.Second
	}
	acp, err := net.Listen("tcp", cfg.ACPAddr)
	if err != nil {
		return 2, err
	}
	if cfg.ReadyAddr != "" {
		ready, err := net.Listen("tcp", cfg.ReadyAddr)
		if err != nil {
			acp.Close()
			return 2, err
		}
		// Ready while the bridge runs and (once) the check URL answers. The launcher connects only once.
		var reachable atomic.Bool
		client := &http.Client{Timeout: time.Second}
		srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if cfg.ReadyCheckURL != "" && !reachable.Load() {
				resp, err := client.Get(cfg.ReadyCheckURL)
				if err != nil {
					http.Error(w, "proxy not reachable: "+err.Error(), http.StatusServiceUnavailable)
					return
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					http.Error(w, "proxy: "+resp.Status, http.StatusServiceUnavailable)
					return
				}
				reachable.Store(true)
			}
			w.WriteHeader(http.StatusOK)
		})}
		go func() { _ = srv.Serve(ready) }()
		defer srv.Close()
	}

	type accepted struct {
		c   net.Conn
		err error
	}
	ch := make(chan accepted, 1)
	go func() {
		c, err := acp.Accept()
		ch <- accepted{c, err}
	}()
	var conn net.Conn
	select {
	case <-ctx.Done():
		acp.Close()
		return 143, nil
	case a := <-ch:
		if a.err != nil {
			acp.Close()
			return 2, a.err
		}
		conn = a.c
	}
	acp.Close() // no second connection
	defer conn.Close()
	cfg.Log.Info("connection", "from", conn.RemoteAddr().String())

	cmd := exec.Command(cfg.Command[0], cfg.Command[1:]...)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return 2, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 2, err
	}
	if err := cmd.Start(); err != nil {
		return 2, err
	}

	inDone := make(chan struct{})
	go func() { // connection -> agent
		_, _ = io.Copy(stdin, conn)
		stdin.Close()
		close(inDone)
	}()
	outDone := make(chan struct{})
	go func() { // agent -> connection
		_, _ = io.Copy(conn, stdout)
		if tcp, ok := conn.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
		close(outDone)
	}()

	exited := make(chan error, 1)
	go func() {
		<-outDone
		exited <- cmd.Wait()
	}()

	var waitErr error
	select {
	case waitErr = <-exited:
	case <-inDone:
		cfg.Log.Info("connection closed, waiting for the agent")
		select {
		case waitErr = <-exited:
		case <-time.After(cfg.StopGrace):
			cfg.Log.Warn("agent did not stop, killing it")
			_ = cmd.Process.Kill()
			waitErr = <-exited
		}
	case <-ctx.Done():
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case waitErr = <-exited:
		case <-time.After(cfg.StopGrace):
			_ = cmd.Process.Kill()
			waitErr = <-exited
		}
	}
	code := 0
	var ee *exec.ExitError
	if errors.As(waitErr, &ee) {
		code = ee.ExitCode()
	} else if waitErr != nil {
		return 2, waitErr
	}
	cfg.Log.Info("agent stopped", "code", code)
	return code, nil
}
