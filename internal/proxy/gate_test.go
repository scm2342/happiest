package proxy

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/scm2342/happiest/internal/kube"
	"github.com/scm2342/happiest/internal/metrics"
)

// fakeMachine is the Dial of the tests: it records the credential and answers each line in upper case.
type fakeMachine struct {
	mu    sync.Mutex
	creds []BuildCredential
	hold  chan struct{} // nil: answer at once; else each connection waits for a close of hold
}

func (f *fakeMachine) dial(_ context.Context, m BuildMachine, c BuildCredential) (io.ReadWriteCloser, error) {
	f.mu.Lock()
	f.creds = append(f.creds, c)
	hold := f.hold
	f.mu.Unlock()
	a, b := net.Pipe()
	go func() {
		defer b.Close()
		if hold != nil {
			<-hold
		}
		in := bufio.NewScanner(b)
		for in.Scan() {
			if _, err := io.WriteString(b, strings.ToUpper(in.Text())+"@"+m.Host+"\n"); err != nil {
				return
			}
		}
	}()
	return a, nil
}

func (f *fakeMachine) credentials() []BuildCredential {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]BuildCredential{}, f.creds...)
}

func sessionPodAt(name, ip string) kube.Pod {
	var p kube.Pod
	p.Metadata.Name = name
	p.Status.PodIP = ip
	return p
}

// gateSetup: a gate for the user sven with the workspaces w1 (on the list) and w2 (not on the list).
func gateSetup(t *testing.T, g *Gate) (string, *Registry, *fakeMachine) {
	t.Helper()
	reg, sock := startRegistry(t)
	for _, r := range []Registration{
		{Key: "k1", ID: "s1", Pod: "happier-s1", Project: "w1"},
		{Key: "k2", ID: "s2", Pod: "happier-s2", Project: "w2"},
		{Key: "k3", ID: "s3", Pod: "happier-s3"},
	} {
		lease, err := Register(sock, r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { lease.Close() })
	}
	fm := &fakeMachine{}
	g.Registry = reg
	g.Pods = &fakePods{pods: []kube.Pod{sessionPodAt("happier-s1", "10.42.0.11"), sessionPodAt("happier-s2", "10.42.0.12"),
		sessionPodAt("happier-s3", "10.42.0.13"), sessionPodAt("happier-gone", "10.42.0.14")}}
	g.Namespace, g.User = "happiest-sven", "sven"
	g.Log = quiet()
	if g.Machines == nil {
		g.Machines = []BuildMachine{{Host: "m1", HostKey: "ssh-ed25519 AAAA", MaxJobs: 4}}
	}
	if g.Workspaces == nil {
		g.Workspaces = []string{"w1"}
	}
	if g.Dial == nil {
		g.Dial = fm.dial
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = g.Serve(ctx, l) }()
	return l.Addr().String(), reg, fm
}

