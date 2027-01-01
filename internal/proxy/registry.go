// Package proxy is happiest-proxy (ADR-0012): one process for each user in the daemon pod. It holds the
// credentials of the user and gives session pods the routes /mcp (now), /model and /git (later steps).
//
// A launcher registers its session over a Unix socket and keeps the connection open while the session runs.
// When the connection closes (also when the launcher gets SIGKILL), the session is unregistered: its token
// stops to work, and the reaper deletes its pod.
package proxy

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"sync"

	"github.com/scm2342/happiest/internal/funnel"
	"github.com/scm2342/happiest/internal/metrics"
)

// Registration is the first line a launcher sends.
type Registration struct {
	Key string `json:"key"` // session.Session.Key()
	ID  string `json:"id"`  // the Happier session ID ("" for a probe)
	Pod string `json:"pod"` // the name of the session pod
	// ClaudeToken is the setup token of the user from a Happier saved secret (ADR-0014): the daemon gives it to the
	// launcher as an environment variable, the launcher gives it here. The registry does not keep it.
	ClaudeToken string `json:"claudeToken,omitempty"`
	// GitTokens are the git credentials from saved secrets (HAPPIEST_GIT_TOKEN_<NAME>), by host name. As the Claude
	// token: for the proxy only.
	GitTokens map[string]string `json:"gitTokens,omitempty"`
	// NixbuildToken is the token of the user for the build machines (HAPPIEST_NIXBUILD_TOKEN, question 49). As the
	// Claude token: for the gate only, the registry does not keep it.
	NixbuildToken string `json:"nixbuildToken,omitempty"`
	// Role is the role of the work funnel (plan 06, question 80). The service gives it (Bind); a role that a
	// launcher sends is ignored. Empty: a session without a role. A probe (no ID) gets no role.
	Role string `json:"role,omitempty"`
	// Ticket is HAPPIEST_FUNNEL_TICKET of a session that the dispatcher started (question 80). The proxy gives it to
	// the service and does not keep it.
	Ticket string `json:"ticket,omitempty"`
	// Project is the workspace of the session (ADR-0015): the project of the work funnel.
	Project string `json:"project,omitempty"`
	// Credential is the kind of the model credential (ADR-0018). Only "subscription" now; "api-key" is step F2b.
	Credential string `json:"credential,omitempty"`
}

// Entry is one registered session.
type Entry struct {
	Registration
	Token string
	ports map[int]bool
}

// Registry keeps the registered sessions.
type Registry struct {
	mu      sync.Mutex
	byToken map[string]*Entry
	byPod   map[string]*Entry
	Log     *slog.Logger
	// About makes the text about the sandbox for the start of a session (about.go). nil: no text.
	About *About
	// OnClaudeToken gets the Claude token of a registration (Model.SetClaudeToken).
	OnClaudeToken func(token string)
	Metrics       *metrics.Registry
	// OnGitTokens gets the git tokens of a registration (Git.SetGitTokens).
	OnGitTokens func(tokens map[string]string)
	// OnNixbuildToken gets the token for the build machines of a registration (Gate.SetToken).
	OnNixbuildToken func(token string)
	// MCPTools are the MCP tools that a session without a role can call (mcpfilter.go). nil: all tools of the table
	// (mcptools.go; question 38). A tool outside the table is always refused, and the checks of its class stay.
	MCPTools map[string]bool
	// SpawnBackends are the backends that a tool of the class spawn can start (mcpSpawnBackends). nil:
	// DefaultSpawnBackends.
	SpawnBackends []string
	// SessionRole gives the role that a session had in the work funnel (it can have ended), also for a prefix of
	// its ID; "" for none. nil: no work funnel (only the registry knows roles). An error refuses the tool call.
	SessionRole func(ctx context.Context, id string) (string, error)
	// SessionProject gives the project of a session that has or had a role in the work funnel ("" for none).
	SessionProject func(ctx context.Context, id string) (string, error)
	// IsProject tells whether a workspace is a project of the work funnel (question 80: a session that a tool starts
	// there would get the role inbox, thus the proxy refuses the spawn). nil: no work funnel, no check.
	IsProject func(ctx context.Context, workspace string) (bool, error)
	// WorkspaceRoot is the directory of the workspaces ("" : /workspaces).
	WorkspaceRoot string
	// RoleMCPTools are the MCP tools of Happier that a session with a role of the work funnel can call (question 38).
	// nil: DefaultMCPTools.
	RoleMCPTools map[string]bool
	// OnRegister and OnUnregister get each session with a Happier session ID (the work funnel: its leases).
	OnRegister, OnUnregister func(e *Entry)
	// Bind gives the role of a session that registers, from the service (question 80): the role of a ticket, inbox
	// for a session of the user in a project, else "". nil: no work funnel, no role.
	Bind func(session, project, ticket string) string
	// Model gives the model of the role of a session, after Bind ("" for the default of Claude Code). The launcher
	// sets it in the session pod (the tool set_model of the work funnel).
	Model func(session string) string
}

