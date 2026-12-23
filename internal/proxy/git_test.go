package proxy

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scm2342/happiest/internal/metrics"
)

// lastMetrics is the metrics registry of the next gitSetup.
var lastMetrics *metrics.Registry

type gitSeen struct {
	method, path, query, auth string
	body                      []byte
}

// gitSetup gives a proxy front with the route /git/test/ to a fake host, and a registered session token.
func gitSetup(t *testing.T, tokens map[string]string) (front *httptest.Server, token string, got chan gitSeen) {
	t.Helper()
	got = make(chan gitSeen, 4)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- gitSeen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), b}
		// A repository below /private/ needs a credential, as at a git host.
		if strings.Contains(r.URL.Path, "/private/") && r.Header.Get("Authorization") == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, "upstream-ok")
	}))
	t.Cleanup(up.Close)
	reg := NewRegistry(quiet())
	g := &Git{Hosts: []GitHost{{Name: "test", Host: "git.example", URL: up.URL + "/base", Username: "oauth2"}},
		Registry: reg, Log: quiet(), Metrics: lastMetrics}
	reg.OnGitTokens = g.SetGitTokens
	front = httptest.NewServer(HandlerWithGit(reg, nil, g, quiet()))
	t.Cleanup(front.Close)

	sock := filepath.Join(t.TempDir(), "p.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() { _ = reg.Serve(l) }()
	lease, err := Register(sock, Registration{Key: "k", ID: "S", Pod: "p", GitTokens: tokens})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lease.Close() })
	return front, lease.Token, got
}