func gateCall(t *testing.T, addr string, req map[string]string) (map[string]any, net.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	b, _ := json.Marshal(req)
	if _, err := c.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
	in := bufio.NewReader(c)
	line, err := in.ReadString('\n')
	if err != nil {
		t.Fatalf("no reply: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(line), &out); err != nil {
		t.Fatalf("reply %q: %v", line, err)
	}
	return out, c, in
}

// The Nix builder asks for the source IP of a connection: a session in a workspace on the list gets the entry of the
// gate (kvm mandatory, the limit of the user as maxJobs); other sessions and unknown IPs get none.
func TestGateLookup(t *testing.T) {
	g := &Gate{MaxParallel: 2, Machines: []BuildMachine{
		{Host: "m1", HostKey: "ssh-ed25519 AAAA", MaxJobs: 4, Features: []string{"kvm", "nixos-test", "big-parallel"}},
		{Host: "m2", HostKey: "ssh-ed25519 BBBB", MaxJobs: 1, Features: []string{"nixos-test", "kvm"}},
	}}
	addr, _, _ := gateSetup(t, g)
	for _, c := range []struct{ ip, workspace, builders string }{
		{"10.42.0.11", "w1", "ssh-ng://happiest-gate-w1-m0 x86_64-linux - 2 1 big-parallel,kvm,nixos-test kvm ; " +
			"ssh-ng://happiest-gate-w1-m1 x86_64-linux - 1 1 kvm,nixos-test kvm"},
		{"10.42.0.12", "w2", ""},
		{"10.42.0.13", "", ""},
		{"10.42.0.14", "", ""}, // a pod that no launcher holds
		{"10.42.0.99", "", ""},
	} {
		out, _, _ := gateCall(t, addr, map[string]string{"op": "lookup", "ip": c.ip})
		ws, _ := out["workspace"].(string)
		b, _ := out["builders"].(string)
		if ws != c.workspace || b != c.builders {
			t.Errorf("%s: %v", c.ip, out)
		}
	}
}

// A machine with allBuilds (plan 09, question 92): its entry has no mandatory feature, and the reply tells the
// builder to build nothing itself. A workspace that is not on the list gets nothing of it.
func TestGateLookupAllBuilds(t *testing.T) {
	g := &Gate{MaxParallel: 3, Machines: []BuildMachine{
		{Host: "host", HostKey: "ssh-ed25519 AAAA", MaxJobs: 8, Features: []string{"nixos-test", "kvm"}, AllBuilds: true},
	}}
	addr, _, _ := gateSetup(t, g)
	out, _, _ := gateCall(t, addr, map[string]string{"op": "lookup", "ip": "10.42.0.11"})
	if b, _ := out["builders"].(string); b != "ssh-ng://happiest-gate-w1-m0 x86_64-linux - 3 1 kvm,nixos-test -" ||
		out["noLocal"] != true {
		t.Errorf("a workspace on the list: %v", out)
	}
	out, _, _ = gateCall(t, addr, map[string]string{"op": "lookup", "ip": "10.42.0.12"})
	if out["builders"] != nil || out["noLocal"] != nil {
		t.Errorf("a workspace not on the list: %v", out)
	}
}

// "*" in the list stands for each workspace (question 112), not for a session outside a workspace.
func TestGateAllWorkspaces(t *testing.T) {
	g := &Gate{MaxParallel: 1, Machines: []BuildMachine{
		{Host: "host", HostKey: "ssh-ed25519 AAAA", MaxJobs: 8, Features: []string{"kvm"}, AllBuilds: true},
	}}
	addr, _, _ := gateSetup(t, g)
	g.Workspaces = []string{AllWorkspaces}
	for ip, want := range map[string]string{
		"10.42.0.11": "ssh-ng://happiest-gate-w1-m0 x86_64-linux - 1 1 kvm -",
		"10.42.0.12": "ssh-ng://happiest-gate-w2-m0 x86_64-linux - 1 1 kvm -",
		"10.42.0.13": "",
		"10.42.0.14": "",
	} {
		out, _, _ := gateCall(t, addr, map[string]string{"op": "lookup", "ip": ip})
		if b, _ := out["builders"].(string); b != want {
			t.Errorf("%s: %v", ip, out)
		}
	}
	// The list permits the build (the next refusal is the credential); the name must still be one of a workspace.
	out, _, _ := gateCall(t, addr, map[string]string{"op": "build", "target": "w2-m0"})
	if e, _ := out["error"].(string); !strings.Contains(e, "HAPPIEST_NIXBUILD_TOKEN") {
		t.Errorf("a build of w2: %v", out)
	}
	for _, target := range []string{"*-m0", "-m0"} {
		out, _, _ := gateCall(t, addr, map[string]string{"op": "build", "target": target})
		if e, _ := out["error"].(string); !strings.Contains(e, "buildWorkspaces") {
			t.Errorf("the target %q: %v", target, out)
		}
	}
}

// A build: the gate checks the list again, takes the credential (the token of the user first, else the key of the
// admin) and copies the bytes in both directions.
func TestGateBuild(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "ssh-key")
	g := &Gate{MaxParallel: 2, QueueTimeout: time.Minute, KeyFile: keyFile}
	addr, _, fm := gateSetup(t, g)

	out, _, _ := gateCall(t, addr, map[string]string{"op": "build", "target": "w2-m0"})
	if e, _ := out["error"].(string); !strings.Contains(e, "buildWorkspaces") {
		t.Fatalf("a workspace not on the list: %v", out)
	}
	out, _, _ = gateCall(t, addr, map[string]string{"op": "build", "target": "w1-m0"})
	if e, _ := out["error"].(string); !strings.Contains(e, "HAPPIEST_NIXBUILD_TOKEN") || !strings.Contains(e, "happiest-build-sven") {
		t.Fatalf("without a credential: %v", out)
	}
	if len(fm.credentials()) != 0 {
		t.Fatal("a refused build reached a machine")
	}

	if err := os.WriteFile(keyFile, []byte("KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, c, in := gateCall(t, addr, map[string]string{"op": "build", "target": "w1-m0"})
	if out["ok"] != true {
		t.Fatalf("with the key of the admin: %v", out)
	}
	if _, err := io.WriteString(c, "hello\n"); err != nil {
		t.Fatal(err)
	}
	if l, _ := in.ReadString('\n'); l != "HELLO@m1\n" {
		t.Fatalf("through the gate: %q", l)
	}
	c.Close()
	if cr := fm.credentials(); len(cr) != 1 || cr[0].Source != "admin" || cr[0].KeyFile != keyFile || cr[0].Token != "" {
		t.Fatalf("credential: %+v", cr)
	}

	g.SetToken("nbt-user")
	out, c, _ = gateCall(t, addr, map[string]string{"op": "build", "target": "w1-m0"})
	c.Close()
	if cr := fm.credentials(); out["ok"] != true || len(cr) != 2 || cr[1].Source != "token" || cr[1].Token != "nbt-user" {
		t.Fatalf("the token of the user has priority: %v %+v", out, cr)
	}
}

// The connection limit of the user: one connection at a time, the next one waits; after the time in the queue it
// is refused. When a connection ends, a waiting one starts.
func TestGateQueue(t *testing.T) {
	g := &Gate{MaxParallel: 1, MaxConnections: 1, QueueTimeout: 300 * time.Millisecond}
	g.SetToken("tok")
	mx := metrics.New(nil)
	g.Metrics = mx
	addr, _, _ := gateSetup(t, g)

	out, first, _ := gateCall(t, addr, map[string]string{"op": "build", "target": "w1-m0"})
	if out["ok"] != true {
		t.Fatalf("first: %v", out)
	}
	start := time.Now()
	out, _, _ = gateCall(t, addr, map[string]string{"op": "build", "target": "w1-m0"})
	if e, _ := out["error"].(string); !strings.Contains(e, "queue") || time.Since(start) < 250*time.Millisecond {
		t.Fatalf("second at the limit: %v after %s", out, time.Since(start))
	}

	g.QueueTimeout = 10 * time.Second
	got := make(chan map[string]any, 1)
	go func() {
		out, _, _ := gateCall(t, addr, map[string]string{"op": "build", "target": "w1-m0"})
		got <- out
	}()
	waitFor(t, func() bool { return g.Waiting() == 1 })
	if g.Running() != 1 {
		t.Fatalf("running: %d", g.Running())
	}
	first.Close()
	select {
	case out := <-got:
		if out["ok"] != true {
			t.Fatalf("the waiting build: %v", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting build did not start after the first one ended")
	}
	var sb strings.Builder
	mx.Write(&sb)
	if !strings.Contains(sb.String(), `happiest_builds_total{credential="token",machine="",result="queue_timeout"} 1`) {
		t.Fatalf("metrics:\n%s", sb.String())
	}
}

// The entry names the machine: all connections of one build reach the same machine. A bad index is refused.
func TestGateMachines(t *testing.T) {
	g := &Gate{MaxParallel: 3, QueueTimeout: time.Second, Machines: []BuildMachine{
		{Host: "m1", HostKey: "k", MaxJobs: 1}, {Host: "m2", HostKey: "k", MaxJobs: 1}}}
	g.SetToken("tok")
	addr, _, _ := gateSetup(t, g)
	for _, c := range []struct{ target, host string }{{"w1-m0", "m1"}, {"w1-m1", "m2"}, {"w1-m1", "m2"}} {
		out, conn, in := gateCall(t, addr, map[string]string{"op": "build", "target": c.target})
		if out["ok"] != true {
			t.Fatalf("%s: %v", c.target, out)
		}
		_, _ = io.WriteString(conn, "x\n")
		if l, _ := in.ReadString('\n'); l != "X@"+c.host+"\n" {
			t.Fatalf("%s: %q", c.target, l)
		}
	}
	for _, bad := range []string{"w1-m2", "w1-m01", "w1", "w1-mx", "w2-m0"} {
		out, _, _ := gateCall(t, addr, map[string]string{"op": "build", "target": bad})
		if out["error"] == nil {
			t.Errorf("%s: %v", bad, out)
		}
	}
}

// A bad request gets an error, also an unknown operation.
func TestGateBadRequest(t *testing.T) {
	addr, _, _ := gateSetup(t, &Gate{MaxParallel: 1})
	out, _, _ := gateCall(t, addr, map[string]string{"op": "shell"})
	if out["error"] == nil {
		t.Fatalf("unknown op: %v", out)
	}
}

func TestParseBuildMachines(t *testing.T) {
	ms, err := ParseBuildMachines(`[{"host":"eu.nixbuild.net","hostKey":"ssh-ed25519 AAAA"}]`)
	if err != nil || len(ms) != 1 || ms[0].Port != 22 || ms[0].MaxJobs != 4 || ms[0].User != "root" ||
		ms[0].TokenUser != "authtoken" || strings.Join(ms[0].Features, ",") != "kvm,nixos-test" {
		t.Fatalf("defaults: %+v %v", ms, err)
	}
	ms, err = ParseBuildMachines(`[{"host":"h","hostKey":"k","features":["big-parallel"],"allBuilds":true}]`)
	if err != nil || !ms[0].AllBuilds || strings.Join(ms[0].Features, ",") != "big-parallel" {
		t.Fatalf("allBuilds without kvm: %+v %v", ms, err)
	}
	for _, bad := range []string{`[{"hostKey":"k"}]`, `[{"host":"h"}]`, `[{"host":"h","hostKey":"k","features":["big-parallel"]}]`, `{`} {
		if _, err := ParseBuildMachines(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// The registration gives the token to the gate; the registry does not keep it.
func TestNixbuildTokenFromTheRegistration(t *testing.T) {
	reg, sock := startRegistry(t)
	got := make(chan string, 1)
	reg.OnNixbuildToken = func(tok string) { got <- tok }
	lease, err := Register(sock, Registration{Key: "k1", Pod: "p1", NixbuildToken: "nbt"})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	if tok := <-got; tok != "nbt" {
		t.Fatalf("token: %q", tok)
	}
	if e, ok := reg.Lookup(lease.Token); !ok || e.NixbuildToken != "" {
		t.Fatalf("the registry keeps the token: %+v", e)
	}
}