// SessionIDs are the Happier session IDs of the registered sessions (not the probes).
func (r *Registry) SessionIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, e := range r.byPod {
		if e.ID != "" {
			out = append(out, e.ID)
		}
	}
	return out
}

// SessionEntries are the registered sessions (not the probes) with their role and project (the work funnel).
func (r *Registry) SessionEntries() []funnel.SessionInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []funnel.SessionInfo{}
	for _, e := range r.byPod {
		if e.ID != "" {
			out = append(out, funnel.SessionInfo{ID: e.ID, Role: e.Role, Project: e.Project})
		}
	}
	return out
}

// toolsFor is the list of the MCP tools of Happier for a session.
func (r *Registry) toolsFor(e *Entry) map[string]bool {
	if e == nil || e.Role == "" {
		return r.MCPTools
	}
	m := map[string]bool{}
	if r.RoleMCPTools != nil {
		for t := range r.RoleMCPTools {
			m[t] = true
		}
	} else {
		for _, t := range DefaultMCPTools {
			m[t] = true
		}
	}
	// The session of the user reads the sessions of its project (mcpfilter.go, InboxReadTools).
	if e.Role == funnel.RoleInbox {
		for _, t := range InboxReadTools {
			m[t] = true
		}
	}
	// The dispatcher sets the title of a session of an agent (the role, the task) and of the updates session; the session cannot replace it.
	if slices.Contains(funnel.WorkerRoles, e.Role) || e.Role == funnel.RoleUpdates {
		delete(m, titleTool)
	}
	return m
}

func NewRegistry(log *slog.Logger) *Registry {
	return &Registry{byToken: map[string]*Entry{}, byPod: map[string]*Entry{}, Log: log}
}

// Lookup gives the session of a token.
func (r *Registry) Lookup(token string) (*Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.byToken[token]
	return e, ok
}

// Permits is true when the session of the token may use the loopback port.
func (r *Registry) Permits(token, key string, port int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.byToken[token]
	return ok && e.Key == key && e.ports[port]
}

// Sessions is the number of registered sessions.
func (r *Registry) Sessions() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.byPod)
}

// HasPod is true while a launcher holds the registration of the pod.
func (r *Registry) HasPod(pod string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.byPod[pod]
	return ok
}

// ProjectOfPod gives the workspace of the session of a registered pod (the build gate).
func (r *Registry) ProjectOfPod(pod string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.byPod[pod]
	if !ok {
		return "", false
	}
	return e.Project, true
}

func (r *Registry) add(reg Registration) (*Entry, error) {
	tok := make([]byte, 32)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byPod[reg.Pod]; ok {
		return nil, fmt.Errorf("pod %s is already registered", reg.Pod)
	}
	e := &Entry{Registration: reg, Token: hex.EncodeToString(tok), ports: map[int]bool{}}
	r.byToken[e.Token] = e
	r.byPod[reg.Pod] = e
	return e, nil
}

func (r *Registry) remove(e *Entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.byToken, e.Token)
	if r.byPod[e.Pod] == e {
		delete(r.byPod, e.Pod)
	}
}

func (r *Registry) addPort(e *Entry, port int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e.ports[port] = true
}

// Serve accepts launcher connections until the listener closes.
func (r *Registry) Serve(l net.Listener) error {
	for {
		c, err := l.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go r.handle(c)
	}
}

type request struct {
	Registration
	Port int `json:"port,omitempty"`
}

type reply struct {
	Token string `json:"token,omitempty"`
	// Role is the role of the work funnel that the service gave (question 80); the launcher adds the MCP server
	// "funnel" for it.
	Role string `json:"role,omitempty"`
	// Model is the model of the role ("" for the default).
	Model string `json:"model,omitempty"`
	Error string `json:"error,omitempty"`
}

