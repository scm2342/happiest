package proxy

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/scm2342/happiest/internal/kube"
	"github.com/scm2342/happiest/internal/session"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func startRegistry(t *testing.T) (*Registry, string) {
	t.Helper()
	reg := NewRegistry(quiet())
	sock := filepath.Join(t.TempDir(), "proxy.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() { _ = reg.Serve(l) }()
	return reg, sock
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

func TestLeaseLifecycle(t *testing.T) {
	reg, sock := startRegistry(t)
	lease, err := Register(sock, Registration{Key: "k1", ID: "S1", Pod: "hl-u-k1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(lease.Token) != 64 || !reg.HasPod("hl-u-k1") {
		t.Fatalf("token %q, registered %v", lease.Token, reg.HasPod("hl-u-k1"))
	}
	if reg.Permits(lease.Token, "k1", 4000) {
		t.Fatal("port permitted before PermitPort")
	}
	if err := lease.PermitPort(4000); err != nil {
		t.Fatal(err)
	}
	if !reg.Permits(lease.Token, "k1", 4000) || reg.Permits(lease.Token, "k2", 4000) || reg.Permits("x", "k1", 4000) {
		t.Fatal("wrong permits")
	}
	if _, err := Register(sock, Registration{Key: "k1", ID: "S1", Pod: "hl-u-k1"}); err == nil {
		t.Fatal("second registration of the same pod accepted")
	}
	lease.Close()
	waitFor(t, func() bool { return !reg.HasPod("hl-u-k1") })
	if _, ok := reg.Lookup(lease.Token); ok {
		t.Fatal("token still valid after close")
	}
}

func TestMCPRoute(t *testing.T) {
	var gotPath, gotHeader, gotOwn string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotHeader, gotOwn = r.URL.String(), r.Header.Get(SessionHeader), r.Header.Get("Authorization")
		_, _ = w.Write([]byte("mcp-ok"))
	}))
	defer backend.Close()
	port, _ := strconv.Atoi(backend.URL[len("http://127.0.0.1:"):])

	reg, sock := startRegistry(t)
	lease, err := Register(sock, Registration{Key: "k1", Pod: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	front := httptest.NewServer(Handler(reg, nil, quiet()))
	defer front.Close()

	call := func(token, key string, port int) (int, string) {
		req, _ := http.NewRequest("POST", front.URL+"/mcp/"+key+"/"+strconv.Itoa(port)+"/mcp?x=1", nil)
		if token != "" {
			req.Header.Set(SessionHeader, token)
		}
		req.Header.Set("Authorization", "Bearer happier-own")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	if code, _ := call(lease.Token, "k1", port); code != http.StatusForbidden {
		t.Fatalf("not permitted port: %d", code)
	}
	if err := lease.PermitPort(port); err != nil {
		t.Fatal(err)
	}
	if code, body := call(lease.Token, "k1", port); code != 200 || body != "mcp-ok" {
		t.Fatalf("permitted: %d %q", code, body)
	}
	if gotPath != "/mcp?x=1" || gotHeader != "" || gotOwn != "Bearer happier-own" {
		t.Fatalf("forwarded path %q, session header %q, own header %q", gotPath, gotHeader, gotOwn)
	}
	for _, c := range []struct {
		token, key string
	}{{"", "k1"}, {"wrong", "k1"}, {lease.Token, "k2"}} {
		if code, _ := call(c.token, c.key, port); code != http.StatusForbidden {
			t.Fatalf("token %q key %q: %d", c.token, c.key, code)
		}
	}
}

type fakePods struct {
	pods    []kube.Pod
	deleted []string
}

func (f *fakePods) ListPods(context.Context, string, string) ([]kube.Pod, error) { return f.pods, nil }
func (f *fakePods) DeletePod(_ context.Context, _, name string, _ int) error {
	f.deleted = append(f.deleted, name)
	return nil
}

func pod(name, daemon string, age time.Duration, now time.Time) kube.Pod {
	var p kube.Pod
	p.Metadata.Name = name
	p.Metadata.Labels = map[string]string{session.LabelDaemonUID: daemon}
	p.Metadata.CreationTimestamp = now.Add(-age)
	return p
}

func TestReaper(t *testing.T) {
	reg, sock := startRegistry(t)
	lease, err := Register(sock, Registration{Key: "a", Pod: "held"})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	now := time.Now()
	api := &fakePods{pods: []kube.Pod{
		pod("held", "me", time.Hour, now),
		pod("orphan", "me", time.Minute, now),
		pod("young", "me", time.Second, now),
		pod("old-daemon", "other", time.Second, now),
	}}
	rp := &Reaper{API: api, Registry: reg, User: "u", DaemonUID: "me", Grace: 10 * time.Second, Log: quiet(),
		Now: func() time.Time { return now }}
	got, err := rp.Once(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "orphan" || got[1] != "old-daemon" {
		t.Fatalf("deleted %v", got)
	}
}
