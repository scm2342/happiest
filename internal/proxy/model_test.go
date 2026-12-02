package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type seen struct{ auth, apiKey, path, beta string }

func modelSetup(t *testing.T) (*Lease, *httptest.Server, string, chan seen) {
	t.Helper()
	got := make(chan seen, 10)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- seen{r.Header.Get("Authorization"), r.Header.Get("X-Api-Key"), r.URL.Path, r.Header.Get("Anthropic-Beta")}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: message_stop\ndata: {}\n\n")
	}))
	t.Cleanup(upstream.Close)
	reg, sock := startRegistry(t)
	lease, err := Register(sock, Registration{Key: "k1", Pod: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lease.Close() })
	tokenFile := filepath.Join(t.TempDir(), "token")
	u, _ := url.Parse(upstream.URL)
	m := &Model{Registry: reg, TokenFile: tokenFile, Upstream: u, Paths: DefaultModelPaths, Log: quiet()}
	front := httptest.NewServer(Handler(reg, m, quiet()))
	t.Cleanup(front.Close)
	return lease, front, tokenFile, got
}

func post(t *testing.T, url, bearer string, extra map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(`{"model":"x"}`))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for k, v := range extra {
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

func TestModelSwapsTheToken(t *testing.T) {
	lease, front, tokenFile, got := modelSetup(t)
	if code, body := post(t, front.URL+"/model/v1/messages", lease.Token, nil); code != http.StatusServiceUnavailable || !strings.Contains(body, "happiest login claude") {
		t.Fatalf("without a token file: %d %q", code, body)
	}
	if err := os.WriteFile(tokenFile, []byte("sk-ant-oat01-real\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, body := post(t, front.URL+"/model/v1/messages", lease.Token, map[string]string{"X-Api-Key": "leak", "Anthropic-Beta": "oauth-2025-04-20"})
	if code != 200 || !strings.Contains(body, "message_stop") {
		t.Fatalf("permitted: %d %q", code, body)
	}
	s := <-got
	if s.auth != "Bearer sk-ant-oat01-real" || s.apiKey != "" || s.path != "/v1/messages" || s.beta != "oauth-2025-04-20" {
		t.Fatalf("upstream saw %+v", s)
	}
	if strings.Contains(s.auth, lease.Token) {
		t.Fatal("session token reached the upstream")
	}

	// A new token file (a renewed Secret) is used without a restart.
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(tokenFile, []byte("sk-ant-oat01-new"), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Minute)
	_ = os.Chtimes(tokenFile, future, future)
	post(t, front.URL+"/model/v1/messages/count_tokens", lease.Token, nil)
	if s := <-got; s.auth != "Bearer sk-ant-oat01-new" || s.path != "/v1/messages/count_tokens" {
		t.Fatalf("after renewal: %+v", s)
	}
}

func TestModelRefusals(t *testing.T) {
	lease, front, tokenFile, got := modelSetup(t)
	_ = os.WriteFile(tokenFile, []byte("sk-ant-oat01-real"), 0o600)
	for _, c := range []struct {
		name, path, bearer string
	}{
		{"no session token", "/model/v1/messages", ""},
		{"unknown session token", "/model/v1/messages", "nope"},
		{"path not permitted", "/model/v1/files", lease.Token},
		{"path traversal", "/model/v1/messages/../files", lease.Token},
	} {
		if code, _ := post(t, front.URL+c.path, c.bearer, nil); code == 200 {
			t.Errorf("%s: permitted", c.name)
		}
	}
	select {
	case s := <-got:
		t.Fatalf("a refused request reached the upstream: %+v", s)
	default:
	}
}

func TestStatus(t *testing.T) {
	_, front, tokenFile, _ := modelSetup(t)
	get := func() string {
		resp, err := http.Get(front.URL + "/status")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if s := get(); !strings.Contains(s, `"claudeToken":false`) {
		t.Fatalf("status without token: %s", s)
	}
	_ = os.WriteFile(tokenFile, []byte("sk-ant-oat01-secret"), 0o600)
	s := get()
	if !strings.Contains(s, `"claudeToken":true`) || strings.Contains(s, "secret") {
		t.Fatalf("status with token: %s", s)
	}
}

// ADR-0014: the token of a Happier saved secret comes with the registration of a session (from the launcher). It
// beats the file, the registry does not keep it, and /status names the source without the token.
func TestModelTokenFromTheRegistration(t *testing.T) {
	got := make(chan string, 4)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Header.Get("Authorization")
	}))
	t.Cleanup(upstream.Close)
	reg, sock := startRegistry(t)
	tokenFile := filepath.Join(t.TempDir(), "token")
	_ = os.WriteFile(tokenFile, []byte("sk-ant-oat01-file"), 0o600)
	u, _ := url.Parse(upstream.URL)
	m := &Model{Registry: reg, TokenFile: tokenFile, Upstream: u, Paths: DefaultModelPaths, Log: quiet()}
	reg.OnClaudeToken = m.SetClaudeToken
	front := httptest.NewServer(Handler(reg, m, quiet()))
	t.Cleanup(front.Close)

	lease, err := Register(sock, Registration{Key: "k1", Pod: "p1", ClaudeToken: "sk-ant-oat01-saved"})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	if code, body := post(t, front.URL+"/model/v1/messages", lease.Token, nil); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if a := <-got; a != "Bearer sk-ant-oat01-saved" {
		t.Fatalf("upstream got %q, want the token of the registration", a)
	}
	e, ok := reg.Lookup(lease.Token)
	if !ok || e.ClaudeToken != "" {
		t.Fatalf("the registry keeps the Claude token: %+v", e)
	}
	resp, err := http.Get(front.URL + "/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if s := string(b); !strings.Contains(s, `"claudeTokenSource":"session"`) || strings.Contains(s, "saved\"") || strings.Contains(s, "oat01") {
		t.Fatalf("status: %s", s)
	}

	// A registration without a token keeps the token.
	l2, err := Register(sock, Registration{Key: "k2", Pod: "p2"})
	if err != nil {
		t.Fatal(err)
	}
	defer l2.Close()
	if code, _ := post(t, front.URL+"/model/v1/messages", l2.Token, nil); code != http.StatusOK {
		t.Fatal(code)
	}
	if a := <-got; a != "Bearer sk-ant-oat01-saved" {
		t.Fatalf("after a registration without token: %q", a)
	}
}
