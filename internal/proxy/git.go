package proxy

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/scm2342/happiest/internal/funnel"
	"github.com/scm2342/happiest/internal/metrics"
)

// GitHost is one git host of the manifest (plan 02, "Git"; question 36).
type GitHost struct {
	// Name is the key of the route /git/<name>/ and of the saved secret HAPPIEST_GIT_TOKEN_<NAME>.
	Name string `json:"name"`
	// Host is the name in the URLs of the user: https://<host>/… and git@<host>:… go to the route.
	Host string `json:"host"`
	// URL is the upstream (default https://<host>).
	URL string `json:"url,omitempty"`
	// Username for HTTP Basic with the token: GitLab "oauth2", GitHub "x-access-token". A saved secret
	// "user:token" gives its own user name (Gitea).
	Username string `json:"username,omitempty"`
	// SSHUser is the user of the SSH URLs of the host, when it is not git (for example gitea): <user>@<host>:… goes to
	// the route too.
	SSHUser string `json:"sshUser,omitempty"`
}

// DefaultPushPrefix is the only ref prefix that a session may push to (question 37).
const DefaultPushPrefix = "refs/heads/happiest/"

// Git is the route /git/<name>/ of happiest-proxy: git smart HTTP only, the credential of the user from a Happier
// saved secret, and the push filter. The session pod authenticates with its session token (HTTP Basic password).
type Git struct {
	Hosts      []GitHost
	PushPrefix string
	Registry   *Registry
	Log        *slog.Logger
	// Transport to the hosts (tests).
	Transport http.RoundTripper
	Metrics   *metrics.Registry
	// Allow decides about a push of one ref outside PushPrefix: an approved release (ADR-0020). nil: always refused.
	Allow func(ctx context.Context, q funnel.PushRequest) (bool, error)

	mu     sync.Mutex
	tokens map[string]string // name -> token or user:token
}

// SetGitTokens takes the git tokens of a registration (the newest session wins, as for the Claude token).
func (g *Git) SetGitTokens(t map[string]string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.tokens == nil {
		g.tokens = map[string]string{}
	}
	for name, v := range t {
		if v != "" {
			g.tokens[strings.ToLower(name)] = v
		}
	}
}

// TokenNames are the hosts with a token (for /status; never the values).
func (g *Git) TokenNames() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var n []string
	for _, h := range g.Hosts {
		if g.tokens[h.Name] != "" {
			n = append(n, h.Name)
		}
	}
	return n
}

func (g *Git) host(name string) (GitHost, bool) {
	for _, h := range g.Hosts {
		if h.Name == name {
			return h, true
		}
	}
	return GitHost{}, false
}

func (g *Git) credential(h GitHost) (user, pass string, ok bool) {
	g.mu.Lock()
	v := g.tokens[h.Name]
	g.mu.Unlock()
	if v == "" {
		return "", "", false
	}
	if u, p, found := strings.Cut(v, ":"); found && u != "" && p != "" {
		return u, p, true
	}
	user = h.Username
	if user == "" {
		user = "git"
	}
	return user, v, true
}

func gitError(w http.ResponseWriter, code int, msg string) {
	// git shows a text/plain body of an HTTP error as "remote: …".
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, "happiest: "+msg+"\n")
}

