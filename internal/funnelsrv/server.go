// Package funnelsrv is the server of happiest-funnel (plan 06, "The service"; step F2): two Unix sockets in
// /run/happiest, a sweep of the leases on a timer, and a lock on the state directory.
//
//   - The session socket: only happiest-proxy uses it. The proxy sets the caller in headers (funnel.Header*). Routes:
//     POST /mcp (the MCP server of the funnel, streamable HTTP without a stream), POST /hook/<event> (the hooks of
//     Claude Code), POST /sessions/bind (the role of a session that registers: a ticket, or inbox; question 80),
//     POST /sessions/registered, /sessions/gone, /sessions/sync (the registry of the proxy), POST /sessions/role
//     (the role that a session had, also for a prefix of its ID; question 69), POST /sessions/project (whether a
//     workspace is a project; question 80), POST /sessions/push (a push of an approved release; ADR-0020), POST /limit (a refusal of the proxy
//     because of a limit of the model requests; step F3).
//   - The local socket: the trusted local clients (the command in the terminal, the dispatcher). A client acts as
//     the user (role human). Routes: POST /op, GET /wait?gen=N (returns when the state changed; step F3).
package funnelsrv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/scm2342/happiest/internal/funnel"
)

// Version is the server version in the answer to the MCP initialize.
const Version = "0.1.0"

// maxBody limits a request.
const maxBody = 4 << 20

// Server serves the two sockets of happiest-funnel.
type Server struct {
	Svc *funnel.Service
	Log *slog.Logger
	// SweepEvery is the interval of the sweep of the leases (0: 30 s).
	SweepEvery time.Duration
}

// Lock takes the lock of the state directory: only one process writes it. The direct mode of the command line takes
// the same lock (TryLock).
func Lock(stateDir string) (*os.File, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(stateDir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, err
	}
	return f, nil
}

// ErrLocked: another process (the service) writes the state directory.
var ErrLocked = errors.New("the state directory is in use by happiest-funnel serve: use its local socket")

