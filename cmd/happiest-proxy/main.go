// happiest-proxy runs once for each user in the daemon pod (ADR-0012). It registers sessions on a Unix socket,
// serves the routes for session pods on TCP, and reaps session pods that no launcher holds.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/scm2342/happiest/internal/kube"
	"github.com/scm2342/happiest/internal/metrics"
	"github.com/scm2342/happiest/internal/proxy"
)

func main() {
	listen := flag.String("listen", ":7001", "address of the routes for session pods")
	socket := flag.String("socket", "/run/happiest/proxy.sock", "Unix socket for launcher registrations")
	reapEvery := flag.Duration("reap-interval", 30*time.Second, "interval of the reaper; 0 switches it off")
	reapGrace := flag.Duration("reap-grace", 60*time.Second, "age before an unregistered session pod is reaped")
	tokenFile := flag.String("claude-token-file", "/var/run/happiest/claude/token", "file with the Claude setup token (Secret claude-oauth-<user>)")
	upstream := flag.String("model-upstream", "https://api.anthropic.com", "the Anthropic API")
	var extra pathList
	flag.Var(&extra, "model-allow-path", "an upstream path that /model also permits (repeat)")
	portalListen := flag.String("portal-listen", "", "address for the portal (GET /pairing), for example :7003; empty: off")
	gitHosts := flag.String("git-hosts", "", "JSON list of the git hosts of the route /git/ (plan 02, \"Git\")")
	pushPrefix := flag.String("git-push-prefix", proxy.DefaultPushPrefix, "the only ref prefix that a session may push to")
	metricsListen := flag.String("metrics-listen", "", "address of GET /metrics (Prometheus), for example :7005; empty: off")
	pairingFile := flag.String("pairing-file", "/run/happiest/pairing.json", "the pairing state of the daemon (written by its start script)")
	perSession := flag.Int("model-max-session-requests", 0, "model requests (POST /v1/messages) for each session; 0: no limit")
	perDay := flag.Int("model-max-day-requests", 0, "model requests of the user for each UTC day; 0: no limit")
	var tools pathList
	flag.Var(&tools, "mcp-allow-tool", "an MCP tool of Happier that a session without a role may call (repeat; without it and without --mcp-all-tools: change_title)")
	allTools := flag.Bool("mcp-all-tools", false, "a session without a role may call all MCP tools of the table of happiest (with the check of each tool; plan 02, \"MCP\")")
	var spawnBackends pathList
	flag.Var(&spawnBackends, "mcp-spawn-backend", "a backend of Happier that a tool which starts a session or an agent may start (repeat; default: happiest)")
	printTools := flag.Bool("print-mcp-tools", false, "print the MCP tools of Happier of the table, one for each line, and exit (the check mcp-tool-table)")
	var roleTools pathList
	flag.Var(&roleTools, "mcp-role-tool", "an MCP tool of Happier that a session with a role of the work funnel may call (repeat; default: change_title)")
	flag.StringVar(&sessionNotes, "session-notes", "", "a text of the operator about this instance; each session gets it at its start, with the text about its sandbox")
	flag.StringVar(&funnelSocket, "funnel-socket", "", "the session socket of happiest-funnel (plan 06); empty: no routes /funnel/")
	flag.StringVar(&buildListen, "build-listen", "", "address of the build gate for the Nix builder (plan 02, \"Build gate\"), for example :7006; empty: off")
	flag.StringVar(&buildMachines, "build-machines", "[]", "JSON list of the build machines (host, port, user, tokenUser, hostKey, maxJobs, features)")
	flag.StringVar(&buildWorkspaces, "build-workspaces", "[]", "JSON list of the workspaces whose builds that need kvm go to the build machines")
	flag.IntVar(&buildMaxParallel, "build-max-parallel", 2, "parallel builds of the user on one build machine (maxJobs of the entries)")
	flag.IntVar(&buildMaxConnections, "build-max-connections", 0, "open connections of the user at the gate; 0: 4 × --build-max-parallel")
	flag.DurationVar(&buildQueueTimeout, "build-queue-timeout", 30*time.Minute, "the maximum time of a build in the queue of the gate")
	flag.StringVar(&buildKeyFile, "build-key-file", "/var/run/happiest/build/ssh-key", "the SSH key of the admin for the build machines (Secret happiest-build-<user>, optional)")
	flag.StringVar(&buildDir, "build-dir", "/var/lib/happiest-gate", "a private directory of the gate (files of ssh)")
	status := flag.Bool("status", false, "print GET /status of the running proxy (for `happiest login`) and exit")
	flag.Parse()
	if *status {
		os.Exit(printStatus(*listen))
	}
	if *printTools {
		for _, n := range proxy.HappierToolNames() {
			fmt.Println(n)
		}
		return
	}
	u, err := url.Parse(*upstream)
	if err != nil || u.Host == "" {
		fmt.Fprintln(os.Stderr, "happiest-proxy: bad --model-upstream")
		os.Exit(2)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("component", "happiest-proxy")
	model := &proxy.Model{TokenFile: *tokenFile, Upstream: u, Paths: append(append([]string{}, proxy.DefaultModelPaths...), extra...), Log: log,
		Limits: proxy.Limits{PerSession: *perSession, PerDay: *perDay}}
	hosts, err := proxy.ParseGitHosts(*gitHosts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "happiest-proxy: bad --git-hosts:", err)
		os.Exit(2)
	}
	var git *proxy.Git
	if len(hosts) > 0 {
		git = &proxy.Git{Hosts: hosts, PushPrefix: *pushPrefix, Log: log}
		model.GitTokenNames = git.TokenNames
	}
	var pairing *proxy.Pairing
	if *portalListen != "" {
		pairing = &proxy.Pairing{File: *pairingFile, Model: model, Log: log, SyncIDFile: "/run/happiest/sync/id"}
	}
	if len(tools) == 0 {
		tools = append(tools, proxy.DefaultMCPTools...)
	}
	if !*allTools {
		mcpTools = map[string]bool{}
		for _, t := range tools {
			mcpTools[t] = true
		}
	}
	mcpSpawnBackends = spawnBackends
	if len(roleTools) == 0 {
		roleTools = append(roleTools, proxy.DefaultMCPTools...)
	}
	roleMCPTools = map[string]bool{}
	for _, t := range roleTools {
		roleMCPTools[t] = true
	}
	mx := metrics.New(map[string]string{"user": os.Getenv("HAPPIEST_USER")})
	model.Metrics = mx
	if git != nil {
		git.Metrics = mx
	}
	if err := run(log, model, git, pairing, mx, *metricsListen, *listen, *portalListen, *socket, *reapEvery, *reapGrace); err != nil {
		log.Error("proxy failed", "err", err)
		os.Exit(1)
	}
}

