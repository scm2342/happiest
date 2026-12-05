package portal

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const iss = "https://kc.example/realms/happiest"

type keyPair struct {
	kid string
	key *rsa.PrivateKey
}

func newKey(t *testing.T, kid string) keyPair {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return keyPair{kid, k}
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (k keyPair) sign(t *testing.T, alg string, claims map[string]any) string {
	t.Helper()
	h, _ := json.Marshal(map[string]string{"alg": alg, "kid": k.kid, "typ": "JWT"})
	c, _ := json.Marshal(claims)
	in := b64(h) + "." + b64(c)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k.key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return in + "." + b64(sig)
}

func jwks(keys ...keyPair) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var out []map[string]string
		for _, k := range keys {
			out = append(out, map[string]string{"kid": k.kid, "kty": "RSA", "use": "sig",
				"n": b64(k.key.N.Bytes()), "e": b64(big.NewInt(int64(k.key.E)).Bytes())})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": out})
	}))
}

func claims(user string, groups ...string) map[string]any {
	return map[string]any{"iss": iss, "exp": time.Now().Add(time.Hour).Unix(), "azp": "happiest-portal",
		"preferred_username": user, "groups": groups}
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestVerifier(t *testing.T) {
	good, other := newKey(t, "k1"), newKey(t, "k1")
	srv := jwks(good)
	defer srv.Close()
	v := &Verifier{Issuer: iss, ClientID: "happiest-portal", JWKSURL: srv.URL}
	if c, err := v.Verify(good.sign(t, "RS256", claims("sven", GroupUsers))); err != nil || c.Username != "sven" {
		t.Fatalf("valid token: %v %+v", err, c)
	}
	bad := map[string]string{
		"other key":    other.sign(t, "RS256", claims("sven")),
		"alg none":     good.sign(t, "none", claims("sven")),
		"alg HS256":    good.sign(t, "HS256", claims("sven")),
		"other issuer": good.sign(t, "RS256", map[string]any{"iss": "https://evil", "exp": time.Now().Add(time.Hour).Unix(), "azp": "happiest-portal"}),
		"expired":      good.sign(t, "RS256", map[string]any{"iss": iss, "exp": time.Now().Add(-time.Minute).Unix(), "azp": "happiest-portal"}),
		"no expiry":    good.sign(t, "RS256", map[string]any{"iss": iss, "azp": "happiest-portal"}),
		"other client": good.sign(t, "RS256", map[string]any{"iss": iss, "exp": time.Now().Add(time.Hour).Unix(), "azp": "x"}),
		"garbage":      "a.b.c",
	}
	for name, tok := range bad {
		if _, err := v.Verify(tok); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func setup(t *testing.T, state string) (keyPair, *httptest.Server, *[]string) {
	t.Helper()
	k := newKey(t, "k1")
	srv := jwks(k)
	t.Cleanup(srv.Close)
	var asked []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := r.Header.Get("X-Test-User")
		asked = append(asked, user)
		_, _ = io.WriteString(w, `{"state":"`+state+`","webUrl":"https://app.example/terminal/connect#key=K`+user+
			`","mobileUrl":"happier://terminal?key=K`+user+`","expiresAt":"2099-01-01T00:00:00Z","claudeToken":true}`)
	}))
	t.Cleanup(daemon.Close)
	p := &Portal{
		Verifier:  &Verifier{Issuer: iss, ClientID: "happiest-portal", JWKSURL: srv.URL},
		Users:     []string{"sven", "alice"},
		DaemonURL: func(u string) string { return daemon.URL + "/" + u },
		HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			parts := strings.Split(r.URL.Path, "/")
			r.Header.Set("X-Test-User", parts[1])
			return http.DefaultTransport.RoundTrip(r)
		})},
		BasePath: "/happiest",
		Log:      quiet(),
	}
	front := httptest.NewServer(p)
	t.Cleanup(front.Close)
	return k, front, &asked
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func get(t *testing.T, url, tok string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func TestUserSeesOnlyTheOwnLinks(t *testing.T) {
	k, front, asked := setup(t, "waiting")
	code, body, h := get(t, front.URL+"/happiest/", k.sign(t, "RS256", claims("sven", GroupUsers)))
	if code != 200 || !strings.Contains(body, "#key=Ksven") || !strings.Contains(body, "happier://terminal?key=Ksven") {
		t.Fatalf("%d %s", code, body)
	}
	if strings.Contains(body, "Kalice") || strings.Join(*asked, ",") != "sven" {
		t.Fatalf("other users: asked %v", *asked)
	}
	if h.Get("Cache-Control") != "no-store" || !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("headers: %v", h)
	}
}