// ServeHTTP serves /git/<name>/<repository path>.
func (g *Git) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/git/")
	name, repoPath, _ := strings.Cut(rest, "/")
	h, ok := g.host(name)
	result := "forbidden"
	defer func() { g.Metrics.Inc("happiest_git_requests_total", "host", name, "result", result) }()
	if !ok {
		gitError(w, http.StatusNotFound, "no git host "+strconv.Quote(name))
		return
	}
	_, sess, _ := r.BasicAuth()
	if sess == "" {
		w.Header().Set("WWW-Authenticate", `Basic realm="happiest"`)
		gitError(w, http.StatusUnauthorized, "no session token")
		return
	}
	e, ok := g.Registry.Lookup(sess)
	if !ok {
		gitError(w, http.StatusForbidden, "the session token is not valid")
		return
	}
	service, ok := smartHTTP(r, repoPath)
	if !ok {
		g.Log.Warn("git refused", "host", name, "method", r.Method, "path", repoPath, "session", e.ID)
		gitError(w, http.StatusForbidden, "only git smart HTTP (fetch, push) goes through happiest")
		return
	}
	noToken := fmt.Sprintf("no token for %s: save it as a Happier saved secret and bind it "+
		"to HAPPIEST_GIT_TOKEN_%s in the backend happiest, then start a new session", h.Host, strings.ToUpper(h.Name))
	user, pass, ok := g.credential(h)
	// Without a token of the user a fetch goes to the host with no credential: the host gives a public repository
	// and refuses a private one (question 103). A push stays refused.
	anonymous := !ok && service == "git-upload-pack"
	if !ok && !anonymous {
		result = "no_token"
		gitError(w, http.StatusForbidden, noToken)
		return
	}
	body := r.Body
	if service == "git-receive-pack" && r.Method == http.MethodPost {
		p, err := g.checkPush(r)
		if err != nil {
			gitError(w, http.StatusBadRequest, "cannot read the push: "+err.Error())
			return
		}
		if p.refused != "" && g.approved(r.Context(), e, h, repoPath, p) {
			g.Log.Info("push of an approved release", "host", name, "path", repoPath, "ref", p.refused, "commit", p.commits[0],
				"session", e.ID)
			p.refused = ""
		}
		if p.refused != "" {
			result = "refused_push"
			g.Log.Warn("push refused", "host", name, "path", repoPath, "ref", p.refused, "session", e.ID)
			_, _ = io.Copy(io.Discard, p.body) // the pack; git reads the answer after it sent all
			g.refusePush(w, p)
			return
		}
		body = p.body
		if p.gzip {
			r.Header.Del("Content-Encoding")
			r.ContentLength = -1
		}
	}
	base := h.URL
	if base == "" {
		base = "https://" + h.Host
	}
	target, err := url.Parse(strings.TrimSuffix(base, "/"))
	if err != nil {
		gitError(w, http.StatusInternalServerError, "bad upstream of "+name)
		return
	}
	r.Body = body
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = strings.TrimSuffix(target.Path, "/") + "/" + repoPath
			pr.Out.URL.RawPath = ""
			pr.Out.Host = target.Host
			pr.Out.Header.Del(SessionHeader)
			// The request has the session token as its credential: it never goes to the host.
			pr.Out.Header.Del("Authorization")
			if !anonymous {
				pr.Out.SetBasicAuth(user, pass)
			}
		},
		Transport:     g.Transport,
		FlushInterval: -1,
		ErrorLog:      nil,
	}
	if anonymous {
		// The host wants a credential: the repository is not public. The session gets the message about the token
		// (git would else ask for a password).
		rp.ModifyResponse = func(resp *http.Response) error {
			if c := resp.StatusCode; c != http.StatusUnauthorized && c != http.StatusForbidden && c != http.StatusNotFound {
				return nil
			}
			msg := "happiest: " + noToken + " (without a token only a public repository can be fetched)\n"
			_ = resp.Body.Close()
			resp.StatusCode, resp.Status = http.StatusForbidden, "403 Forbidden"
			resp.Header = http.Header{"Content-Type": {"text/plain; charset=utf-8"}}
			resp.Body, resp.ContentLength = io.NopCloser(strings.NewReader(msg)), int64(len(msg))
			return nil
		}
	}
	g.Log.Info("git", "host", name, "service", service, "path", repoPath, "session", e.ID, "anonymous", anonymous)
	result = service
	if anonymous {
		result = "anonymous_fetch"
	}
	rp.ServeHTTP(w, r)
}

// approved asks if the user approved this push: only a push of exactly one ref can have an approval.
func (g *Git) approved(ctx context.Context, e *Entry, h GitHost, repoPath string, p *push) bool {
	if g.Allow == nil || len(p.refs) != 1 || e.ID == "" {
		return false
	}
	repo := funnel.RepoKey("https://" + h.Host + "/" + strings.TrimSuffix(repoPath, "/git-receive-pack"))
	ok, err := g.Allow(ctx, funnel.PushRequest{Session: e.ID, Repo: repo, Ref: p.refs[0], Commit: p.commits[0]})
	if err != nil {
		g.Log.Warn("push: the work funnel does not answer", "err", err)
		return false
	}
	return ok
}

func (g *Git) prefix() string {
	if g.PushPrefix == "" {
		return DefaultPushPrefix
	}
	return g.PushPrefix
}

// smartHTTP permits the three requests of git smart HTTP: GET …/info/refs?service=…, POST …/git-upload-pack and
// POST …/git-receive-pack.
func smartHTTP(r *http.Request, p string) (string, bool) {
	if strings.Contains(p, "..") || p == "" {
		return "", false
	}
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(p, "/info/refs"):
		s := r.URL.Query().Get("service")
		return s, s == "git-upload-pack" || s == "git-receive-pack"
	case r.Method == http.MethodPost && strings.HasSuffix(p, "/git-upload-pack"):
		return "git-upload-pack", true
	case r.Method == http.MethodPost && strings.HasSuffix(p, "/git-receive-pack"):
		return "git-receive-pack", true
	}
	return "", false
}

