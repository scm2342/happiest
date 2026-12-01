package bridge

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func dial(t *testing.T, addr string) *net.TCPConn {
	t.Helper()
	for i := 0; i < 200; i++ {
		if c, err := net.Dial("tcp", addr); err == nil {
			return c.(*net.TCPConn)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("bridge does not listen")
	return nil
}

type result struct {
	code int
	err  error
}

func start(t *testing.T, cmd ...string) (string, chan result) {
	t.Helper()
	addr := freeAddr(t)
	done := make(chan result, 1)
	go func() {
		code, err := Run(context.Background(), Config{ACPAddr: addr, Command: cmd, StopGrace: time.Second,
			Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
		done <- result{code, err}
	}()
	return addr, done
}

func TestEchoUntilEOF(t *testing.T) {
	addr, done := start(t, "cat")
	c := dial(t, addr)
	if _, err := c.Write([]byte("{\"x\":1}\n")); err != nil {
		t.Fatal(err)
	}
	_ = c.CloseWrite() // stdin EOF for the agent
	got, _ := io.ReadAll(c)
	if string(got) != "{\"x\":1}\n" {
		t.Fatalf("got %q", got)
	}
	r := <-done
	if r.err != nil || r.code != 0 {
		t.Fatalf("Run = %d %v", r.code, r.err)
	}
}

func TestAgentExitClosesConnection(t *testing.T) {
	addr, done := start(t, "sh", "-c", "echo bye; exit 3")
	c := dial(t, addr)
	got, _ := io.ReadAll(c)
	if string(got) != "bye\n" {
		t.Fatalf("got %q", got)
	}
	if r := <-done; r.code != 3 {
		t.Fatalf("code %d %v", r.code, r.err)
	}
}

func TestSecondConnectionRefused(t *testing.T) {
	addr, done := start(t, "cat")
	c := dial(t, addr)
	time.Sleep(50 * time.Millisecond)
	if c2, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
		c2.Close()
		t.Fatal("second connection accepted")
	}
	c.Close()
	<-done
}

func TestAgentThatIgnoresEOFIsKilled(t *testing.T) {
	addr, done := start(t, "sh", "-c", "exec sleep 30")
	c := dial(t, addr)
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	c.Close()
	r := <-done
	if time.Since(start) > 5*time.Second || r.err != nil {
		t.Fatalf("took %s, err %v", time.Since(start), r.err)
	}
}

func TestReadyWaitsForTheCheckURL(t *testing.T) {
	var up atomic.Bool
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer proxy.Close()
	acp, ready := freeAddr(t), freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_, _ = Run(ctx, Config{ACPAddr: acp, ReadyAddr: ready, ReadyCheckURL: proxy.URL + "/healthz", Command: []string{"cat"},
			Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	}()
	get := func() int {
		for i := 0; i < 200; i++ {
			if resp, err := http.Get("http://" + ready + "/ready"); err == nil {
				resp.Body.Close()
				return resp.StatusCode
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("no readiness endpoint")
		return 0
	}
	if code := get(); code != http.StatusServiceUnavailable {
		t.Fatalf("ready before the proxy: %d", code)
	}
	up.Store(true)
	if code := get(); code != http.StatusOK {
		t.Fatalf("not ready after the proxy: %d", code)
	}
	up.Store(false)
	if code := get(); code != http.StatusOK {
		t.Fatalf("ready must stay once reached: %d", code)
	}
}
