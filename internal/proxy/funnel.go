package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scm2342/happiest/internal/funnel"
	"github.com/scm2342/happiest/internal/metrics"
)

// Funnel is the part of happiest-proxy for the work funnel (plan 06, ADR-0016): the routes /funnel/mcp and
// /funnel/hook/<event> to the session socket of happiest-funnel, and the events of the registry for its leases.
//
// The proxy checks the session token, deletes each identity header of the request, and sets the user, the
// session, the role and the project from the registry. A session without a role gets no MCP server (403) and an
// empty answer to a hook.
type Funnel struct {
	Socket   string
	User     string
	Registry *Registry
	Log      *slog.Logger
	Metrics  *metrics.Registry
	// SyncEvery is the interval of the full list of the sessions (0: 30 s). The proxy also sends it at the start and
	// after each failed event: then a restarted service gets the list again.
	SyncEvery time.Duration

	once   sync.Once
	events chan funnelEvent
	client *http.Client
	// models has the model of the role of each session that the service gave at the bind (the mutex mu).
	mu     sync.Mutex
	models map[string]string
}

// model gives the model that the service gave at the last bind of a session ("" for the default).
func (f *Funnel) model(session string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.models[session]
}

type funnelEvent struct {
	what    string // registered, gone, limit
	session string
	role    string
	project string
	reason  string    // limit: limit_day or limit_session
	until   time.Time // limit: the end of the daily limit
	usage   map[string]Usage
	model   string // tokens
	tokens  Tokens
}

func (f *Funnel) init() {
	f.once.Do(func() {
		f.events = make(chan funnelEvent, 256)
		f.client = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", f.Socket)
			}}}
	})
}

// Attach sets the callbacks of the registry.
func (f *Funnel) Attach() {
	f.init()
	f.Registry.Bind = f.bind
	f.Registry.Model = f.model
	f.Registry.SessionRole = f.sessionRole
	f.Registry.SessionProject = f.sessionProject
	f.Registry.IsProject = f.isProject
	f.Registry.OnRegister = func(e *Entry) {
		f.queue(funnelEvent{what: "registered", session: e.ID, role: e.Role, project: e.Project})
	}
	f.Registry.OnUnregister = func(e *Entry) { f.queue(funnelEvent{what: "gone", session: e.ID}) }
}

// Limit tells the service that the proxy refused a model request because of a limit (step F3: the dispatcher
// stops). until is the end of the daily limit (limit_day).
func (f *Funnel) Limit(reason string, e *Entry, until time.Time) {
	f.init()
	ev := funnelEvent{what: "limit", reason: reason, until: until}
	if e != nil {
		ev.session = e.ID
	}
	f.queue(ev)
}

// Usage tells the service the usage of the windows of the subscription (the budget).
func (f *Funnel) Usage(u map[string]Usage) {
	f.init()
	f.queue(funnelEvent{what: "usage", usage: u})
}

// Tokens tells the service the tokens of a model answer of a session (the cost of a project).
func (f *Funnel) Tokens(e *Entry, model string, t Tokens) {
	if e == nil || e.ID == "" || e.Project == "" {
		return
	}
	f.init()
	f.queue(funnelEvent{what: "tokens", session: e.ID, model: model, tokens: t})
}

func (f *Funnel) queue(ev funnelEvent) {
	select {
	case f.events <- ev:
	default:
		f.Log.Warn("funnel: event queue full; the next sync gives the list", "event", ev.what, "session", ev.session)
	}
}

