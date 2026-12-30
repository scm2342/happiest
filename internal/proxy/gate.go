package proxy

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scm2342/happiest/internal/metrics"
	"github.com/scm2342/happiest/internal/session"
)

// The build gate (plan 02, "Build gate"; IDEA-0010; questions 43 to 45, 48, 49): builds that need kvm go from the Nix
// builder of the user to build machines outside the cluster. The gate holds the credential; the builder pod has no
// key. Only the builder reaches the port of the gate (NetworkPolicy).
//
// The protocol on the port of the gate: the client sends one JSON line, the gate answers with one JSON line.
//
//	{"op":"lookup","ip":"10.42.0.5"}   -> {"workspace":"w1","builders":"ssh-ng://happiest-gate-w1 …"}
//	{"op":"build","target":"w1-m0"}     -> {"ok":true}, then the bytes of `nix-daemon --stdio` of machine 0
//	                                    -> {"error":"…"}
//
// lookup: the workspace of the session pod with this IP (the k8s API gives the pod, the registry its workspace), and
// the value for the option `builders` of the Nix builder when the workspace is on the list: one entry for each
// machine (host happiest-gate-<workspace>-m<index>). build: the gate checks the list again, waits for a free
// connection slot of the user, and connects to the machine of the entry. The list prevents a mistake, not an attack
// (question 44).
//
// One build of Nix can open more than one connection to its entry (the connections of its store). Thus the gate does not route a
// connection to a machine of its choice (the connections of one build must reach the same machine), and the limit
// of builds is the maxJobs of the entries: Nix counts the load of an entry in the store of the builder, which all
// sessions of the user share (07, gap 4). The connection limit of the gate (MaxConnections) is a guard above it.

// GateEntryPrefix is the host name prefix of the entries of the gate: happiest-gate-<workspace>-m<machine index>.
const GateEntryPrefix = "happiest-gate-"

// BuildMachine is a build machine outside the cluster (manifest option buildMachines).
type BuildMachine struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	// User is the SSH user with the key of the admin; TokenUser the SSH user with the token of a user (nixbuild.net:
	// `authtoken`, the token in the environment variable NIXBUILDNET_TOKEN).
	User      string `json:"user"`
	TokenUser string `json:"tokenUser"`
	// HostKey is the public host key ("ssh-ed25519 AAAA…"). Required: the gate checks the host strictly.
	HostKey string `json:"hostKey"`
	MaxJobs int    `json:"maxJobs"`
	// Features are the system features of the machine. kvm is required (question 48), but not with AllBuilds.
	Features []string `json:"features"`
	// AllBuilds: each build of a workspace on the list goes to the machine, not only a build that needs kvm, and the
	// Nix builder of the user builds nothing (plan 09, question 92). For a machine in the trust domain of the admin
	// that builds with the sandbox of Nix (the host of a single-host instance, a nixda coordinator).
	AllBuilds bool `json:"allBuilds"`
}

// ParseBuildMachines reads the JSON list of the manifest and sets the defaults.
func ParseBuildMachines(s string) ([]BuildMachine, error) {
	var ms []BuildMachine
	if err := json.Unmarshal([]byte(s), &ms); err != nil {
		return nil, err
	}
	for i := range ms {
		m := &ms[i]
		if m.Host == "" || strings.ContainsAny(m.Host, " \t\n@") {
			return nil, fmt.Errorf("machine %d: bad host %q", i, m.Host)
		}
		if strings.TrimSpace(m.HostKey) == "" {
			return nil, fmt.Errorf("machine %s: no hostKey", m.Host)
		}
		if m.Port == 0 {
			m.Port = 22
		}
		if m.User == "" {
			m.User = "root"
		}
		if m.TokenUser == "" {
			m.TokenUser = "authtoken"
		}
		if m.MaxJobs <= 0 {
			m.MaxJobs = 4
		}
		if len(m.Features) == 0 {
			m.Features = []string{"kvm", "nixos-test"}
		}
		if !m.AllBuilds && !slices.Contains(m.Features, "kvm") {
			return nil, fmt.Errorf("machine %s: the features have no kvm", m.Host)
		}
	}
	return ms, nil
}

// BuildCredential is the credential of one build: the token of the user (Source "token"), else the key of the
// admin (Source "admin", the file of the Secret happiest-build-<user>).
type BuildCredential struct {
	Source  string
	Token   string
	KeyFile string
}

