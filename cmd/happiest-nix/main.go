// happiest-nix connects the Nix clients of the session pods to the Nix builder of their user (plan 02,
// "Environments").
//
//	happiest-nix serve --listen :7004 -- nix-daemon --stdio --force-untrusted   (the builder pod)
//	happiest-nix connect --socket /tmp/nix/daemon.sock --to happiest-nix:7004   (a session pod)
//	happiest-nix ssh [ssh options] happiest-gate-<workspace> …                  (the builder: Nix to the build gate)
//
// serve --gate host:7006: for a connection of a session in a workspace on the list buildWorkspaces, the build gate in
// happiest-proxy gives the option builders (plan 02, "Build gate"). The builder image calls `happiest-nix ssh` as
// `ssh` (a wrapper in the PATH of the builder only).
//
// serve --drop-unsigned: at the start, delete the results that this builder made itself; a build machine that takes all
// builds refuses them as inputs (plan 09).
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
	"time"

	"github.com/scm2342/happiest/internal/nixfwd"
)

func main() {
	// The builder image links `ssh` to this program (the PATH of the builder only).
	if filepath.Base(os.Args[0]) == "ssh" {
		os.Exit(nixfwd.GateSSH(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv("HAPPIEST_GATE_ADDR")))
	}
	if len(os.Args) < 2 {
		usage()
	}
	if os.Args[1] == "ssh" {
		os.Exit(nixfwd.GateSSH(os.Args[2:], os.Stdin, os.Stdout, os.Stderr, os.Getenv("HAPPIEST_GATE_ADDR")))
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("component", "happiest-nix")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	// Nix refuses a home directory that the user does not own (seen with 2.35) and takes the one of the passwd file,
	// which is read-only here; then it cannot make its cache, and the builder uses no binary cache. The image sets
	// HOME to a directory in /tmp (HomeDir in internal/runtime/k8spod); this process makes it, thus the user owns it.
	if home := os.Getenv("HOME"); home != "" {
		if err := os.MkdirAll(home, 0o700); err != nil {
			log.Warn("cannot make the home directory", "home", home, "err", err)
		}
	}
	var err error
	switch os.Args[1] {
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		listen := fs.String("listen", ":7004", "TCP address")
		gate := fs.String("gate", "", "the address of the build gate (happiest-proxy, port 7006); empty: off")
		dropUnsigned := fs.Bool("drop-unsigned", false, "before the first connection, delete the results of this store that have no signature")
		_ = fs.Parse(os.Args[2:])
		if fs.NArg() == 0 {
			usage()
		}
		var opts nixfwd.ServeOptions
		if *gate != "" {
			opts.Extra = func(ctx context.Context, ip string) []string {
				b, noLocal, err := nixfwd.GateBuilders(ctx, *gate, ip)
				if err != nil {
					// The build continues without the gate: a derivation that needs kvm fails with the message of Nix.
					log.Warn("build gate: lookup", "ip", ip, "err", err)
					return nil
				}
				if b != "" {
					log.Info("build gate: builders for the connection", "ip", ip, "builders", b, "noLocal", noLocal)
				}
				return nixfwd.BuilderArgs(b, noLocal)
			}
		}
		if *dropUnsigned {
			dctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
			start := time.Now()
			dropped, kept, err := nixfwd.DropUnsigned(dctx, nixfwd.RunNix)
			cancel()
			if err != nil {
				// The builder works without it; the build machine can refuse an input then.
				log.Warn("results without a signature: not deleted", "err", err)
			} else {
				log.Info("results without a signature", "deleted", dropped, "kept for a GC root", kept, "time", time.Since(start).Round(time.Millisecond))
			}
		}
		var l net.Listener
		if l, err = net.Listen("tcp", *listen); err == nil {
			log.Info("listening", "addr", *listen, "gate", *gate)
			err = nixfwd.ServeWith(ctx, l, fs.Args(), opts, log)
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
	fmt.Fprintln(os.Stderr, "usage: happiest-nix serve [--listen :7004] [--gate host:port] [--drop-unsigned] -- command…\n"+
		"       happiest-nix connect [--socket path] --to host:port\n"+
		"       happiest-nix ssh [ssh options] happiest-gate-<workspace> [command…]")
	os.Exit(2)
}
