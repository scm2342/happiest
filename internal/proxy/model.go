package proxy

import (
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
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
	// Limits of the model requests (plan 02, "Limits"). Zero values: no limit.
	Limits Limits
	// OnLimit gets each refusal because of a limit (the work funnel: the dispatcher stops). until is the end of the
	// daily limit (00:00 UTC of the next day) for limit_day.
	OnLimit func(reason string, e *Entry, until time.Time)
	// OnUsage gets the usage of the windows of the subscription when an answer of the provider changes it (the
	// work funnel: the budget).
	OnUsage func(map[string]Usage)
	// OnTokens gets the tokens of each model answer of a session (the work funnel: the cost of a project).
	OnTokens func(e *Entry, model string, t Tokens)
	// Now is the clock of the limits (tests replace it).
	Now func() time.Time

	mu       sync.Mutex
	token    string
	modTime  time.Time
	loadedAt time.Time
	// session is the token of the last registration that had one (a Happier saved secret, ADR-0014). It beats the
	// file. It lives only in memory: after a restart the first session gives it again.
	session   string
	sessionAt time.Time

	// The counts of the limits: POST /v1/messages for each session key, and for the user on the current UTC day.
	perSession map[string]int
	day        string
	today      int
	// refused has the session keys whose last model request the provider refused with 429 (the usage limit).
	refused map[string]bool
	// usage is the last usage that OnUsage got.
	usage map[string]Usage
}

// Usage is the usage of one window of the subscription ("5h", "7d"), from the headers of a model answer.
type Usage struct {
	// Percent is the used part of the window.
	Percent float64 `json:"percent"`
	// Reset is the time when the window starts again (zero: the provider did not say).
	Reset time.Time `json:"reset,omitzero"`
	At    time.Time `json:"at"`
}

// UsageWindows are the windows of the subscription that the provider reports.
var UsageWindows = []string{"5h", "7d"}

// upstreamUsage reads the usage from the headers of a model answer: for each window the header
// anthropic-ratelimit-unified-<window>-utilization (a fraction, 1 is the full window) and
// anthropic-ratelimit-unified-<window>-reset (seconds since 1970). An answer for an API key has no such headers.
func upstreamUsage(h http.Header, now time.Time) map[string]Usage {
	var out map[string]Usage
	for _, w := range UsageWindows {
		f, err := strconv.ParseFloat(strings.TrimSpace(h.Get("Anthropic-Ratelimit-Unified-"+w+"-Utilization")), 64)
		if err != nil || f < 0 || f > 100 {
			continue
		}
		u := Usage{Percent: math.Round(f*1000) / 10, At: now}
		if n, err := strconv.ParseInt(strings.TrimSpace(h.Get("Anthropic-Ratelimit-Unified-"+w+"-Reset")), 10, 64); err == nil && n > 0 {
			u.Reset = time.Unix(n, 0).UTC()
		}
		if out == nil {
			out = map[string]Usage{}
		}
		out[w] = u
	}
	return out
}

// upstreamWindows tells OnUsage the usage of an answer, when the full percent or the reset time of a window
// changed.
func (m *Model) upstreamWindows(resp *http.Response, now time.Time) {
	u := upstreamUsage(resp.Header, now)
	if len(u) == 0 {
		return
	}
	m.mu.Lock()
	changed := false
	if m.usage == nil {
		m.usage = map[string]Usage{}
	}
	for w, n := range u {
		old, ok := m.usage[w]
		if !ok || int(old.Percent) != int(n.Percent) || !old.Reset.Equal(n.Reset) {
			changed = true
		}
		m.usage[w] = n
	}
	m.mu.Unlock()
	if !changed {
		return
	}
	var parts []string
	for _, w := range UsageWindows {
		if n, ok := u[w]; ok {
			parts = append(parts, w+"="+strconv.Itoa(int(n.Percent))+"%")
		}
	}
	m.Log.Info("model: usage of the subscription", "windows", strings.Join(parts, " "))
	if m.OnUsage != nil {
		m.OnUsage(u)
	}
}

// The reasons of OnLimit for a refusal of the provider (not a limit of happiest).
const (
	// LimitUpstream: the provider answered 429 to a model request. until is the reset time that the provider gave.
	LimitUpstream = "limit_upstream"
	// LimitCleared: a model request of a session that was refused before passed.
	LimitCleared = "limit_cleared"
	// upstreamRetry is the time to the next try when the provider gave no reset time.
	upstreamRetry = 15 * time.Minute
)

// upstreamReset reads the time when the provider takes requests again from the headers of a 429 answer: the reset
// time of the usage limit (seconds since 1970), else Retry-After (seconds), else now + upstreamRetry. The result is
// between 30 s and 8 days from now.
func upstreamReset(h http.Header, now time.Time) time.Time {
	until := now.Add(upstreamRetry)
	if n, err := strconv.ParseInt(strings.TrimSpace(h.Get("Anthropic-Ratelimit-Unified-Reset")), 10, 64); err == nil && n > 0 {
		until = time.Unix(n, 0)
	} else if n, err := strconv.ParseFloat(strings.TrimSpace(h.Get("Retry-After")), 64); err == nil && n >= 0 {
		until = now.Add(time.Duration(n * float64(time.Second)))
	}
	if lo := now.Add(30 * time.Second); until.Before(lo) {
		until = lo
	}
	if hi := now.Add(8 * 24 * time.Hour); until.After(hi) {
		until = hi
	}
	return until.UTC()
}

