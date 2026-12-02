package proxy

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scm2342/happiest/internal/metrics"
)

// DefaultModelPaths are the upstream paths that /model permits (ADR-0011, ADR-0012). Spike K0-3 can add more.
var DefaultModelPaths = []string{"/v1/messages", "/v1/messages/count_tokens"}

// Model is the route /model/… : the model requests of the session pods to the Anthropic API, with the setup token
// of the user instead of the session token (plan 02, "happiest-proxy").
type Model struct {
	Registry *Registry
	// TokenFile has the setup token (the Secret claude-oauth-<user>, mounted as a file). It is read again when it
	// changes, so that a new token needs no restart.
	TokenFile string
	Upstream  *url.URL // https://api.anthropic.com
	// Paths are the permitted upstream paths (POST only). Refused paths are logged, so that a spike can find them.
	Paths   []string
	Log     *slog.Logger
	Metrics *metrics.Registry
	// GitTokenNames lists the git hosts with a token, for /status (Git.TokenNames).
	GitTokenNames func() []string

	mu       sync.Mutex
	token    string
	modTime  time.Time
	loadedAt time.Time
	// session is the token of the last registration that had one (a Happier saved secret, ADR-0014). It beats the
	// file. It lives only in memory: after a restart the first session gives it again.
	session   string
	sessionAt time.Time
}

// SetClaudeToken takes the token of a registration (Registry.OnClaudeToken).
func (m *Model) SetClaudeToken(token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if token != m.session {
		m.Log.Info("claude token from a session (Happier saved secret)")
	}
	m.session, m.sessionAt = token, time.Now()
}

// readToken gives the setup token. It reads the file again when its modification time changed.
func (m *Model) readToken() (string, error) {
	fi, err := os.Stat(m.TokenFile)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.token != "" && fi.ModTime().Equal(m.modTime) {
		return m.token, nil
	}
	b, err := os.ReadFile(m.TokenFile)
	if err != nil {
		return "", err
	}
	m.token, m.modTime, m.loadedAt = strings.TrimSpace(string(b)), fi.ModTime(), time.Now()
	m.Log.Info("claude token loaded", "file", m.TokenFile, "modified", m.modTime.UTC().Format(time.RFC3339))
	return m.token, nil
}

func (m *Model) permitted(path string) bool {
	for _, p := range m.Paths {
		if path == p {
			return true
		}
	}
	return false
}

// ServeHTTP handles /model/<upstream path>.
func (m *Model) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/model")
	session := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	entry, ok := m.Registry.Lookup(session)
	if !ok || session == "" {
		m.Log.Warn("model refused: no session", "path", path)
		m.Metrics.Inc("happiest_model_requests_total", "result", "no_session")
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodPost || !m.permitted(path) || strings.Contains(path, "..") {
		m.Log.Warn("model refused: path", "pod", entry.Pod, "method", r.Method, "path", path)
		m.Metrics.Inc("happiest_model_requests_total", "result", "refused_path")
		http.Error(w, "path not permitted by happiest-proxy", http.StatusForbidden)
		return
	}
	token, err := m.currentToken()
	if err != nil || token == "" {
		m.Log.Error("no claude token", "file", m.TokenFile, "err", err)
		m.Metrics.Inc("happiest_model_requests_total", "result", "no_token")
		http.Error(w, "happiest-proxy has no Claude token (run: happiest login claude)", http.StatusServiceUnavailable)
		return
	}
	start := time.Now()
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(m.Upstream)
			pr.Out.URL.Path = strings.TrimSuffix(m.Upstream.Path, "/") + path
			pr.Out.URL.RawPath = ""
			pr.Out.Host = m.Upstream.Host
			pr.Out.Header.Set("Authorization", "Bearer "+token)
			pr.Out.Header.Del("X-Api-Key")
		},
		ModifyResponse: func(resp *http.Response) error {
			m.Log.Info("model", "pod", entry.Pod, "path", path, "status", resp.StatusCode, "ms", time.Since(start).Milliseconds())
			m.Metrics.Inc("happiest_model_requests_total", "result", strconv.Itoa(resp.StatusCode))
			return nil
		},
		FlushInterval: -1, // streaming responses (SSE)
	}
	rp.ServeHTTP(w, r)
}

// currentToken is the token of a session, else the token of the file.
func (m *Model) currentToken() (string, error) {
	m.mu.Lock()
	s := m.session
	m.mu.Unlock()
	if s != "" {
		return s, nil
	}
	return m.readToken()
}

// Status is GET /status: whether a token is loaded (no secret in the answer). `happiest login claude` reads it.
func (m *Model) Status(w http.ResponseWriter, _ *http.Request) {
	_, err := m.readToken()
	m.mu.Lock()
	fileToken := err == nil && m.token != ""
	st := map[string]any{"claudeToken": fileToken || m.session != ""}
	if m.GitTokenNames != nil {
		st["gitTokens"] = m.GitTokenNames()
	}
	switch {
	case m.session != "":
		st["claudeTokenSource"] = "session"
		st["sessionTokenAt"] = m.sessionAt.UTC().Format(time.RFC3339)
	case fileToken:
		st["claudeTokenSource"] = "file"
	}
	if err == nil {
		st["tokenFileModified"] = m.modTime.UTC().Format(time.RFC3339)
	} else if m.session == "" {
		st["error"] = err.Error()
	}
	m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(st)
}

// HasToken is true when the proxy has a Claude token (from a session or the file), for the metrics.
func (m *Model) HasToken() bool {
	t, err := m.currentToken()
	return err == nil && t != ""
}