// Gate is the build gate of one user (one happiest-proxy).
type Gate struct {
	Machines []BuildMachine
	// Workspaces is the list buildWorkspaces of the user; AllWorkspaces in it stands for each workspace.
	Workspaces []string
	// MaxParallel is the limit of parallel builds of the user on one machine (07, gap 4: the sessions of the user
	// share it): the maxJobs of the entries.
	MaxParallel int
	// MaxConnections is the limit of open connections of the user at the gate; more wait in the queue for
	// QueueTimeout. 0: 4 × MaxParallel.
	MaxConnections int
	QueueTimeout   time.Duration
	// KeyFile is the SSH key of the admin (the Secret happiest-build-<user>, optional).
	KeyFile string
	// Dir is a private directory for the files of ssh (the known hosts, the copy of the key, a key for the token).
	Dir       string
	Registry  *Registry
	Pods      PodAPI
	Namespace string
	User      string
	Log       *slog.Logger
	Metrics   *metrics.Registry
	// Dial connects to a machine and gives the stream of `nix-daemon --stdio`. nil: SSHDial.
	Dial func(ctx context.Context, m BuildMachine, c BuildCredential) (io.ReadWriteCloser, error)

	mu      sync.Mutex
	token   string
	running int
	waiting int
	wake    chan struct{}
}

// SetToken keeps the token of the user from a registration (HAPPIEST_NIXBUILD_TOKEN), only in memory.
func (g *Gate) SetToken(tok string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.token = tok
}

// Running and Waiting are the builds now (for the metrics).
func (g *Gate) Running() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.running
}

func (g *Gate) Waiting() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.waiting
}

// Entry is the value of the option `builders` of the Nix builder for a workspace: one entry for each machine, kvm
// mandatory (question 48; no mandatory feature for a machine with AllBuilds), maxJobs the smaller of the limit of
// the user and of the machine.
func (g *Gate) Entry(workspace string) string {
	var lines []string
	for i, m := range g.Machines {
		features := slices.Clone(m.Features)
		sort.Strings(features)
		mandatory := "kvm"
		if m.AllBuilds {
			mandatory = "-"
		}
		lines = append(lines, fmt.Sprintf("ssh-ng://%s%s-m%d x86_64-linux - %d 1 %s %s", GateEntryPrefix, workspace, i,
			min(max(g.MaxParallel, 1), m.MaxJobs), strings.Join(slices.Compact(features), ","), mandatory))
	}
	return strings.Join(lines, " ; ")
}

// NoLocal says that the Nix builder builds nothing itself for a workspace on the list: a machine takes all builds.
func (g *Gate) NoLocal() bool {
	return slices.ContainsFunc(g.Machines, func(m BuildMachine) bool { return m.AllBuilds })
}

// AllWorkspaces is the entry of the list buildWorkspaces for all workspaces of the user (question 112).
const AllWorkspaces = "*"

// Listed says that the builds of a workspace go to the machines. A session outside a workspace ("") is never listed.
func (g *Gate) Listed(workspace string) bool {
	return workspace != "" && (slices.Contains(g.Workspaces, workspace) || slices.Contains(g.Workspaces, AllWorkspaces))
}

// parseTarget splits "<workspace>-m<index>" (the host name of an entry without the prefix).
func (g *Gate) parseTarget(target string) (string, int, bool) {
	k := strings.LastIndex(target, "-m")
	if k < 0 {
		return "", 0, false
	}
	i, err := strconv.Atoi(target[k+2:])
	if err != nil || i < 0 || i >= len(g.Machines) || strconv.Itoa(i) != target[k+2:] {
		return "", 0, false
	}
	return target[:k], i, true
}

type gateRequest struct {
	Op     string `json:"op"`
	IP     string `json:"ip,omitempty"`
	Target string `json:"target,omitempty"`
}

type gateReply struct {
	OK        bool   `json:"ok,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Builders  string `json:"builders,omitempty"`
	NoLocal   bool   `json:"noLocal,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Serve accepts connections of the Nix builder until ctx ends.
func (g *Gate) Serve(ctx context.Context, l net.Listener) error {
	g.mu.Lock()
	if g.wake == nil {
		g.wake = make(chan struct{})
	}
	g.mu.Unlock()
	go func() { <-ctx.Done(); l.Close() }()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go g.handle(ctx, c)
	}
}

