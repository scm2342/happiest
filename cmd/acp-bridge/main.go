// acp-bridge is the first process of a session pod: one TCP connection to the stdio of the agent.
//
//	acp-bridge [--listen :7000] [--ready :7002] -- claude-agent-acp
//
// Before the agent starts, it copies the Claude configuration of the user (the ConfigMap happiest-claude-config,
// mounted at /etc/happiest/claude-config) into $CLAUDE_CONFIG_DIR (plan 02, "Claude configuration").
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/scm2342/happiest/internal/bridge"
	"github.com/scm2342/happiest/internal/claudeconfig"
)

func main() {
	listen := flag.String("listen", ":7000", "ACP address")
	ready := flag.String("ready", ":7002", "address of GET /ready; empty switches it off")
	check := flag.String("ready-check-url", healthURL(), "GET this URL (200) before /ready says ready; default: $HAPPIEST_PROXY_URL/healthz")
	claudeConfig := flag.String("claude-config", claudeconfig.MountPath, "the mounted ConfigMap of the Claude configuration")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: acp-bridge [--listen :7000] [--ready :7002] -- command [args...]")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("component", "acp-bridge")
	if dst := os.Getenv("CLAUDE_CONFIG_DIR"); dst != "" && *claudeConfig != "" {
		if n, err := claudeconfig.Install(*claudeConfig, dst); err != nil {
			log.Warn("the Claude configuration of the user is not installed", "err", err)
		} else if n > 0 {
			log.Info("Claude configuration of the user installed", "files", n)
		}
	}
	code, err := bridge.Run(ctx, bridge.Config{ACPAddr: *listen, ReadyAddr: *ready, ReadyCheckURL: *check,
		Command: flag.Args(), Log: log})
	if err != nil {
		log.Error("bridge failed", "err", err)
	}
	os.Exit(code)
}

func healthURL() string {
	if u := os.Getenv("HAPPIEST_PROXY_URL"); u != "" {
		return u + "/healthz"
	}
	return ""
}