func (f *Funnel) post(path string, body any) error {
	data, _ := json.Marshal(body)
	resp, err := f.client.Post("http://happiest-funnel"+path, "application/json", bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// sessionRole asks the service for the role that a session had (question 69; also a prefix of the ID).
func (f *Funnel) sessionRole(ctx context.Context, id string) (string, error) {
	var out struct {
		Role string `json:"role"`
	}
	err := f.ask(ctx, "/sessions/role", map[string]string{"session": id}, &out)
	return out.Role, err
}

// sessionProject asks the service for the project of a session that has or had a role ("" for none).
func (f *Funnel) sessionProject(ctx context.Context, id string) (string, error) {
	var out struct {
		Project string `json:"project"`
	}
	err := f.ask(ctx, "/sessions/role", map[string]string{"session": id}, &out)
	return out.Project, err
}

// isProject asks the service whether a workspace is a project (question 80).
func (f *Funnel) isProject(ctx context.Context, ws string) (bool, error) {
	var out struct {
		Project bool `json:"project"`
	}
	err := f.ask(ctx, "/sessions/project", map[string]string{"workspace": ws}, &out)
	return out.Project, err
}

// PushAllowed asks the service if the user approved a push outside the push prefix (ADR-0020). The answer yes uses the
// approval up.
func (f *Funnel) PushAllowed(ctx context.Context, q funnel.PushRequest) (bool, error) {
	var out struct {
		Allowed bool `json:"allowed"`
	}
	err := f.ask(ctx, "/sessions/push", q, &out)
	return out.Allowed, err
}

// ask sends a question to the session socket of the service and reads the JSON answer into out.
func (f *Funnel) ask(ctx context.Context, path string, body, out any) error {
	f.init()
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://happiest-funnel"+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(funnel.HeaderUser, f.User)
	resp, err := f.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// bind asks the service for the role of a session that registers (question 80). It answers before the proxy
// answers the launcher; when the service does not answer, the session has no role (it works as a session without
// the funnel).
func (f *Funnel) bind(session, project, ticket string) string {
	data, _ := json.Marshal(map[string]string{"session": session, "project": project, "ticket": ticket})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://happiest-funnel/sessions/bind", bytes.NewReader(data))
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(funnel.HeaderUser, f.User)
	resp, err := f.client.Do(req)
	if err != nil {
		f.Log.Warn("funnel: bind: the service does not answer; the session has no role", "session", session, "err", err)
		return ""
	}
	defer resp.Body.Close()
	var out struct {
		Role  string `json:"role"`
		Why   string `json:"why"`
		Model string `json:"model"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&out) != nil {
		f.Log.Warn("funnel: bind failed; the session has no role", "session", session, "status", resp.StatusCode)
		return ""
	}
	f.Log.Info("funnel: bind", "session", session, "project", project, "role", out.Role, "why", out.Why,
		"model", out.Model)
	f.mu.Lock()
	if f.models == nil {
		f.models = map[string]string{}
	}
	if out.Model != "" {
		f.models[session] = out.Model
	} else {
		delete(f.models, session)
	}
	f.mu.Unlock()
	return out.Role
}

func (f *Funnel) sync() error {
	entries := f.Registry.SessionEntries()
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.ID)
	}
	return f.post("/sessions/sync", map[string]any{"sessions": ids, "entries": entries})
}

// Run sends the events and the list of the sessions to the service until ctx ends.
func (f *Funnel) Run(ctx context.Context) {
	f.init()
	every := f.SyncEvery
	if every <= 0 {
		every = 30 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	retry := time.NewTicker(2 * time.Second)
	defer retry.Stop()
	needSync := true
	for {
		if needSync {
			if err := f.sync(); err != nil {
				f.Log.Debug("funnel: sync", "err", err)
			} else {
				needSync = false
				f.Log.Info("funnel: sessions synced")
			}
		}
		select {
		case <-ctx.Done():
			return
		case ev := <-f.events:
			var err error
			switch ev.what {
			case "limit":
				err = f.post("/limit", map[string]any{"reason": ev.reason, "session": ev.session, "until": ev.until})
			case "usage":
				err = f.post("/usage", map[string]any{"usage": ev.usage})
			case "tokens":
				err = f.post("/tokens", map[string]any{"session": ev.session, "model": ev.model, "tokens": ev.tokens})
			default:
				err = f.post("/sessions/"+ev.what, map[string]string{"session": ev.session, "role": ev.role,
					"project": ev.project})
			}
			if err != nil {
				f.Log.Warn("funnel: event", "event", ev.what, "session", ev.session, "err", err)
				needSync = true
			}
		case <-t.C:
			needSync = true
		case <-retry.C:
		}
	}
}

// entry gives the registered session of a request, or answers 403.
func (f *Funnel) entry(w http.ResponseWriter, r *http.Request, route string) (*Entry, bool) {
	token := r.Header.Get(SessionHeader)
	e, ok := f.Registry.Lookup(token)
	if token == "" || !ok {
		f.Metrics.Inc("happiest_funnel_requests_total", "route", route, "result", "refused")
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, false
	}
	return e, true
}

func (f *Funnel) serveMCP(w http.ResponseWriter, r *http.Request) {
	e, ok := f.entry(w, r, "mcp")
	if !ok {
		return
	}
	if e.Role == "" || e.ID == "" {
		f.Metrics.Inc("happiest_funnel_requests_total", "route", "mcp", "result", "no_role")
		http.Error(w, "happiest: this session has no role of the work funnel", http.StatusForbidden)
		return
	}
	f.forward(w, r, e, "/mcp", "mcp")
}

func (f *Funnel) serveHook(w http.ResponseWriter, r *http.Request) {
	e, ok := f.entry(w, r, "hook")
	if !ok {
		return
	}
	if e.Role == "" || e.ID == "" {
		// A session without a role: the stop is permitted, and the start gets a short fixed text about happiest
		// (no data of a project).
		f.Metrics.Inc("happiest_funnel_requests_total", "route", "hook", "result", "no_role")
		w.Header().Set("Content-Type", "application/json")
		if r.PathValue("event") == "SessionStart" {
			out, _ := json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{
				"hookEventName": "SessionStart", "additionalContext": funnel.NoRoleContext}})
			_, _ = w.Write(withAbout(out, f.Registry.About.Text(e)))
			return
		}
		_, _ = w.Write([]byte("{}\n"))
		return
	}
	f.forward(w, r, e, "/hook/"+url.PathEscape(r.PathValue("event")), "hook")
}

// forward sends the request to the session socket of the service, with the identity of the registry.
func (f *Funnel) forward(w http.ResponseWriter, r *http.Request, e *Entry, path, route string) {
	f.init()
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = "happiest-funnel"
			pr.Out.URL.Path = path
			pr.Out.URL.RawPath = ""
			pr.Out.URL.RawQuery = ""
			pr.Out.Host = "happiest-funnel"
			for k := range pr.Out.Header {
				if strings.HasPrefix(http.CanonicalHeaderKey(k), "X-Happiest-") {
					pr.Out.Header.Del(k)
				}
			}
			pr.Out.Header.Del("Authorization")
			pr.Out.Header.Set(funnel.HeaderUser, f.User)
			pr.Out.Header.Set(funnel.HeaderSession, e.ID)
			pr.Out.Header.Set(funnel.HeaderRole, e.Role)
			pr.Out.Header.Set(funnel.HeaderProject, e.Project)
		},
		Transport: f.client.Transport,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			f.Log.Warn("funnel: service", "err", err)
			f.Metrics.Inc("happiest_funnel_requests_total", "route", route, "result", "unavailable")
			http.Error(w, "happiest: the work funnel is not available", http.StatusBadGateway)
		},
		FlushInterval: -1,
	}
	if about := f.Registry.About.Text(e); route == "hook" && about != "" && strings.HasSuffix(path, "/SessionStart") {
		// The start of a session with a role: the brief of the service, then the text about the sandbox.
		rp.ModifyResponse = func(resp *http.Response) error {
			if resp.StatusCode != http.StatusOK {
				return nil
			}
			body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			if err != nil {
				return err
			}
			if room := funnel.MaxContext - len(body); len(about) > room {
				about = "" // the brief of the role has the priority
			}
			body = withAbout(body, about)
			resp.Body, resp.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
			resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
			return nil
		}
	}
	f.Metrics.Inc("happiest_funnel_requests_total", "route", route, "result", "ok")
	rp.ServeHTTP(w, r)
}
