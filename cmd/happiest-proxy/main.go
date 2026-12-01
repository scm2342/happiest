// happiest-proxy runs once for each user in the daemon pod (ADR-0012). It registers sessions on a Unix socket,
// serves the routes for session pods on TCP, and reaps session pods that no launcher holds.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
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
	flag.Parse()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("component", "happiest-proxy")
	if err := run(log, *listen, *socket, *reapEvery, *reapGrace); err != nil {
		log.Error("proxy failed", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, listen, socket string, reapEvery, reapGrace time.Duration) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	reg := proxy.NewRegistry(log)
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

	srv := &http.Server{Addr: listen, Handler: proxy.Handler(reg, log), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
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
