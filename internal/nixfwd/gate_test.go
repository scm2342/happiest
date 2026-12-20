package nixfwd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Serve asks for more arguments for each connection with data, with the IP of the client (the build gate).
func TestServeExtraArgs(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tl, _ := net.Listen("tcp", "127.0.0.1:0")
	var calls atomic.Int32
	extra := func(_ context.Context, ip string) []string {
		calls.Add(1)
		return []string{"--option", "builders", "from-" + ip}
	}
	go func() {
		_ = ServeWith(ctx, tl, []string{"sh", "-c", `read -r l; echo "$l $*"`, "sh"}, ServeOptions{Extra: extra}, quiet)
	}()

	// A connection without data (the readiness probe) does not ask.
	c, err := net.Dial("tcp", tl.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	time.Sleep(200 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatal("a connection without data asked the gate")
	}

	c, err = net.Dial("tcp", tl.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	_, _ = io.WriteString(c, "hi\n")
	l, _ := bufio.NewReader(c).ReadString('\n')
	if l != "hi --option builders from-127.0.0.1\n" {
		t.Fatalf("got %q", l)
	}
}

// fakeGate answers one request per connection with rep, then echoes in upper case. It sends the requests to got.
func fakeGate(t *testing.T, rep string, got chan<- map[string]string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				in := bufio.NewReader(c)
				line, err := in.ReadBytes('\n')
				if err != nil {
					return
				}
				var req map[string]string
				_ = json.Unmarshal(line, &req)
				got <- req
				_, _ = io.WriteString(c, rep+"\n")
				for {
					l, err := in.ReadString('\n')
					if err != nil {
						return
					}
					_, _ = io.WriteString(c, strings.ToUpper(l))
				}
			}()
		}
	}()
	return l.Addr().String()
}

func TestGateBuilders(t *testing.T) {
	got := make(chan map[string]string, 1)
	addr := fakeGate(t, `{"workspace":"w1","builders":"ssh-ng://happiest-gate-w1 x86_64-linux - 2 1 kvm kvm"}`, got)
	b, noLocal, err := GateBuilders(context.Background(), addr, "10.0.0.5")
	if err != nil || noLocal || b != "ssh-ng://happiest-gate-w1 x86_64-linux - 2 1 kvm kvm" {
		t.Fatalf("%q %v %v", b, noLocal, err)
	}
	if req := <-got; req["op"] != "lookup" || req["ip"] != "10.0.0.5" {
		t.Fatalf("request: %v", req)
	}
	args := BuilderArgs(b, false)
	if strings.Join(args, "|") != "--option|builders|"+b+"|--option|builders-use-substitutes|true" {
		t.Fatalf("args: %q", args)
	}
	if BuilderArgs("", true) != nil {
		t.Fatal("args without builders")
	}
}

// A machine that takes all builds (plan 09): the builder gets a system without local builds with the entry, and
// never without one.
func TestGateBuildersNoLocal(t *testing.T) {
	entry := "ssh-ng://happiest-gate-w1-m0 x86_64-linux - 2 1 kvm -"
	addr := fakeGate(t, `{"workspace":"w1","builders":"`+entry+`","noLocal":true}`, make(chan map[string]string, 1))
	b, noLocal, err := GateBuilders(context.Background(), addr, "10.0.0.5")
	if err != nil || !noLocal || b != entry {
		t.Fatalf("%q %v %v", b, noLocal, err)
	}
	args := strings.Join(BuilderArgs(b, noLocal), "|")
	if !strings.HasSuffix(args, "|--option|system|"+NoLocalSystem+"|--option|extra-platforms|") {
		t.Fatalf("args: %q", args)
	}
	addr = fakeGate(t, `{"workspace":"w2","noLocal":true}`, make(chan map[string]string, 1))
	if b, noLocal, err := GateBuilders(context.Background(), addr, "10.0.0.6"); err != nil || b != "" || noLocal {
		t.Fatalf("no entry: %q %v %v", b, noLocal, err)
	}
}

// GateSSH is the program `ssh` of the builder: Nix starts it as `ssh [options] happiest-gate-<ws> nix-daemon --stdio`
// and waits for the output of its LocalCommand ("started").
func TestGateSSH(t *testing.T) {
	got := make(chan map[string]string, 1)
	addr := fakeGate(t, `{"ok":true}`, got)
	var out, errb bytes.Buffer
	// The order of the arguments of Nix (libstore ssh.cc): the host first, then the options, "--", the command.
	args := []string{"happiest-gate-w1-m0", "-x", "-a", "-oPermitLocalCommand=yes", "-oLocalCommand=echo started",
		"-i", "/dev/null", "--", "nix-daemon", "--stdio"}
	code := GateSSH(args, strings.NewReader("hello\n"), &out, &errb, addr)
	if code != 0 || out.String() != "started\nHELLO\n" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out.String(), errb.String())
	}
	if req := <-got; req["op"] != "build" || req["target"] != "w1-m0" {
		t.Fatalf("request: %v", req)
	}
}

func TestGateSSHErrors(t *testing.T) {
	got := make(chan map[string]string, 4)
	addr := fakeGate(t, `{"error":"the workspace \"w1\" is not on the list"}`, got)
	for _, c := range []struct {
		name, addr, want string
		args             []string
	}{
		{"refused", addr, "not on the list", []string{"happiest-gate-w1", "nix-daemon", "--stdio"}},
		{"other host", addr, "only the hosts happiest-gate-", []string{"github.com", "nix-daemon", "--stdio"}},
		{"no gate", "", "HAPPIEST_GATE_ADDR", []string{"happiest-gate-w1"}},
	} {
		var out, errb bytes.Buffer
		code := GateSSH(c.args, strings.NewReader(""), &out, &errb, c.addr)
		if code != 1 || !strings.Contains(errb.String(), c.want) || out.Len() != 0 {
			t.Errorf("%s: code %d, stdout %q, stderr %q", c.name, code, out.String(), errb.String())
		}
	}
}

// The control master of Nix (-M -N -S socket) stays local: it prints the output of LocalCommand and waits for the end
// of stdin, without a connection to the gate. A control command (-O check, -O exit) ends at once with 255, as
// OpenSSH without a running master: Nix then waits for "started" (it reads "started" only without a master).
func TestGateSSHMaster(t *testing.T) {
	got := make(chan map[string]string, 4)
	addr := fakeGate(t, `{"ok":true}`, got)
	var out, errb bytes.Buffer
	code := GateSSH([]string{"happiest-gate-w1-m0", "-x", "-M", "-N", "-S", "/tmp/sock", "-oLocalCommand=echo started",
		"-oPermitLocalCommand=yes"}, strings.NewReader(""), &out, &errb, addr)
	if code != 0 || out.String() != "started\n" {
		t.Fatalf("master: code %d, stdout %q, stderr %q", code, out.String(), errb.String())
	}
	out.Reset()
	code = GateSSH([]string{"happiest-gate-w1-m0", "-x", "-O", "check", "-S", "/tmp/sock"}, strings.NewReader(""), &out, &errb, addr)
	if code != 255 || out.Len() != 0 {
		t.Fatalf("-O check: code %d, stdout %q", code, out.String())
	}
	select {
	case req := <-got:
		t.Fatalf("the master or a control command reached the gate: %v", req)
	default:
	}
}