func (g *Gate) handle(ctx context.Context, c net.Conn) {
	defer c.Close()
	in := bufio.NewReader(c)
	_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
	line, err := in.ReadBytes('\n')
	if err != nil {
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	enc := json.NewEncoder(c)
	var req gateRequest
	if err := json.Unmarshal(line, &req); err != nil {
		_ = enc.Encode(gateReply{Error: "bad request"})
		return
	}
	switch req.Op {
	case "lookup":
		ws, err := g.workspaceOf(ctx, req.IP)
		if err != nil {
			g.Log.Warn("gate: lookup", "ip", req.IP, "err", err)
		}
		rep := gateReply{Workspace: ws}
		if g.Listed(ws) {
			rep.Builders = g.Entry(ws)
			rep.NoLocal = g.NoLocal()
		}
		_ = enc.Encode(rep)
	case "build":
		g.build(ctx, c, in, enc, req.Target)
	default:
		_ = enc.Encode(gateReply{Error: "unknown operation"})
	}
}

// workspaceOf gives the workspace of the registered session whose pod has the IP ("" for none).
func (g *Gate) workspaceOf(ctx context.Context, ip string) (string, error) {
	if ip == "" || g.Pods == nil {
		return "", nil
	}
	sel := session.LabelApp + "=" + session.AppName + "," + session.LabelComponent + "=" + session.ComponentPod +
		"," + session.LabelUser + "=" + g.User
	pods, err := g.Pods.ListPods(ctx, g.Namespace, sel)
	if err != nil {
		return "", err
	}
	for _, p := range pods {
		if p.Status.PodIP == ip && p.Metadata.DeletionTimestamp == nil {
			if ws, ok := g.Registry.ProjectOfPod(p.Metadata.Name); ok {
				return ws, nil
			}
		}
	}
	return "", nil
}

var workspaceName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)

func (g *Gate) build(ctx context.Context, c net.Conn, in *bufio.Reader, enc *json.Encoder, target string) {
	ws, i, ok := g.parseTarget(target)
	if !ok {
		ws = target
	}
	if !ok || !workspaceName.MatchString(ws) || !g.Listed(ws) {
		g.Log.Warn("gate: refused", "workspace", ws, "reason", "not on the list")
		g.Metrics.Inc("happiest_builds_total", "machine", "", "result", "refused_workspace", "credential", "")
		_ = enc.Encode(gateReply{Error: fmt.Sprintf("the workspace %q is not on the list buildWorkspaces of the user "+
			"%s: builds that need kvm are not permitted for it (ask the admin)", ws, g.User)})
		return
	}
	cred, ok := g.credential()
	if !ok {
		g.Log.Warn("gate: refused", "workspace", ws, "reason", "no credential")
		g.Metrics.Inc("happiest_builds_total", "machine", "", "result", "no_credential", "credential", "")
		_ = enc.Encode(gateReply{Error: fmt.Sprintf("no credential for the build machines: save your nixbuild.net "+
			"token as the Happier secret HAPPIEST_NIXBUILD_TOKEN, or ask the admin for the Secret happiest-build-%s", g.User)})
		return
	}
	start := time.Now()
	if err := g.acquire(ctx); err != nil {
		g.Log.Warn("gate: refused", "workspace", ws, "reason", err)
		g.Metrics.Inc("happiest_builds_total", "machine", "", "result", "queue_timeout", "credential", cred.Source)
		_ = enc.Encode(gateReply{Error: err.Error()})
		return
	}
	defer g.release()
	m := g.Machines[i]
	dial := g.Dial
	if dial == nil {
		dial = g.SSHDial
	}
	up, err := dial(ctx, m, cred)
	if err != nil {
		g.Log.Warn("gate: machine", "machine", m.Host, "err", err)
		g.Metrics.Inc("happiest_builds_total", "machine", m.Host, "result", "connect_failed", "credential", cred.Source)
		_ = enc.Encode(gateReply{Error: "the build machine " + m.Host + " is not reachable"})
		return
	}
	defer up.Close()
	g.Log.Info("gate: build", "workspace", ws, "machine", m.Host, "credential", cred.Source,
		"waited", time.Since(start).Round(time.Millisecond).String())
	if err := enc.Encode(gateReply{OK: true}); err != nil {
		return
	}
	began := time.Now()
	spliceGate(c, in, up)
	secs := time.Since(began).Seconds()
	g.Metrics.Inc("happiest_builds_total", "machine", m.Host, "result", "done", "credential", cred.Source)
	g.Metrics.Add("happiest_build_seconds_total", uint64(secs+0.5), "machine", m.Host)
}

func (g *Gate) credential() (BuildCredential, bool) {
	g.mu.Lock()
	tok := g.token
	g.mu.Unlock()
	if tok != "" {
		return BuildCredential{Source: "token", Token: tok}, true
	}
	if g.KeyFile != "" {
		if fi, err := os.Stat(g.KeyFile); err == nil && fi.Size() > 0 {
			return BuildCredential{Source: "admin", KeyFile: g.KeyFile}, true
		}
	}
	return BuildCredential{}, false
}

// acquire waits for a connection slot of the user, for QueueTimeout at most.
func (g *Gate) acquire(ctx context.Context) error {
	timeout := g.QueueTimeout
	if timeout <= 0 {
		timeout = 30 * time.Minute
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	g.mu.Lock()
	g.waiting++
	defer func() {
		g.mu.Lock()
		g.waiting--
		g.mu.Unlock()
	}()
	limit := g.MaxConnections
	if limit <= 0 {
		limit = 4 * max(g.MaxParallel, 1)
	}
	for {
		if g.running < limit {
			g.running++
			g.mu.Unlock()
			return nil
		}
		wake := g.wake
		g.mu.Unlock()
		select {
		case <-wake:
		case <-timer.C:
			return fmt.Errorf("the build queue of the user %s is full: no free slot after %s (limit %d connections "+
				"at a time)", g.User, timeout, limit)
		case <-ctx.Done():
			return ctx.Err()
		}
		g.mu.Lock()
	}
}

func (g *Gate) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.running--
	close(g.wake)
	g.wake = make(chan struct{})
}

