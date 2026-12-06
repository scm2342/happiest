// Package nixfwd connects the Nix clients of the session pods to the Nix builder of their user (plan 02,
// "Environments"). The builder owns the /nix store of the user; the session pods mount it read-only. gVisor keeps
// file locks inside one sandbox, thus only one sandbox (the builder) may write the store and its database.
//
// The builder side (Serve) runs `nix-daemon --stdio --force-untrusted` for each TCP connection. The session side
// (Connect) gives the Nix client a Unix socket (NIX_REMOTE) and forwards each connection to the builder.
package nixfwd

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os/exec"
	"sync"
	"sync/atomic"
)

// MaxConns limits the parallel connections of Serve (each one is a nix-daemon process).
const MaxConns = 64

// Serve accepts connections on l until ctx ends. For each connection it starts command with the connection as stdin
// and stdout.
func Serve(ctx context.Context, l net.Listener, command []string, log *slog.Logger) error {
	return ServeWith(ctx, l, command, ServeOptions{}, log)
}

// ServeOptions are the options of ServeWith.
type ServeOptions struct {
	// Extra gives more arguments of the command for a connection from the IP (the build gate: the option builders
	// for a session in a workspace on the list). nil: none.
	Extra func(ctx context.Context, ip string) []string
}

// ServeWith is Serve with options. A connection without data (the readiness probe) starts no command.
func ServeWith(ctx context.Context, l net.Listener, command []string, opts ServeOptions, log *slog.Logger) error {
	if len(command) == 0 {
		return errors.New("nixfwd: no command")
	}
	go func() { <-ctx.Done(); l.Close() }()
	slots := make(chan struct{}, MaxConns)
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
		default:
			log.Warn("too many connections", "from", c.RemoteAddr().String())
			c.Close()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			defer c.Close()
			br := bufio.NewReader(c)
			if _, err := br.Peek(1); err != nil {
				return
			}
			args := command[1:]
			if opts.Extra != nil {
				ip := ""
				if a, ok := c.RemoteAddr().(*net.TCPAddr); ok {
					ip = a.IP.String()
				}
				args = append(append([]string{}, args...), opts.Extra(ctx, ip)...)
			}
			cmd := exec.CommandContext(ctx, command[0], args...)
			in := &countingReader{r: br}
			cmd.Stdin = in
			cmd.Stdout = c
			var stderr limitedBuffer
			cmd.Stderr = &stderr
			// A connection without data (the readiness probe) is not worth a warning.
			if err := cmd.Run(); err != nil && ctx.Err() == nil && in.n.Load() > 0 {
				log.Warn("command failed", "err", err, "stderr", stderr.String())
			}
		}()
	}
}

// Connect accepts connections on l (a Unix socket) until ctx ends and forwards each one to addr over TCP.
func Connect(ctx context.Context, l net.Listener, addr string, log *slog.Logger) error {
	go func() { <-ctx.Done(); l.Close() }()
	d := net.Dialer{}
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go func() {
			defer c.Close()
			up, err := d.DialContext(ctx, "tcp", addr)
			if err != nil {
				log.Warn("builder not reachable", "addr", addr, "err", err)
				return
			}
			defer up.Close()
			splice(c, up)
		}()
	}
}

// splice copies in both directions. When one direction ends, it half-closes the other side, so that a
// nix-daemon sees EOF on stdin.
func splice(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		} else {
			dst.Close()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
}

type countingReader struct {
	r io.Reader
	n atomic.Int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// limitedBuffer keeps the first 4 KiB of the stderr of a command, for the log.
type limitedBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := 4096 - len(b.buf); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		b.buf = append(b.buf, p[:room]...)
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}
