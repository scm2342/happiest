package nixfwd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// The Nix builder side of the build gate (plan 02, "Build gate"): the builder asks the gate in happiest-proxy for the
// option builders of a connection (GateBuilders), and Nix reaches the gate through the program `ssh` of the builder
// image (GateSSH). The builder has no key: the gate holds the credential.

// GatePrefix is the host name prefix of the entry of the gate (proxy.GateEntryPrefix).
const GatePrefix = "happiest-gate-"

type gateReply struct {
	OK       bool   `json:"ok"`
	Builders string `json:"builders"`
	NoLocal  bool   `json:"noLocal"`
	Error    string `json:"error"`
}

func gateRequest(ctx context.Context, addr string, req map[string]string) (net.Conn, *bufio.Reader, gateReply, error) {
	d := net.Dialer{Timeout: 10 * time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, gateReply{}, err
	}
	b, _ := json.Marshal(req)
	if _, err := c.Write(append(b, '\n')); err != nil {
		c.Close()
		return nil, nil, gateReply{}, err
	}
	in := bufio.NewReader(c)
	line, err := in.ReadBytes('\n')
	if err != nil {
		c.Close()
		return nil, nil, gateReply{}, fmt.Errorf("no answer from the build gate: %w", err)
	}
	var rep gateReply
	if err := json.Unmarshal(line, &rep); err != nil {
		c.Close()
		return nil, nil, gateReply{}, fmt.Errorf("bad answer from the build gate: %w", err)
	}
	return c, in, rep, nil
}

// GateBuilders asks the gate for the entry of the option builders for a connection from ip ("" for none). noLocal:
// a machine of the entry takes all builds, and the builder builds nothing (plan 09).
func GateBuilders(ctx context.Context, addr, ip string) (builders string, noLocal bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, _, rep, err := gateRequest(ctx, addr, map[string]string{"op": "lookup", "ip": ip})
	if err != nil {
		return "", false, err
	}
	c.Close()
	if rep.Error != "" {
		return "", false, errors.New(rep.Error)
	}
	return rep.Builders, rep.NoLocal && rep.Builders != "", nil
}

// BuilderArgs are the arguments of nix-daemon for an entry of the gate (nil for none). builders-use-substitutes: the
// machine takes the inputs from the caches, not from an upload of the builder (07, gap 5). noLocal: the builder builds
// nothing, each build goes to the entry. The daemon of the builder gets a system that no derivation has, thus it
// cannot build locally (also not a derivation with preferLocalBuild); it waits for the entry. max-jobs 0 does not do
// this: the Nix client sends its own max-jobs to the daemon. The builtin derivations (fetchurl) stay in the builder;
// their results are content-addressed.
func BuilderArgs(builders string, noLocal bool) []string {
	if builders == "" {
		return nil
	}
	args := []string{"--option", "builders", builders, "--option", "builders-use-substitutes", "true"}
	if noLocal {
		args = append(args, "--option", "system", NoLocalSystem, "--option", "extra-platforms", "")
	}
	return args
}

// NoLocalSystem is the system of the daemon of a builder that builds nothing itself.
const NoLocalSystem = "happiest-no-local-builds"

// sshArgOptions are the options of OpenSSH with an argument.
const sshArgOptions = "BbcDEeFIiJLlmOopQRSWw"

// GateSSH is the program `ssh` of the Nix builder. Nix runs it as `ssh [options] happiest-gate-<ws>-m<i> nix-daemon
// --stdio`. It ignores the options and the remote command (the gate runs `nix-daemon --stdio` on the machine), asks
// the gate for a connection to the machine of the entry, prints the output of LocalCommand when the connection
// starts (Nix waits for "started"), and copies stdin and stdout. On an error: one line on stderr, exit code 1.
func GateSSH(args []string, stdin io.Reader, stdout, stderr io.Writer, addr string) int {
	fail := func(msg string) int {
		fmt.Fprintln(stderr, "happiest build gate: "+msg)
		return 1
	}
	// Nix gives the host first, then the options, "--" and the command (libstore ssh.cc); OpenSSH also accepts
	// options before the host.
	var opts []string
	host, master, control := "", false, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			if host != "" {
				break // the remote command
			}
			host = a
			continue
		}
		// -oX=Y, -o X=Y, -p22, -p 22; flags without argument can be grouped (-xaM).
		for j := 1; j < len(a); j++ {
			if a[j] == 'M' {
				master = true
			}
			if strings.IndexByte(sshArgOptions, a[j]) < 0 {
				continue
			}
			v := a[j+1:]
			if v == "" && i+1 < len(args) {
				i++
				v = args[i]
			}
			switch a[j] {
			case 'o':
				opts = append(opts, v)
			case 'O':
				control = true
			}
			break
		}
	}
	// A control command of a master (-O check, -O exit): as OpenSSH without a running master (exit code 255). Nix
	// then reads "started" of LocalCommand on stdout before the protocol; with a running master it would not.
	if control {
		return 255
	}
	// The control master (-M): it stays local. The connections of the commands go to the gate one by one.
	if master {
		if out, ok := localCommandEcho(opts); ok {
			fmt.Fprintln(stdout, out)
		}
		_, _ = io.Copy(io.Discard, stdin)
		return 0
	}
	if addr == "" {
		return fail("HAPPIEST_GATE_ADDR is not set (the gate is off)")
	}
	if !strings.HasPrefix(host, GatePrefix) {
		return fail(fmt.Sprintf("only the hosts %s<workspace> are possible here, not %q", GatePrefix, host))
	}
	target := strings.TrimPrefix(host, GatePrefix)
	c, in, rep, err := gateRequest(context.Background(), addr, map[string]string{"op": "build", "target": target})
	if err != nil {
		return fail(err.Error())
	}
	defer c.Close()
	if rep.Error != "" || !rep.OK {
		return fail(rep.Error)
	}
	if out, ok := localCommandEcho(opts); ok {
		fmt.Fprintln(stdout, out)
	}
	go func() {
		_, _ = io.Copy(c, stdin)
		if cw, ok := c.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()
	if _, err := io.Copy(stdout, in); err != nil {
		return fail(err.Error())
	}
	return 0
}

// localCommandEcho gives the text of `-oLocalCommand=echo TEXT` when PermitLocalCommand is yes.
func localCommandEcho(opts []string) (string, bool) {
	permit, text, ok := false, "", false
	for _, o := range opts {
		k, v, _ := strings.Cut(o, "=")
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "permitlocalcommand":
			permit = strings.EqualFold(strings.TrimSpace(v), "yes")
		case "localcommand":
			if t, found := strings.CutPrefix(strings.TrimSpace(v), "echo "); found {
				text, ok = t, true
			}
		}
	}
	return text, ok && permit
}