// mcpTools are the MCP tools of --mcp-allow-tool; nil with --mcp-all-tools (all tools of the table).
// mcpSpawnBackends are the backends of --mcp-spawn-backend (nil: proxy.DefaultSpawnBackends).
var (
	mcpTools         map[string]bool
	mcpSpawnBackends []string
)

// The flags of the build gate (--build-*).
var (
	buildListen, buildMachines, buildWorkspaces, buildKeyFile, buildDir string
	buildMaxParallel, buildMaxConnections                               int
	buildQueueTimeout                                                   time.Duration
)

// roleMCPTools are the tools of --mcp-role-tool; funnelSocket is --funnel-socket.
var (
	roleMCPTools map[string]bool
	funnelSocket string
	// sessionNotes is --session-notes.
	sessionNotes string
)

type pathList []string

func (p *pathList) String() string     { return strings.Join(*p, ",") }
func (p *pathList) Set(v string) error { *p = append(*p, v); return nil }

func run(log *slog.Logger, model *proxy.Model, git *proxy.Git, pairing *proxy.Pairing, mx *metrics.Registry, metricsListen string, listen, portalListen, socket string,
	reapEvery, reapGrace time.Duration) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	reg := proxy.NewRegistry(log)
	reg.Metrics = mx
	reg.MCPTools = mcpTools
	reg.RoleMCPTools = roleMCPTools
	reg.SpawnBackends = mcpSpawnBackends
	model.Registry = reg
	var fl *proxy.Funnel
	if funnelSocket != "" {
		fl = &proxy.Funnel{Socket: funnelSocket, User: os.Getenv("HAPPIEST_USER"), Registry: reg, Log: log, Metrics: mx}
		fl.Attach()
		model.OnLimit = fl.Limit
		model.OnUsage = fl.Usage
		model.OnTokens = fl.Tokens
		go fl.Run(ctx)
		mx.Counter("happiest_funnel_requests_total", "Requests of session pods to /funnel, by route and result.")
	}
	mx.Counter("happiest_model_requests_total", "Requests of session pods to /model, by result (an HTTP status of the upstream, or the reason of a refusal).")
	mx.Counter("happiest_model_tokens_total", "Tokens of the model answers, by kind (input, output, cache_read, cache_write).")
	mx.Counter("happiest_git_requests_total", "Requests of session pods to /git, by host and result.")
	mx.Counter("happiest_mcp_requests_total", "Requests of session pods to /mcp, by result.")
	mx.Counter("happiest_registrations_total", "Sessions that registered.")
	mx.Counter("happiest_reaped_pods_total", "Session pods that the reaper deleted, by reason.")
	mx.Gauge("happiest_sessions", "Registered sessions.", func() float64 { return float64(reg.Sessions()) })
	mx.Gauge("happiest_claude_token", "1 when the proxy has a Claude token.", func() float64 {
		if model.HasToken() {
			return 1
		}
		return 0
	})
	mx.Gauge("happiest_model_requests_today", "Model requests (POST /v1/messages) of the user since 00:00 UTC; counted only with a limit.",
		func() float64 { return float64(model.Today()) })
	reg.OnClaudeToken = model.SetClaudeToken
	if git != nil {
		git.Registry = reg
		reg.OnGitTokens = git.SetGitTokens
		if fl != nil {
			git.Allow = fl.PushAllowed
		}
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return err
	}
	_ = os.Remove(socket)
	ul, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		return err
	}
	go func() {
		if err := reg.Serve(ul); err != nil {
			log.Error("registry", "err", err)
		}
	}()

	var api *kube.Client
	ns := os.Getenv("HAPPIEST_NAMESPACE")
	if reapEvery > 0 || buildListen != "" {
		if api, err = kube.InCluster(); err != nil {
			return err
		}
		if ns == "" {
			if ns, err = kube.Namespace(); err != nil {
				return err
			}
		}
	}
	reg.About = &proxy.About{Git: git, Notes: sessionNotes}
	if buildListen != "" {
		machines, err := proxy.ParseBuildMachines(buildMachines)
		if err != nil {
			return fmt.Errorf("--build-machines: %w", err)
		}
		var workspaces []string
		if err := json.Unmarshal([]byte(buildWorkspaces), &workspaces); err != nil {
			return fmt.Errorf("--build-workspaces: %w", err)
		}
		gate := &proxy.Gate{Machines: machines, Workspaces: workspaces, MaxParallel: buildMaxParallel, MaxConnections: buildMaxConnections,
			QueueTimeout: buildQueueTimeout, KeyFile: buildKeyFile, Dir: buildDir, Registry: reg, Pods: api,
			Namespace: ns, User: os.Getenv("HAPPIEST_USER"), Log: log, Metrics: mx}
		reg.OnNixbuildToken = gate.SetToken
		reg.About.Gate = gate
		mx.Counter("happiest_builds_total", "Connections of the Nix builder at the build gate (one build can use more than one), by machine, result and credential source.")
		mx.Counter("happiest_build_seconds_total", "Seconds of the connections at the build gate, by machine.")
		mx.Gauge("happiest_build_running", "Open connections at the build gate now.", func() float64 { return float64(gate.Running()) })
		mx.Gauge("happiest_build_waiting", "Connections in the queue of the build gate now.", func() float64 { return float64(gate.Waiting()) })
		bl, err := net.Listen("tcp", buildListen)
		if err != nil {
			return err
		}
		log.Info("build gate", "addr", buildListen, "machines", len(machines), "workspaces", workspaces)
		go func() {
			if err := gate.Serve(ctx, bl); err != nil {
				log.Error("build gate", "err", err)
			}
		}()
	}
	if reapEvery > 0 {
		rp := &proxy.Reaper{API: api, Registry: reg, Namespace: ns, User: os.Getenv("HAPPIEST_USER"),
			DaemonUID: os.Getenv("HAPPIEST_POD_UID"), Grace: reapGrace, Interval: reapEvery, Log: log}
		if rp.User == "" || rp.DaemonUID == "" {
			return errors.New("HAPPIEST_USER and HAPPIEST_POD_UID must be set for the reaper")
		}
		go rp.Run(ctx)
	}

	srv := &http.Server{Addr: listen, Handler: proxy.HandlerAll(reg, model, git, fl, log), ReadHeaderTimeout: 10 * time.Second}
	// The port for the portal is separate: the NetworkPolicy admits only the portal to it, and only session pods to
	// the other port.
	var portal *http.Server
	if pairing != nil {
		portal = &http.Server{Addr: portalListen, Handler: pairing, ReadHeaderTimeout: 10 * time.Second}
		go func() {
			log.Info("portal port", "addr", portalListen)
			if err := portal.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				log.Error("portal port", "err", err)
			}
		}()
	}
	var metricsSrv *http.Server
	if metricsListen != "" {
		metricsSrv = &http.Server{Addr: metricsListen, Handler: mx, ReadHeaderTimeout: 10 * time.Second}
		go func() {
			log.Info("metrics port", "addr", metricsListen)
			if err := metricsSrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				log.Error("metrics port", "err", err)
			}
		}()
	}
	go func() {
		<-ctx.Done()
		if portal != nil {
			_ = portal.Close()
		}
		if metricsSrv != nil {
			_ = metricsSrv.Close()
		}
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
		ul.Close()
	}()
	log.Info("listening", "addr", listen, "socket", socket)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// printStatus asks the running proxy in the same pod (kubectl exec) whether it has the Claude token.
func printStatus(listen string) int {
	_, port, _ := net.SplitHostPort(listen)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Get("http://127.0.0.1:" + port + "/status")
	if err != nil {
		fmt.Fprintln(os.Stderr, "happiest-proxy:", err)
		return 1
	}
	defer resp.Body.Close()
	_, _ = io.Copy(os.Stdout, resp.Body)
	return 0
}
