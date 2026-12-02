// happiest-nix connects the Nix clients of the session pods to the Nix builder of their user (plan 02,
// "Environments").
//
//	happiest-nix serve --listen :7004 -- nix-daemon --stdio --force-untrusted   (the builder pod)
//	happiest-nix connect --socket /tmp/nix/daemon.sock --to happiest-nix:7004   (a session pod)
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/scm2342/happiest/internal/nixfwd"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("component", "happiest-nix")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	var err error
	switch os.Args[1] {
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		listen := fs.String("listen", ":7004", "TCP address")
		_ = fs.Parse(os.Args[2:])
		if fs.NArg() == 0 {
			usage()
		}
		var l net.Listener
		if l, err = net.Listen("tcp", *listen); err == nil {
			log.Info("listening", "addr", *listen)
			err = nixfwd.Serve(ctx, l, fs.Args(), log)
		}
	case "connect":
		fs := flag.NewFlagSet("connect", flag.ExitOnError)
		socket := fs.String("socket", "/tmp/nix/daemon.sock", "the Unix socket for the Nix client (NIX_REMOTE)")
		to := fs.String("to", os.Getenv("HAPPIEST_NIX_ADDR"), "the address of the builder (default: $HAPPIEST_NIX_ADDR)")
		_ = fs.Parse(os.Args[2:])
		if *to == "" {
			usage()
		}
		if err = os.MkdirAll(filepath.Dir(*socket), 0o700); err == nil {
			_ = os.Remove(*socket)
			var l net.Listener
			if l, err = net.Listen("unix", *socket); err == nil {
				err = nixfwd.Connect(ctx, l, *to, log)
			}
		}
	default:
		usage()
	}
	if err != nil {
		log.Error("failed", "err", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: happiest-nix serve [--listen :7004] -- command…\n"+
		"       happiest-nix connect [--socket path] --to host:port")
	os.Exit(2)
}