func listen(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// Run serves until ctx ends.
func (s *Server) Run(ctx context.Context, sessionSocket, localSocket string) error {
	sl, err := listen(sessionSocket)
	if err != nil {
		return err
	}
	ll, err := listen(localSocket)
	if err != nil {
		sl.Close()
		return err
	}
	ss := &http.Server{Handler: s.SessionHandler(), ReadHeaderTimeout: 10 * time.Second}
	ls := &http.Server{Handler: s.LocalHandler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 2)
	go func() { errc <- ss.Serve(sl) }()
	go func() { errc <- ls.Serve(ll) }()
	go s.sweepLoop(ctx)
	s.Log.Info("listening", "session", sessionSocket, "local", localSocket)
	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = ss.Shutdown(shutdown)
	_ = ls.Shutdown(shutdown)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

func (s *Server) sweepLoop(ctx context.Context) {
	every := s.SweepEvery
	if every <= 0 {
		every = 30 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		projects, err := s.Svc.Projects()
		if err != nil {
			s.Log.Warn("sweep", "err", err)
			continue
		}
		for _, p := range projects {
			c := funnel.Caller{User: "happiest-funnel", Session: "happiest-funnel", Role: funnel.RoleHuman, Project: p}
			if err := s.Svc.Sweep(c); err != nil {
				s.Log.Warn("sweep", "project", p, "err", err)
			}
		}
	}
}

// caller reads the caller that happiest-proxy set. A request without a session or with a role that is not a role
// of a session is refused. The service can know a newer role (start_updates).
func (s *Server) caller(r *http.Request) (funnel.Caller, error) {
	c := funnel.Caller{User: r.Header.Get(funnel.HeaderUser), Session: r.Header.Get(funnel.HeaderSession),
		Role: r.Header.Get(funnel.HeaderRole), Project: r.Header.Get(funnel.HeaderProject)}
	if c.Session == "" || c.Project == "" || !slices.Contains(funnel.SessionRoles, c.Role) {
		return c, fmt.Errorf("no session caller (session %q, role %q, project %q)", c.Session, c.Role, c.Project)
	}
	return s.Svc.Current(c), nil
}

// SessionHandler is the handler of the session socket.
func (s *Server) SessionHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mcp", s.mcp)
	mux.HandleFunc("GET /mcp", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no stream: use POST", http.StatusMethodNotAllowed)
	})
	mux.HandleFunc("DELETE /mcp", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("POST /hook/{event}", s.hook)
	mux.HandleFunc("POST /sessions/{what}", s.sessions)
	mux.HandleFunc("POST /limit", s.limit)
	mux.HandleFunc("POST /usage", s.usage)
	mux.HandleFunc("POST /tokens", s.tokens)
	return mux
}

// tokens takes the tokens of one model answer of a session from happiest-proxy (the cost of a project).
func (s *Server) tokens(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	var ev struct {
		Session string          `json:"session"`
		Model   string          `json:"model"`
		Tokens  funnel.TokenUse `json:"tokens"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := s.Svc.RecordTokens(ev.Session, ev.Model, ev.Tokens); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// usage takes the usage of the windows of the subscription from happiest-proxy (the budget).
func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	var ev struct {
		Usage map[string]funnel.UsageWindow `json:"usage"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.Svc.SetUsage(ev.Usage)
	writeJSON(w, map[string]bool{"ok": true})
}

// limit takes a refusal of happiest-proxy because of a limit of the model requests (step F3).
func (s *Server) limit(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	var ev struct {
		Reason  string    `json:"reason"`
		Session string    `json:"session"`
		Until   time.Time `json:"until"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.Svc.SetModelLimit(ev.Reason, ev.Session, ev.Until)
	s.Log.Info("model limit", "reason", ev.Reason, "session", ev.Session, "until", ev.Until)
	writeJSON(w, map[string]bool{"ok": true})
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		http.Error(w, "bad request", http.StatusBadRequest)
		return nil, false
	}
	return body, true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// hook answers a hook of Claude Code in the format of Claude Code. A session without a funnel role (the proxy does
// not send such a request) and an unknown event get {}.
func (s *Server) hook(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	c, err := s.caller(r)
	if err != nil {
		writeJSON(w, map[string]any{})
		return
	}
	switch r.PathValue("event") {
	case "SessionStart":
		ctx, err := s.Svc.HookStart(c)
		if err != nil {
			s.Log.Warn("hook SessionStart", "session", c.Session, "err", err)
		}
		if ctx == "" {
			writeJSON(w, map[string]any{})
			return
		}
		writeJSON(w, map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "SessionStart",
			"additionalContext": ctx}})
	case "Stop":
		// The input of Claude Code; input that is not JSON gives the zero value (no background task).
		var in funnel.StopInput
		_ = json.Unmarshal(body, &in)
		block, reason, err := s.Svc.HookStop(c, in)
		if err != nil {
			s.Log.Warn("hook Stop", "session", c.Session, "err", err)
		}
		if !block {
			writeJSON(w, map[string]any{})
			return
		}
		writeJSON(w, map[string]any{"decision": "block", "reason": reason})
	case "UserPromptSubmit":
		s.Svc.HookPrompt(c)
		writeJSON(w, map[string]any{})
	default:
		writeJSON(w, map[string]any{})
	}
}

// sessions takes the events of the registry of happiest-proxy.
func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	var ev struct {
		Session string `json:"session"`
		// Workspace: the question "project" of happiest-proxy (question 80).
		Workspace string   `json:"workspace"`
		Role      string   `json:"role"`
		Project   string   `json:"project"`
		Ticket    string   `json:"ticket"`
		Sessions  []string `json:"sessions"`
		// Entries are the sessions of the sync with their role and project (step F3).
		Entries []funnel.SessionInfo `json:"entries"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	switch r.PathValue("what") {
	case "bind":
		// The role of a session that registers (question 80): happiest-proxy asks before it answers the launcher.
		role, note, err := s.Svc.BindSession(r.Header.Get(funnel.HeaderUser), ev.Session, ev.Project, ev.Ticket)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.Log.Info("sessions", "event", "bind", "session", ev.Session, "project", ev.Project, "role", role, "why", note)
		// The model of the role (the tool set_model): the launcher sets it in the session pod.
		writeJSON(w, map[string]string{"role": role, "why": note, "model": s.Svc.ModelOf(ev.Project, role)})
		return
	case "role":
		// Question 69: happiest-proxy asks whether a target of a tool of Happier had a role (also a prefix).
		role, project, err := s.Svc.SessionRoleIn(ev.Session)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]string{"role": role, "project": project})
		return
	case "project":
		// Question 80: happiest-proxy refuses a spawn of a tool of Happier into a project.
		projects, err := s.Svc.Projects()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]bool{"project": ev.Workspace != "" && slices.Contains(projects, ev.Workspace)})
		return
	case "push":
		// ADR-0020: happiest-proxy asks for a push outside its push prefix. The permission is used up.
		var q funnel.PushRequest
		if err := json.Unmarshal(body, &q); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		allowed, err := s.Svc.PushAllowed(q)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.Log.Info("sessions", "event", "push", "session", q.Session, "repo", q.Repo, "ref", q.Ref, "commit", q.Commit,
			"allowed", allowed)
		writeJSON(w, map[string]bool{"allowed": allowed})
		return
	case "registered":
		s.Svc.NoteSession(funnel.SessionInfo{ID: ev.Session, Role: ev.Role, Project: ev.Project})
		s.Svc.SessionRegistered(ev.Session)
	case "gone":
		s.Svc.SessionGone(ev.Session)
	case "sync":
		for _, e := range ev.Entries {
			s.Svc.NoteSession(e)
		}
		if err := s.Svc.SyncAll(ev.Sessions); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	s.Log.Info("sessions", "event", r.PathValue("what"), "session", ev.Session, "count", len(ev.Sessions))
	writeJSON(w, map[string]bool{"ok": true})
}

