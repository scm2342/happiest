// happiest-sync syncs a workspace with a folder on a laptop through Syncthing (plan 02, "Workspaces"; ADR-0015).
// The container "sync" of the daemon pod runs `happiest-sync run`; the user runs the other commands in the terminal
// of the daemon pod.
//
//	happiest-sync run                          the container: start Syncthing, write its API key and device ID
//	happiest-sync id                           the device ID of the daemon (add it on the laptop)
//	happiest-sync pair DEVICE-ID [--name laptop] [--address tcp://host:22000]
//	happiest-sync unpair NAME|DEVICE-ID
//	happiest-sync share WORKSPACE NAME|DEVICE-ID...   sync /workspaces/WORKSPACE (without .git and .direnv)
//	happiest-sync unshare WORKSPACE
//	happiest-sync status
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/scm2342/happiest/internal/stsync"
)

const usageText = `usage:
  happiest-sync id                                  the device ID of the daemon: add it in Syncthing on the laptop
  happiest-sync pair DEVICE-ID [--name laptop] [--address tcp://HOST:PORT]   accept the laptop
  happiest-sync unpair NAME|DEVICE-ID
  happiest-sync share WORKSPACE NAME|DEVICE-ID ...  sync /workspaces/WORKSPACE with the laptop (not .git, .direnv)
  happiest-sync unshare WORKSPACE                   stop the sync (the files stay)
  happiest-sync status`

// apiURL is the REST API of Syncthing (only on the loopback of the pod; HAPPIEST_SYNC_API for tests).
var apiURL = env("HAPPIEST_SYNC_API", "http://127.0.0.1:8384")

// The API key and the device ID, for the other containers of the daemon pod (HAPPIEST_SYNC_RUN for tests).
var (
	runDir  = env("HAPPIEST_SYNC_RUN", "/run/happiest/sync")
	keyFile = runDir + "/apikey"
	idFile  = runDir + "/id"
)

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usageText)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	var err error
	if os.Args[1] == "run" {
		err = run(ctx)
	} else {
		err = command(ctx, os.Args[1], os.Args[2:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "happiest-sync:", err)
		os.Exit(1)
	}
}

// run is the container: Syncthing with a new API key for each start; its home on the home PVC of the daemon.
func run(ctx context.Context) error {
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	key := hex.EncodeToString(b)
	if err := os.WriteFile(keyFile, []byte(key), 0o600); err != nil {
		return err
	}
	_ = os.Remove(idFile)
	home := env("HAPPIEST_SYNC_HOME", filepath.Join(env("HOME", "/home/happier"), ".syncthing"))
	cmd := exec.Command(env("HAPPIEST_SYNCTHING", "syncthing"), "serve", "--home", home, "--no-browser",
		"--no-upgrade", "--no-port-probing", "--gui-address", apiURL)
	cmd.Env = append(os.Environ(), "STGUIAPIKEY="+key, "STNODEFAULTFOLDER=1")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	go func() {
		c := &stsync.Client{URL: apiURL, APIKey: key}
		wctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		id, err := c.WaitID(wctx)
		if err == nil {
			err = c.Prepare(wctx)
		}
		if err == nil {
			err = os.WriteFile(idFile, []byte(id+"\n"), 0o644)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "happiest-sync:", err)
			return
		}
		fmt.Fprintln(os.Stderr, "happiest-sync: device ID", id)
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case err := <-done:
			_ = err // Syncthing stops with a signal error
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
		}
		return nil
	}
}

func command(ctx context.Context, cmd string, args []string) error {
	c, err := stsync.FromFiles(apiURL, keyFile)
	if err != nil {
		return err
	}
	root := env("HAPPIEST_WORKSPACES_PATH", "/workspaces")
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	name := fs.String("name", "laptop", "pair: the name of the device")
	var addresses multi
	fs.Var(&addresses, "address", "pair: an address of the device (repeat; default: dynamic, through discovery and relays)")
	// Positional arguments first, then flags (the flag package stops at the first positional one).
	var pos []string
	for len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		pos, args = append(pos, args[0]), args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	pos = append(pos, fs.Args()...)

	switch {
	case cmd == "id" && len(pos) == 0:
		id, err := c.ID(ctx)
		if err != nil {
			return err
		}
		fmt.Println(id)
	case cmd == "pair" && len(pos) == 1:
		if err := c.Pair(ctx, pos[0], *name, addresses); err != nil {
			return err
		}
		fmt.Printf("Paired %s (%s). Now add the daemon on the laptop: happiest-sync id gives its device ID.\n", *name, pos[0])
	case cmd == "unpair" && len(pos) == 1:
		devs, err := c.Devices(ctx)
		if err != nil {
			return err
		}
		id, err := stsync.ResolveDevice(devs, pos[0])
		if err != nil {
			return err
		}
		return c.Unpair(ctx, id)
	case cmd == "share" && len(pos) >= 2:
		devs, err := c.Devices(ctx)
		if err != nil {
			return err
		}
		var ids []string
		for _, d := range pos[1:] {
			id, err := stsync.ResolveDevice(devs, d)
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		if err := c.Share(ctx, root, pos[0], ids); err != nil {
			return err
		}
		fmt.Printf("Shared %s/%s (folder ID %s; not %s). Accept the folder in Syncthing on the laptop.\n",
			root, pos[0], stsync.FolderID(pos[0]), strings.Join(stsync.Ignores, ", "))
	case cmd == "unshare" && len(pos) == 1:
		return c.Unshare(ctx, pos[0])
	case cmd == "status" && len(pos) == 0:
		return status(ctx, c)
	default:
		return errors.New(usageText)
	}
	return nil
}

func status(ctx context.Context, c *stsync.Client) error {
	id, err := c.ID(ctx)
	if err != nil {
		return err
	}
	devs, err := c.Devices(ctx)
	if err != nil {
		return err
	}
	conn, err := c.Connected(ctx)
	if err != nil {
		return err
	}
	folders, err := c.Folders(ctx)
	if err != nil {
		return err
	}
	fmt.Println("device ID of the daemon:", id)
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "DEVICE\tID\tCONNECTED")
	names := map[string]string{}
	for _, d := range devs {
		names[d.DeviceID] = d.Name
		if d.DeviceID != id {
			fmt.Fprintf(tw, "%s\t%s\t%v\n", d.Name, d.DeviceID, conn[d.DeviceID])
		}
	}
	fmt.Fprintln(tw, "\nWORKSPACE\tPATH\tDEVICES")
	for _, f := range folders {
		var ds []string
		for _, d := range f.Devices {
			if d.DeviceID != id {
				ds = append(ds, names[d.DeviceID])
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", f.Label, f.Path, strings.Join(ds, ","))
	}
	return tw.Flush()
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }
