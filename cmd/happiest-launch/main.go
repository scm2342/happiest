// happiest-launch is the custom ACP backend that the Happier daemon starts for each session (plan 02, "Launcher").
// It speaks ACP on stdin and stdout; all settings come from the environment of the daemon pod.
//
//	HAPPIER_SESSION_ID          set by Happier; empty for a capability probe
//	HAPPIEST_USER               the user of the daemon (plan 02, "Users")
//	HAPPIEST_POD_IP, _POD_UID   the daemon pod (downward API)
//	HAPPIEST_NAMESPACE          default: the namespace of the service account
//	HAPPIEST_PROXY_SOCKET       default /run/happiest/proxy.sock
//	HAPPIEST_PROXY_URL          default http://$HAPPIEST_POD_IP:7001
//	HAPPIEST_SESSION_IMAGE      the image of the session pod
//	HAPPIEST_RUNTIME_CLASS      default gvisor ("" for the default runtime)
//	HAPPIEST_WORKSPACES_PATH    default /workspaces; a session pod mounts only the workspace of its directory
//	HAPPIEST_WORKSPACES_CLAIM   the PVC from before the workspaces (ADR-0015): its directories, with subPath
//	HAPPIEST_CLAUDE_CLAIM       the PVC of the Claude configuration
//	HAPPIEST_CLAUDE_ROOT        where the daemon pod mounts the HAPPIEST_CLAUDE_CLAIM volume
//	HAPPIEST_SESSION_ENV        JSON object: more environment for the session pod
//	HAPPIEST_SESSION_RESOURCES  JSON object: the "resources" of the session container
//	HAPPIEST_READY_TIMEOUT      default 120s
//	HAPPIEST_GIT_HOSTS          JSON list of the git hosts (plan 02, "Git"); the route /git/<name>/ of the proxy
//	HAPPIEST_GIT_TOKEN_<NAME>   from a Happier saved secret: to the proxy only (token, or user:token)
//	HAPPIEST_GIT_NAME, _EMAIL   from the backend: the author of the commits (default: <user>, <user>@happiest)
//	HAPPIEST_NIX_CLAIM          the /nix store of the user (plan 02, "Environments"); empty: none
//	HAPPIEST_NIX_SEED_MARKER    the file that the builder writes when the store has the closure of the session image
//	HAPPIEST_FUNNEL_TICKET      from the dispatcher (`session create --env`): a ticket of the work funnel (question
//	                            80); to the proxy only. The service gives the role (a ticket; inbox for a session of
//	                            the user in a project); HAPPIEST_FUNNEL_ROLE is ignored
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/scm2342/happiest/internal/kube"
	"github.com/scm2342/happiest/internal/launch"
	"github.com/scm2342/happiest/internal/proxy"
	"github.com/scm2342/happiest/internal/runtime/k8spod"
	"github.com/scm2342/happiest/internal/session"
	"github.com/scm2342/happiest/internal/workspace"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("component", "happiest-launch")
	code, err := run(log)
	if err != nil {
		log.Error("launch failed", "err", err)
		fmt.Fprintln(os.Stderr, "happiest-launch:", err)
	}
	os.Exit(code)
}

func env(name, def string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return def
}

