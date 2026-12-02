// happiest-proxy runs once for each user in the daemon pod (ADR-0012). It registers sessions on a Unix socket,
// serves the routes for session pods on TCP, and reaps session pods that no launcher holds.
package main

import (
	"context"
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
	pairingFile := flag.String("pairing-file", "/run/happiest/pairing.json", "the pairing state of the daemon (written by its start script)")
	status := flag.Bool("status", false, "print GET /status of the running proxy (for `happiest login`) and exit")
	flag.Parse()
	if *status {
		os.Exit(printStatus(*listen))
	}
	u, err := url.Parse(*upstream)
	if err != nil || u.Host == "" {
		fmt.Fprintln(os.Stderr, "happiest-proxy: bad --model-upstream")
		os.Exit(2)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("component", "happiest-proxy")
	model := &proxy.Model{TokenFile: *tokenFile, Upstream: u, Paths: append(append([]string{}, proxy.DefaultModelPaths...), extra...), Log: log}
	var pairing *proxy.Pairing
	if *portalListen != "" {
		pairing = &proxy.Pairing{File: *pairingFile, Model: model, Log: log}
	}
	if err := run(log, model, pairing, *listen, *portalListen, *socket, *reapEvery, *reapGrace); err != nil {
		log.Error("proxy failed", "err", err)
		os.Exit(1)
	}
}

type pathList []string

func (p *pathList) String() string     { return strings.Join(*p, ",") }
func (p *pathList) Set(v string) error { *p = append(*p, v); return nil }

func run(log *slog.Logger, model *proxy.Model, pairing *proxy.Pairing, listen, portalListen, socket string,
	reapEvery, reapGrace time.Duration) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	reg := proxy.NewRegistry(log)
	model.Registry = reg
	reg.OnClaudeToken = model.SetClaudeToken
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

	if reapEvery > 0 {
		api, err := kube.InCluster()
		if err != nil {
			return err
		}
		ns := os.Getenv("HAPPIEST_NAMESPACE")
		if ns == "" {
			if ns, err = kube.Namespace(); err != nil {
				return err
			}
		}
		rp := &proxy.Reaper{API: api, Registry: reg, Namespace: ns, User: os.Getenv("HAPPIEST_USER"),
			DaemonUID: os.Getenv("HAPPIEST_POD_UID"), Grace: reapGrace, Interval: reapEvery, Log: log}
		if rp.User == "" || rp.DaemonUID == "" {
			return errors.New("HAPPIEST_USER and HAPPIEST_POD_UID must be set for the reaper")
		}
		go rp.Run(ctx)
	}

	srv := &http.Server{Addr: listen, Handler: proxy.Handler(reg, model, log), ReadHeaderTimeout: 10 * time.Second}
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
	go func() {
		<-ctx.Done()
		if portal != nil {
			_ = portal.Close()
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
