package proxy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pairingGet(t *testing.T, h http.Handler, path string) (int, PairingState, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	var st PairingState
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	return rec.Code, st, rec.Body.String()
}

func TestPairing(t *testing.T) {
	f := filepath.Join(t.TempDir(), "pairing.json")
	p := &Pairing{File: f, Log: quiet()}
	if _, st, _ := pairingGet(t, p, "/pairing"); st.State != "unknown" {
		t.Fatalf("no file: %+v", st)
	}
	exp := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
	_ = os.WriteFile(f, []byte(`{"state":"waiting","webUrl":"https://w/x#key=k","mobileUrl":"happier://terminal?key=k",`+
		`"expiresAt":"`+exp+`","claimSecret":"must-not-go-out"}`), 0o600)
	_, st, body := pairingGet(t, p, "/pairing")
	if st.State != "waiting" || st.WebURL != "https://w/x#key=k" || st.MobileURL == "" || strings.Contains(body, "must-not-go-out") {
		t.Fatalf("waiting: %s", body)
	}
	old := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	_ = os.WriteFile(f, []byte(`{"state":"waiting","webUrl":"https://w","expiresAt":"`+old+`"}`), 0o600)
	if _, st, body := pairingGet(t, p, "/pairing"); st.State != "unknown" || st.WebURL != "" {
		t.Fatalf("expired links must not go out: %s", body)
	}
	_ = os.WriteFile(f, []byte(`{"state":"loggedIn","webUrl":"https://stale"}`), 0o600)
	if _, st, body := pairingGet(t, p, "/pairing"); st.State != "loggedIn" || st.WebURL != "" {
		t.Fatalf("logged in: %s", body)
	}
	if code, _, _ := pairingGet(t, p, "/status"); code != http.StatusNotFound {
		t.Fatalf("other paths: %d", code)
	}
}