func (r *Registry) handle(c net.Conn) {
	defer c.Close()
	in := bufio.NewScanner(c)
	enc := json.NewEncoder(c)
	if !in.Scan() {
		return
	}
	var reg request
	if err := json.Unmarshal(in.Bytes(), &reg); err != nil || reg.Key == "" || reg.Pod == "" {
		_ = enc.Encode(reply{Error: "bad registration"})
		return
	}
	if tok := reg.ClaudeToken; tok != "" && r.OnClaudeToken != nil {
		r.OnClaudeToken(tok)
	}
	reg.ClaudeToken = ""
	if len(reg.GitTokens) > 0 && r.OnGitTokens != nil {
		r.OnGitTokens(reg.GitTokens)
	}
	reg.GitTokens = nil
	if tok := reg.NixbuildToken; tok != "" && r.OnNixbuildToken != nil {
		r.OnNixbuildToken(tok)
	}
	reg.NixbuildToken = ""
	// The role never comes from the launcher (question 80): an environment variable of the launcher can come from a
	// caller. The service gives it, from a ticket or from the project.
	ticket := reg.Ticket
	reg.Ticket, reg.Role = "", ""
	if reg.ID != "" && reg.Project != "" && r.Bind != nil {
		if role := r.Bind(reg.ID, reg.Project, ticket); slices.Contains(funnel.SessionRoles, role) {
			reg.Role = role
		}
	}
	if reg.Credential == "" {
		reg.Credential = "subscription"
	}
	if reg.Credential != "subscription" {
		_ = enc.Encode(reply{Error: fmt.Sprintf("credential kind %q is not built (ADR-0018, step F2b)", reg.Credential)})
		return
	}
	e, err := r.add(reg.Registration)
	if err != nil {
		_ = enc.Encode(reply{Error: err.Error()})
		return
	}
	defer func() {
		r.remove(e)
		r.Log.Info("session unregistered", "pod", e.Pod, "session", e.ID)
		if e.ID != "" && r.OnUnregister != nil {
			r.OnUnregister(e)
		}
	}()
	r.Log.Info("session registered", "pod", e.Pod, "session", e.ID, "role", e.Role, "project", e.Project)
	if e.ID != "" && r.OnRegister != nil {
		r.OnRegister(e)
	}
	r.Metrics.Inc("happiest_registrations_total")
	model := ""
	if e.Role != "" && r.Model != nil {
		model = r.Model(e.ID)
	}
	if err := enc.Encode(reply{Token: e.Token, Role: e.Role, Model: model}); err != nil {
		return
	}
	for in.Scan() {
		var req request
		if err := json.Unmarshal(in.Bytes(), &req); err != nil || req.Port <= 0 || req.Port > 65535 {
			_ = enc.Encode(reply{Error: "bad request"})
			continue
		}
		r.addPort(e, req.Port)
		if err := enc.Encode(reply{}); err != nil {
			return
		}
	}
}

// Lease is the launcher side of a registration. Close ends it.
type Lease struct {
	Token string
	Role  string
	Model string
	conn  net.Conn
	in    *bufio.Scanner
	mu    sync.Mutex
}

// Register connects to the proxy socket and registers the session.
func Register(socket string, reg Registration) (*Lease, error) {
	c, err := net.Dial("unix", socket)
	if err != nil {
		return nil, fmt.Errorf("proxy: %w", err)
	}
	l := &Lease{conn: c, in: bufio.NewScanner(c)}
	rep, err := l.call(request{Registration: reg})
	if err != nil {
		c.Close()
		return nil, err
	}
	l.Token, l.Role, l.Model = rep.Token, rep.Role, rep.Model
	return l, nil
}

// TokenValue is the session token.
func (l *Lease) TokenValue() string { return l.Token }

// RoleValue is the role of the work funnel that the service gave the session ("" for none).
func (l *Lease) RoleValue() string { return l.Role }

// ModelValue is the model of the role of the session ("" for the default of Claude Code).
func (l *Lease) ModelValue() string { return l.Model }

// PermitPort lets the session use a loopback port of the daemon pod through /mcp.
func (l *Lease) PermitPort(port int) error {
	_, err := l.call(request{Port: port})
	return err
}

func (l *Lease) call(req request) (reply, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := json.NewEncoder(l.conn).Encode(req); err != nil {
		return reply{}, fmt.Errorf("proxy: %w", err)
	}
	if !l.in.Scan() {
		return reply{}, errors.New("proxy: connection closed")
	}
	var rep reply
	if err := json.Unmarshal(l.in.Bytes(), &rep); err != nil {
		return reply{}, fmt.Errorf("proxy: %w", err)
	}
	if rep.Error != "" {
		return reply{}, errors.New("proxy: " + rep.Error)
	}
	return rep, nil
}

// Close ends the registration.
func (l *Lease) Close() error { return l.conn.Close() }