func run(log *slog.Logger) (int, error) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer stop()

	id := os.Getenv("HAPPIER_SESSION_ID")
	s := session.Session{ID: id, User: env("HAPPIEST_USER", "user"), Probe: id == ""}
	if s.Probe {
		s.ID = strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	ns := os.Getenv("HAPPIEST_NAMESPACE")
	if ns == "" {
		var err error
		if ns, err = kube.Namespace(); err != nil {
			return 1, fmt.Errorf("namespace: %w", err)
		}
	}
	readyTimeout, err := time.ParseDuration(env("HAPPIEST_READY_TIMEOUT", "120s"))
	if err != nil {
		return 1, fmt.Errorf("HAPPIEST_READY_TIMEOUT: %w", err)
	}
	var sessionEnv map[string]string
	if v := os.Getenv("HAPPIEST_SESSION_ENV"); v != "" {
		if err := json.Unmarshal([]byte(v), &sessionEnv); err != nil {
			return 1, fmt.Errorf("HAPPIEST_SESSION_ENV: %w", err)
		}
	}
	var resources map[string]any
	if v := os.Getenv("HAPPIEST_SESSION_RESOURCES"); v != "" {
		if err := json.Unmarshal([]byte(v), &resources); err != nil {
			return 1, fmt.Errorf("HAPPIEST_SESSION_RESOURCES: %w", err)
		}
	}
	image := os.Getenv("HAPPIEST_SESSION_IMAGE")
	if image == "" {
		return 1, fmt.Errorf("HAPPIEST_SESSION_IMAGE is not set")
	}
	podIP := os.Getenv("HAPPIEST_POD_IP")
	proxyURL := env("HAPPIEST_PROXY_URL", "http://"+podIP+":7001")

	nixClaim := launch.NixClaim(os.Getenv("HAPPIEST_NIX_CLAIM"), os.Getenv("HAPPIEST_NIX_SEED_MARKER"),
		func(p string) bool { _, err := os.Stat(p); return err == nil })
	if nixClaim == "" && os.Getenv("HAPPIEST_NIX_CLAIM") != "" {
		log.Warn("the Nix store does not have the session image yet: the session starts without it",
			"marker", os.Getenv("HAPPIEST_NIX_SEED_MARKER"))
		delete(sessionEnv, "HAPPIEST_NIX_ADDR")
	}

	api, err := kube.InCluster()
	if err != nil {
		return 1, err
	}
	cwd, _ := os.Getwd()
	wsRoot := env("HAPPIEST_WORKSPACES_PATH", "/workspaces")
	var ws *workspace.Mount
	if !s.Probe {
		m, ok, err := workspace.Resolve(ctx, api, ns, s.User, wsRoot, os.Getenv("HAPPIEST_WORKSPACES_CLAIM"), cwd)
		if err != nil {
			return 1, fmt.Errorf("workspace of %s: %w", cwd, err)
		}
		if ok {
			ws = &m
		} else {
			log.Warn("the directory is not in a workspace: the session gets no workspace", "cwd", cwd)
		}
	}
	rt := &k8spod.Runtime{API: api, Config: k8spod.Config{
		Namespace:       ns,
		Image:           image,
		PullPolicy:      env("HAPPIEST_PULL_POLICY", "Never"),
		RuntimeClass:    env("HAPPIEST_RUNTIME_CLASS", "gvisor"),
		DaemonUID:       os.Getenv("HAPPIEST_POD_UID"),
		Workspace:       ws,
		WorkspacesPath:  wsRoot,
		ConfigClaim:     os.Getenv("HAPPIEST_CLAUDE_CLAIM"),
		ConfigRootLocal: os.Getenv("HAPPIEST_CLAUDE_ROOT"),
		NixClaim:        nixClaim,
		ReadyTimeout:    readyTimeout,
		Resources:       resources,
		Env:             sessionEnv,
	}}
	socket := env("HAPPIEST_PROXY_SOCKET", "/run/happiest/proxy.sock")
	log = log.With("session", id, "pod", s.PodName())
	log.Info("start", "cwd", cwd, "probe", s.Probe)

	// The Claude token of a Happier saved secret (ADR-0014): the custom backend binds it to this variable. Out of the
	// environment at once; it goes only to the proxy.
	claudeToken := os.Getenv("HAPPIEST_CLAUDE_TOKEN")
	_ = os.Unsetenv("HAPPIEST_CLAUDE_TOKEN")
	// The token for the build machines (question 49): as the Claude token.
	nixbuildToken := os.Getenv("HAPPIEST_NIXBUILD_TOKEN")
	_ = os.Unsetenv("HAPPIEST_NIXBUILD_TOKEN")
	gitTokens := launch.GitTokensFromEnv(os.Environ(), os.Unsetenv)
	gitHosts, err := proxy.ParseGitHosts(os.Getenv("HAPPIEST_GIT_HOSTS"))
	if err != nil {
		return 1, fmt.Errorf("HAPPIEST_GIT_HOSTS: %w", err)
	}

	// The ticket of the dispatcher (question 80): out of the environment at once; it goes only to the proxy. A role
	// in the environment is ignored: a caller of Happier could set it.
	ticket := os.Getenv("HAPPIEST_FUNNEL_TICKET")
	_ = os.Unsetenv("HAPPIEST_FUNNEL_TICKET")
	if os.Getenv("HAPPIEST_FUNNEL_ROLE") != "" {
		log.Warn("HAPPIEST_FUNNEL_ROLE is ignored: the work funnel gives the role (question 80)")
	}
	project := ""
	if ws != nil {
		project = ws.Name
	}
	return launch.Run(ctx, launch.Options{
		Ticket:        ticket,
		Project:       project,
		ClaudeToken:   claudeToken,
		NixbuildToken: nixbuildToken,
		GitTokens:     gitTokens,
		GitHosts:      gitHosts,
		GitName:       env("HAPPIEST_GIT_NAME", s.User),
		GitEmail:      env("HAPPIEST_GIT_EMAIL", s.User+"@happiest"),
		Runtime:       rt,
		Register:      func(r proxy.Registration) (launch.Lease, error) { return proxy.Register(socket, r) },
		Session:       s,
		Cwd:           cwd,
		ProxyURL:      proxyURL,
		Log:           log,
	}, os.Stdin, os.Stdout)
}