// spliceGate copies in both directions. The end of the client input closes the input of the machine; the end of
// the output of the machine ends the build.
func spliceGate(c net.Conn, in *bufio.Reader, up io.ReadWriteCloser) {
	go func() {
		_, _ = io.Copy(up, in)
		if cw, ok := up.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		} else {
			up.Close()
		}
	}()
	_, _ = io.Copy(c, up)
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

// SSHDial runs OpenSSH to the machine: `nix-daemon --stdio` there. The host key must match (no other host). With a
// token: the user TokenUser, the token in the environment of ssh (SendEnv, not on the command line), and a key of
// the gate that the machine does not need to know (nixbuild.net). With the key of the admin: the user User.
func (g *Gate) SSHDial(ctx context.Context, m BuildMachine, c BuildCredential) (io.ReadWriteCloser, error) {
	if err := os.MkdirAll(g.Dir, 0o700); err != nil {
		return nil, err
	}
	known := filepath.Join(g.Dir, "known_hosts-"+m.Host)
	host := m.Host
	if m.Port != 22 {
		host = "[" + m.Host + "]:" + strconv.Itoa(m.Port)
	}
	fields := strings.Fields(m.HostKey)
	if len(fields) < 2 {
		return nil, errors.New("bad hostKey")
	}
	if err := os.WriteFile(known, []byte(host+" "+fields[0]+" "+fields[1]+"\n"), 0o600); err != nil {
		return nil, err
	}
	user, key := m.User, filepath.Join(g.Dir, "admin-key")
	env := []string{"HOME=" + g.Dir, "PATH=" + os.Getenv("PATH")}
	var extra []string
	switch c.Source {
	case "token":
		user, key = m.TokenUser, filepath.Join(g.Dir, "gate-key")
		if err := g.ensureKey(ctx, key); err != nil {
			return nil, err
		}
		env = append(env, "NIXBUILDNET_TOKEN="+c.Token)
		extra = []string{"-o", "SendEnv=NIXBUILDNET_TOKEN"}
	default:
		// The Secret is mounted 0440 (group fsGroup); ssh needs 0600.
		data, err := os.ReadFile(c.KeyFile)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(key, data, 0o600); err != nil {
			return nil, err
		}
	}
	args := []string{"-F", "/dev/null", "-T", "-x", "-a",
		"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile=" + known,
		"-o", "GlobalKnownHostsFile=/dev/null", "-o", "IdentitiesOnly=yes", "-o", "IdentityFile=" + key,
		"-o", "ConnectTimeout=30", "-o", "ServerAliveInterval=60", "-o", "LogLevel=ERROR",
		"-p", strconv.Itoa(m.Port), "-l", user}
	args = append(append(args, extra...), m.Host, "nix-daemon", "--stdio")
	cmd := exec.Command("ssh", args...)
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &limitedWriter{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &sshConn{cmd: cmd, stdin: stdin, stdout: stdout, stderr: stderr, log: g.Log, host: m.Host}, nil
}

func (g *Gate) ensureKey(ctx context.Context, path string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	out, err := exec.CommandContext(ctx, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "happiest-gate", "-f", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ssh-keygen: %v: %s", err, out)
	}
	return nil
}

type sshConn struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr *limitedWriter
	log    *slog.Logger
	host   string
	once   sync.Once
}

func (s *sshConn) Read(p []byte) (int, error)  { return s.stdout.Read(p) }
func (s *sshConn) Write(p []byte) (int, error) { return s.stdin.Write(p) }
func (s *sshConn) CloseWrite() error           { return s.stdin.Close() }

func (s *sshConn) Close() error {
	s.once.Do(func() {
		_ = s.stdin.Close()
		done := make(chan error, 1)
		go func() { done <- s.cmd.Wait() }()
		var err error
		select {
		case err = <-done:
		case <-time.After(5 * time.Second):
			_ = s.cmd.Process.Kill()
			err = <-done
		}
		if err != nil {
			s.log.Warn("gate: ssh", "machine", s.host, "err", err, "stderr", s.stderr.String())
		}
	})
	return nil
}

// limitedWriter keeps the first 4 KiB (the stderr of ssh, for the log).
type limitedWriter struct {
	mu  sync.Mutex
	buf []byte
}

func (b *limitedWriter) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := 4096 - len(b.buf); room > 0 {
		b.buf = append(b.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func (b *limitedWriter) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}