// OpRequest is a request on the local socket.
type OpRequest struct {
	Tool    string          `json:"tool"`
	Project string          `json:"project"`
	User    string          `json:"user"`
	Args    json.RawMessage `json:"args,omitempty"`
}

// OpReply is the answer on the local socket.
type OpReply struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// LocalHandler is the handler of the local socket: each request acts as the user (role human).
func (s *Server) LocalHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /op", func(w http.ResponseWriter, r *http.Request) {
		body, ok := readBody(w, r)
		if !ok {
			return
		}
		var req OpRequest
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		user := req.User
		if user == "" {
			user = "user"
		}
		c := funnel.Caller{User: user, Session: "terminal", Role: funnel.RoleHuman, Project: req.Project}
		v, err := s.Svc.Dispatch(c, req.Tool, req.Args)
		var rep OpReply
		if err != nil {
			rep.Error = err.Error()
		} else if rep.Result, err = json.Marshal(v); err != nil {
			rep.Error = err.Error()
		}
		writeJSON(w, rep)
	})
	mux.HandleFunc("GET /wait", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseUint(r.URL.Query().Get("gen"), 10, 64)
		ctx, cancel := context.WithTimeout(r.Context(), WaitMax)
		defer cancel()
		writeJSON(w, map[string]uint64{"gen": s.Svc.WaitChange(ctx, since)})
	})
	return mux
}

// WaitMax is the longest wait of GET /wait: then it answers with the same generation.
var WaitMax = 30 * time.Second

// Client is a client of the local socket.
type Client struct {
	Socket string
}

// Call runs one tool as the user. out gets the result (JSON).
func (cl Client) Call(project, user, tool string, args any, out any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(OpRequest{Tool: tool, Project: project, User: user, Args: raw})
	hc := &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", cl.Socket)
		}}}
	resp, err := hc.Post("http://happiest-funnel/op", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("happiest-funnel: HTTP %d: %s", resp.StatusCode, bytes.TrimSpace(b))
	}
	var rep OpReply
	if err := json.NewDecoder(resp.Body).Decode(&rep); err != nil {
		return err
	}
	if rep.Error != "" {
		return errors.New(rep.Error)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(rep.Result, out)
}

// Wait waits until the generation of the state is not since (at most WaitMax), and gives it.
func (cl Client) Wait(ctx context.Context, since uint64) (uint64, error) {
	hc := &http.Client{Timeout: WaitMax + 10*time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", cl.Socket)
		}}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://happiest-funnel/wait?gen=%d", since), nil)
	if err != nil {
		return since, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return since, err
	}
	defer resp.Body.Close()
	var out struct {
		Gen uint64 `json:"gen"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return since, err
	}
	return out.Gen, nil
}