func gitReq(t *testing.T, method, url, token string, body io.Reader, hdr map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, body)
	if token != "" {
		req.SetBasicAuth("happiest", token)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func pkt(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }

const zero = "0000000000000000000000000000000000000000"
const oid = "1111111111111111111111111111111111111111"

func TestGitFetchGetsTheTokenOfTheUser(t *testing.T) {
	front, tok, got := gitSetup(t, map[string]string{"TEST": "glpat-secret"})
	code, body := gitReq(t, "GET", front.URL+"/git/test/group/repo.git/info/refs?service=git-upload-pack", tok, nil, nil)
	if code != 200 || body != "upstream-ok" {
		t.Fatalf("info/refs: %d %q", code, body)
	}
	s := <-got
	want := "Basic " + b64("oauth2:glpat-secret")
	if s.path != "/base/group/repo.git/info/refs" || s.query != "service=git-upload-pack" || s.auth != want {
		t.Fatalf("upstream saw %+v", s)
	}
}

func TestGitUserColonToken(t *testing.T) {
	front, tok, got := gitSetup(t, map[string]string{"test": "sven:gitea-token"})
	if code, _ := gitReq(t, "POST", front.URL+"/git/test/sven/repo.git/git-upload-pack", tok, strings.NewReader("x"), nil); code != 200 {
		t.Fatal(code)
	}
	if s := <-got; s.auth != "Basic "+b64("sven:gitea-token") {
		t.Fatalf("auth %q", s.auth)
	}
}

func TestGitPushFilter(t *testing.T) {
	lastMetrics = metrics.New(nil)
	defer func() { lastMetrics = nil }()
	mx := lastMetrics
	front, tok, got := gitSetup(t, map[string]string{"test": "tok"})
	defer func() {
		var b strings.Builder
		mx.Write(&b)
		if !strings.Contains(b.String(), `happiest_git_requests_total{host="test",result="refused_push"} 2`) {
			t.Errorf("metrics:\n%s", b.String())
		}
	}()
	url := front.URL + "/git/test/g/r.git/git-receive-pack"
	ok := pkt(zero+" "+oid+" refs/heads/happiest/fix\x00report-status side-band-64k\n") + "0000" + "PACKDATA"
	code, body := gitReq(t, "POST", url, tok, strings.NewReader(ok), nil)
	if code != 200 {
		t.Fatalf("push to happiest/: %d %s", code, body)
	}
	if s := <-got; string(s.body) != ok {
		t.Fatalf("the body changed: %q", s.body)
	}

	bad := pkt(zero+" "+oid+" refs/heads/happiest/x\x00report-status\n") + pkt(oid+" "+oid+" refs/heads/main\n") + "0000PACK"
	code, body = gitReq(t, "POST", url, tok, strings.NewReader(bad), nil)
	if code != 200 || !strings.Contains(body, "ng refs/heads/main happiest: push refused for refs/heads/main") ||
		!strings.Contains(body, "ng refs/heads/happiest/x happiest: push refused, because refs/heads/main") {
		t.Fatalf("push to main: %d %q", code, body)
	}
	// With side-band-64k, the report is in band 1, and a message in band 2.
	sb := pkt(oid+" "+oid+" refs/tags/v1\x00report-status side-band-64k\n") + "0000PACK"
	code, body = gitReq(t, "POST", url, tok, strings.NewReader(sb), nil)
	if code != 200 || !strings.Contains(body, "\x02happiest: only") || !strings.Contains(body, "\x01"+pkt("unpack ok\n")) {
		t.Fatalf("side-band: %d %q", code, body)
	}
	select {
	case s := <-got:
		t.Fatalf("a refused push reached the host: %+v", s)
	default:
	}

	// gzip: the proxy reads the commands and sends the plain body.
	var z bytes.Buffer
	zw := gzip.NewWriter(&z)
	_, _ = io.WriteString(zw, ok)
	zw.Close()
	code, _ = gitReq(t, "POST", url, tok, &z, map[string]string{"Content-Encoding": "gzip"})
	if s := <-got; code != 200 || string(s.body) != ok {
		t.Fatalf("gzip push: %d %q", code, s.body)
	}
}

func TestGitRefusals(t *testing.T) {
	front, tok, _ := gitSetup(t, nil)
	cases := []struct {
		name, method, path, token string
		want                      int
		text                      string
	}{
		{"no session token", "GET", "/git/test/r.git/info/refs?service=git-upload-pack", "", 401, "no session token"},
		{"bad session token", "GET", "/git/test/r.git/info/refs?service=git-upload-pack", "nope", 403, "not valid"},
		{"unknown host", "GET", "/git/other/r.git/info/refs?service=git-upload-pack", tok, 404, "no git host"},
		{"API path", "GET", "/git/test/api/v4/projects", tok, 403, "smart HTTP"},
		{"bad service", "GET", "/git/test/r.git/info/refs?service=x", tok, 403, "smart HTTP"},
		{"no token of the user: a push", "GET", "/git/test/r.git/info/refs?service=git-receive-pack", tok, 403, "HAPPIEST_GIT_TOKEN_TEST"},
		{"no token of the user: the pack of a push", "POST", "/git/test/r.git/git-receive-pack", tok, 403, "HAPPIEST_GIT_TOKEN_TEST"},
	}
	for _, c := range cases {
		code, body := gitReq(t, c.method, front.URL+c.path, c.token, nil, nil)
		if code != c.want || !strings.Contains(body, c.text) {
			t.Errorf("%s: %d %q", c.name, code, body)
		}
	}
}

// Question 103: without a token of the user a fetch reaches the host with no credential (the host decides: it
// gives a public repository). The session token never goes to the host.
func TestGitFetchWithoutATokenIsAnonymous(t *testing.T) {
	front, tok, got := gitSetup(t, nil)
	for _, c := range []struct{ method, path string }{
		{"GET", "/git/test/pub/r.git/info/refs?service=git-upload-pack"},
		{"POST", "/git/test/pub/r.git/git-upload-pack"},
	} {
		code, _ := gitReq(t, c.method, front.URL+c.path, tok, strings.NewReader("x"), nil)
		s := <-got
		if code != 200 || s.auth != "" || !strings.HasPrefix(s.path, "/base/pub/r.git/") {
			t.Fatalf("%s %s: %d, seen %+v", c.method, c.path, code, s)
		}
	}
	// A private repository: the message about the token, and no request for a password.
	code, body := gitReq(t, "GET", front.URL+"/git/test/private/r.git/info/refs?service=git-upload-pack", tok, nil, nil)
	<-got
	if code != 403 || !strings.Contains(body, "HAPPIEST_GIT_TOKEN_TEST") {
		t.Fatalf("private repository without a token: %d %q", code, body)
	}
}

func TestParseGitHosts(t *testing.T) {
	hs, err := ParseGitHosts(`[{"name":"GitLab","host":"gitlab.com","username":"oauth2"}]`)
	if err != nil || len(hs) != 1 || hs[0].Name != "gitlab" {
		t.Fatalf("%v %v", hs, err)
	}
	if _, err := ParseGitHosts(`[{"name":"x"}]`); err == nil {
		t.Fatal("a host without host name")
	}
	if hs, err := ParseGitHosts(""); err != nil || hs != nil {
		t.Fatal("empty")
	}
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