func TestAdminSeesStatusNotLinks(t *testing.T) {
	k, front, _ := setup(t, "waiting")
	code, body, _ := get(t, front.URL+"/happiest/", k.sign(t, "RS256", claims("boss", GroupAdmins)))
	if code != 200 || !strings.Contains(body, "<td>sven</td>") || !strings.Contains(body, "<td>alice</td>") {
		t.Fatalf("%d %s", code, body)
	}
	if strings.Contains(body, "key=K") {
		t.Fatalf("the admin view shows links: %s", body)
	}
	if !strings.Contains(body, "no happiest daemon for boss") {
		t.Fatalf("the admin has no daemon: %s", body)
	}
}

func TestRefusals(t *testing.T) {
	k, front, asked := setup(t, "waiting")
	if code, _, _ := get(t, front.URL+"/happiest/", ""); code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", code)
	}
	if code, _, _ := get(t, front.URL+"/happiest/", k.sign(t, "RS256", claims("sven"))); code != http.StatusForbidden {
		t.Fatalf("no group: %d", code)
	}
	// A user name that is not a name of happiest: no request to a daemon address made from it.
	code, body, _ := get(t, front.URL+"/happiest/", k.sign(t, "RS256", claims("x.evil.svc/", GroupUsers)))
	if code != 200 || len(*asked) != 0 || strings.Contains(body, "Your daemon") {
		t.Fatalf("bad user name: %d asked %v", code, *asked)
	}
	if code, _, _ := get(t, front.URL+"/happiest/healthz", ""); code != 200 {
		t.Fatalf("healthz: %d", code)
	}
}

func TestLinksWithOtherSchemesAreDropped(t *testing.T) {
	k := newKey(t, "k1")
	srv := jwks(k)
	defer srv.Close()
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"state":"waiting","webUrl":"javascript:alert(1)","mobileUrl":"https://x","expiresAt":"x"}`)
	}))
	defer daemon.Close()
	p := &Portal{Verifier: &Verifier{Issuer: iss, JWKSURL: srv.URL}, Users: []string{"sven"},
		DaemonURL: func(string) string { return daemon.URL }, BasePath: "/happiest", Log: quiet()}
	front := httptest.NewServer(p)
	defer front.Close()
	_, body, _ := get(t, front.URL+"/happiest/", k.sign(t, "RS256", claims("sven", GroupUsers)))
	if strings.Contains(body, "javascript:") || strings.Contains(body, `href="https://x"`) {
		t.Fatalf("%s", body)
	}
}

// ADR-0019: a member of the group without a daemon: the portal asks the provisioner with the token of the login,
// and shows that the daemon is made until it answers. A user of the list and a user without the group: no request.
func TestProvisioning(t *testing.T) {
	k := newKey(t, "k1")
	srv := jwks(k)
	defer srv.Close()
	var got []string
	prov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, `{"user":"carol","state":"created"}`)
	}))
	defer prov.Close()
	daemonUp := false
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !daemonUp {
			http.Error(w, "no", http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, `{"state":"waiting","webUrl":"https://app.happier.dev/x","expiresAt":"soon"}`)
	}))
	defer daemon.Close()
	p := &Portal{Verifier: &Verifier{Issuer: iss, JWKSURL: srv.URL}, Users: []string{"sven"},
		DaemonURL: func(string) string { return daemon.URL }, BasePath: "/happiest-next", ProvisionURL: prov.URL,
		Log: quiet()}
	front := httptest.NewServer(p)
	defer front.Close()
	tok := k.sign(t, "RS256", claims("carol", GroupUsers))
	_, body, _ := get(t, front.URL+"/happiest-next/", tok)
	if len(got) != 1 || got[0] != "POST Bearer "+tok || !strings.Contains(body, "Your daemon is being made") {
		t.Fatalf("first login: %v\n%s", got, body)
	}
	daemonUp = true
	_, body, _ = get(t, front.URL+"/happiest-next/", tok)
	if !strings.Contains(body, "Approve in the Happier web app") {
		t.Fatalf("after the daemon started:\n%s", body)
	}
	got = nil
	get(t, front.URL+"/happiest-next/", k.sign(t, "RS256", claims("sven", GroupUsers)))
	get(t, front.URL+"/happiest-next/", k.sign(t, "RS256", claims("dave", GroupAdmins)))
	if len(got) != 0 {
		t.Fatalf("the provisioner was asked for a user of the list or an admin without the group: %v", got)
	}
}
