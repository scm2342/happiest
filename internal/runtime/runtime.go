// Package runtime is the seam of ADR-0009: only the launcher knows which runtime runs a session.
// The first runtime is k8spod (one gVisor pod for each session); a later one can be kagent.
package runtime

import (
	"context"
	"io"

	"github.com/scm2342/happiest/internal/session"
)

// Request is everything a runtime needs to start the sandbox of one session.
type Request struct {
	Session session.Session
	// Cwd is the working directory that Happier gave the backend (the session directory).
	Cwd string
	// Env is set in the sandbox, in addition to the settings of the runtime.
	Env map[string]string
}

// Stream is the ACP stream of a sandbox: newline-delimited JSON-RPC in both directions.
type Stream interface {
	io.ReadWriteCloser
	// CloseWrite tells the agent that no more input comes (stdin EOF in the sandbox).
	CloseWrite() error
}

// Sandbox is one started session.
type Sandbox interface {
	Stream() Stream
	// Stop removes the sandbox. It must be fast: Happier sends SIGKILL about 1 s after SIGTERM.
	Stop(ctx context.Context) error
}

// WorkDirer is an optional interface of a Sandbox: the working directory of the agent in the sandbox. It can differ
// from the session directory of Happier (k8spod: a directory outside a workspace becomes /tmp); then the launcher
// gives this directory to the agent as the cwd of the session.
type WorkDirer interface {
	WorkDir() string
}

// Runtime starts sandboxes.
type Runtime interface {
	Start(ctx context.Context, req Request) (Sandbox, error)
}