// upstreamAnswer looks at the status of a model request of a session: a 429 is a refusal of the provider, and a
// success after a refusal ends it. It tells OnLimit.
func (m *Model) upstreamAnswer(entry *Entry, resp *http.Response) {
	now := time.Now().UTC()
	if m.Now != nil {
		now = m.Now().UTC()
	}
	m.upstreamWindows(resp, now)
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		until := upstreamReset(resp.Header, now)
		var limits []string
		for k, v := range resp.Header {
			if lk := strings.ToLower(k); strings.HasPrefix(lk, "anthropic-ratelimit-") || lk == "retry-after" {
				limits = append(limits, lk+"="+strings.Join(v, ","))
			}
		}
		slices.Sort(limits)
		m.Log.Warn("model: the provider refused the request (429)", "pod", entry.Pod, "until", until.Format(time.RFC3339),
			"headers", strings.Join(limits, " "))
		m.mu.Lock()
		if m.refused == nil {
			m.refused = map[string]bool{}
		}
		m.refused[entry.Key] = true
		m.mu.Unlock()
		if m.OnLimit != nil {
			m.OnLimit(LimitUpstream, entry, until)
		}
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		m.mu.Lock()
		was := m.refused[entry.Key]
		delete(m.refused, entry.Key)
		m.mu.Unlock()
		if was && m.OnLimit != nil {
			m.OnLimit(LimitCleared, entry, time.Time{})
		}
	}
}

// Limits are budgets of model requests (POST /v1/messages). They count since the start of the proxy (each session)
// or since 00:00 UTC (the user). They protect the subscription from an agent in a loop.
type Limits struct {
	PerSession int
	PerDay     int
}

// HelloPath is the path of the connection check of Claude Code (HEAD or GET, without a session token, the answer is
// not used). The proxy answers it itself; it carries no data, so it needs no session.
const HelloPath = "/api/hello"

// LimitPath is the path that the limits count.
const LimitPath = "/v1/messages"

// spend counts one request of the session key. It gives the reason of a refusal, or "".
func (m *Model) spend(key string) string {
	if m.Limits.PerSession <= 0 && m.Limits.PerDay <= 0 {
		return ""
	}
	now := time.Now
	if m.Now != nil {
		now = m.Now
	}
	day := now().UTC().Format("2006-01-02")
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.perSession == nil {
		m.perSession = map[string]int{}
	}
	if day != m.day {
		m.day, m.today = day, 0
	}
	switch {
	case m.Limits.PerSession > 0 && m.perSession[key] >= m.Limits.PerSession:
		return "limit_session"
	case m.Limits.PerDay > 0 && m.today >= m.Limits.PerDay:
		return "limit_day"
	}
	m.perSession[key]++
	m.today++
	return ""
}

// Today gives the count of the model requests of the user on the current UTC day (for the metrics).
func (m *Model) Today() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.day != time.Now().UTC().Format("2006-01-02") {
		return 0
	}
	return m.today
}

// refuseLimit answers in the error format of the Anthropic API, so that Claude Code shows the message. Not 429:
// Claude Code would try again and again.
func refuseLimit(w http.ResponseWriter, reason string, l Limits) {
	msg := "happiest: the limit of model requests of this session is reached (" + strconv.Itoa(l.PerSession) +
		"); start a new session, or ask the admin to change modelLimits"
	if reason == "limit_day" {
		msg = "happiest: the daily limit of model requests of this user is reached (" + strconv.Itoa(l.PerDay) +
			"); it resets at 00:00 UTC"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "error",
		"error": map[string]any{"type": "permission_error", "message": msg}})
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
	if path == HelloPath && (r.Method == http.MethodHead || r.Method == http.MethodGet) {
		m.Metrics.Inc("happiest_model_requests_total", "result", "hello")
		w.WriteHeader(http.StatusOK)
		return
	}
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
	if path == LimitPath {
		if reason := m.spend(entry.Key); reason != "" {
			m.Log.Warn("model refused: limit", "pod", entry.Pod, "reason", reason)
			m.Metrics.Inc("happiest_model_requests_total", "result", reason)
			refuseLimit(w, reason, m.Limits)
			if m.OnLimit != nil {
				now := time.Now().UTC()
				if m.Now != nil {
					now = m.Now().UTC()
				}
				until := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).Add(24 * time.Hour)
				m.OnLimit(reason, entry, until)
			}
			return
		}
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
			if path == LimitPath {
				// Without this header the transport asks for gzip and unpacks the answer itself, so that the
				// meter of the tokens can read the body.
				pr.Out.Header.Del("Accept-Encoding")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			m.Log.Info("model", "pod", entry.Pod, "path", path, "status", resp.StatusCode, "ms", time.Since(start).Milliseconds())
			m.Metrics.Inc("happiest_model_requests_total", "result", strconv.Itoa(resp.StatusCode))
			if path == LimitPath {
				m.upstreamAnswer(entry, resp)
				if enc := resp.Header.Get("Content-Encoding"); resp.StatusCode == http.StatusOK &&
					(enc == "" || enc == "identity") {
					resp.Body = &tokenMeter{ReadCloser: resp.Body, stream: isStream(resp.Header.Get("Content-Type")),
						done: func(model string, t Tokens) {
							m.Metrics.Add("happiest_model_tokens_total", uint64(t.Input), "kind", "input")
							m.Metrics.Add("happiest_model_tokens_total", uint64(t.Output), "kind", "output")
							m.Metrics.Add("happiest_model_tokens_total", uint64(t.CacheRead), "kind", "cache_read")
							m.Metrics.Add("happiest_model_tokens_total", uint64(t.CacheWrite+t.CacheWrite1h), "kind", "cache_write")
							if m.OnTokens != nil {
								m.OnTokens(entry, model, t)
							}
						}}
				}
			}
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