type push struct {
	body    io.ReadCloser // the full request body (without gzip)
	gzip    bool
	refs    []string
	commits []string // the new ID of each ref
	caps    string
	refused string // the first ref that is not permitted
}

// checkPush reads the command list of a push (pkt-lines up to the first flush): the refs and the capabilities.
func (g *Git) checkPush(r *http.Request) (*push, error) {
	p := &push{}
	var in io.Reader = r.Body
	if r.Header.Get("Content-Encoding") == "gzip" {
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			return nil, err
		}
		in, p.gzip = z, true
	}
	br := bufio.NewReaderSize(in, 64<<10)
	var head bytes.Buffer
	for {
		var n [4]byte
		if _, err := io.ReadFull(br, n[:]); err != nil {
			return nil, fmt.Errorf("pkt-line length: %w", err)
		}
		head.Write(n[:])
		size, err := strconv.ParseUint(string(n[:]), 16, 16)
		if err != nil {
			return nil, errors.New("bad pkt-line length")
		}
		if size == 0 { // flush: end of the commands
			break
		}
		if size < 4 {
			return nil, errors.New("bad pkt-line length")
		}
		line := make([]byte, size-4)
		if _, err := io.ReadFull(br, line); err != nil {
			return nil, fmt.Errorf("pkt-line: %w", err)
		}
		head.Write(line)
		cmd, caps, hasCaps := bytes.Cut(line, []byte{0})
		if hasCaps && p.caps == "" {
			p.caps = strings.TrimSpace(string(caps))
		}
		cmd = bytes.TrimRight(cmd, "\n")
		if bytes.HasPrefix(cmd, []byte("shallow ")) {
			continue
		}
		f := strings.Fields(string(cmd))
		if len(f) != 3 {
			return nil, fmt.Errorf("bad command %q", cmd)
		}
		p.refs, p.commits = append(p.refs, f[2]), append(p.commits, f[1])
		if ref := f[2]; p.refused == "" && !strings.HasPrefix(ref, g.prefix()) {
			p.refused = ref
		}
	}
	p.body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(&head, br), r.Body}
	return p, nil
}

func pktLine(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }

// refusePush answers a push as git-receive-pack does when it rejects refs: "ng <ref> <reason>" for each ref of
// the push. git shows "! [remote rejected] … (<reason>)" and stops with an error.
func (g *Git) refusePush(w http.ResponseWriter, p *push) {
	var report strings.Builder
	report.WriteString(pktLine("unpack ok\n"))
	for _, ref := range p.refs {
		reason := fmt.Sprintf("happiest: push refused for %s: a session can push only to %s…", ref, g.prefix())
		if ref != p.refused && strings.HasPrefix(ref, g.prefix()) {
			reason = fmt.Sprintf("happiest: push refused, because %s is in the same push", p.refused)
		}
		report.WriteString(pktLine("ng " + ref + " " + reason + "\n"))
	}
	report.WriteString("0000")
	w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
	w.Header().Set("Cache-Control", "no-cache")
	caps := " " + p.caps + " "
	if !strings.Contains(caps, " side-band-64k ") && !strings.Contains(caps, " side-band ") {
		_, _ = io.WriteString(w, report.String())
		return
	}
	max := 65515
	if !strings.Contains(caps, " side-band-64k ") {
		max = 995
	}
	var out strings.Builder
	out.WriteString(pktLine("\x02happiest: only " + g.prefix() + "… can be pushed from a session\n"))
	rep := report.String()
	for len(rep) > 0 {
		n := min(len(rep), max)
		out.WriteString(pktLine("\x01" + rep[:n]))
		rep = rep[n:]
	}
	out.WriteString("0000")
	_, _ = io.WriteString(w, out.String())
}

// ParseGitHosts reads the JSON list of the manifest (HAPPIEST_GIT_HOSTS, --git-hosts).
func ParseGitHosts(s string) ([]GitHost, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var hs []GitHost
	if err := json.Unmarshal([]byte(s), &hs); err != nil {
		return nil, err
	}
	for i := range hs {
		hs[i].Name = strings.ToLower(hs[i].Name)
		if hs[i].Name == "" || hs[i].Host == "" || strings.ContainsAny(hs[i].Name, "/ ") {
			return nil, fmt.Errorf("git host %d: name and host are necessary", i)
		}
	}
	return hs, nil
}
