package proxy

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"
)

// Pairing is GET /pairing on the port for the portal (ADR-0014, plan 02 "Portal"). The start script of the daemon
// container writes the file: the links of a pending Happier login (never the claim secret), or the state after the
// login. The handler gives only the known fields, so that nothing else from the file goes out.
type Pairing struct {
	File string
	// Model gives whether a Claude token is loaded (no token in the answer). Can be nil.
	Model *Model
	Log   *slog.Logger
	// SyncIDFile has the device ID of the Syncthing of the daemon pod (happiest-sync run). Can be empty.
	SyncIDFile string
}

// PairingState is the file and the answer.
type PairingState struct {
	State     string `json:"state"` // "waiting", "loggedIn" or "unknown"
	WebURL    string `json:"webUrl,omitempty"`
	MobileURL string `json:"mobileUrl,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	// ClaudeToken: happiest-proxy has a Claude token (from the file or a session).
	ClaudeToken bool `json:"claudeToken"`
	// SyncDeviceID is the device ID of the Syncthing of the daemon pod (for the laptop), when it runs.
	SyncDeviceID string `json:"syncDeviceId,omitempty"`
}

func (p *Pairing) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.URL.Path != "/pairing" {
		http.NotFound(w, r)
		return
	}
	st := PairingState{State: "unknown"}
	if b, err := os.ReadFile(p.File); err == nil {
		var f PairingState
		if json.Unmarshal(b, &f) == nil {
			switch f.State {
			case "loggedIn":
				st.State = f.State
			case "waiting":
				if t, err := time.Parse(time.RFC3339, f.ExpiresAt); err == nil && time.Now().Before(t) {
					st = PairingState{State: f.State, WebURL: f.WebURL, MobileURL: f.MobileURL, ExpiresAt: f.ExpiresAt}
				}
			}
		}
	}
	if p.Model != nil {
		tok, err := p.Model.currentToken()
		st.ClaudeToken = err == nil && tok != ""
	}
	if p.SyncIDFile != "" {
		if b, err := os.ReadFile(p.SyncIDFile); err == nil {
			st.SyncDeviceID = strings.TrimSpace(string(b))
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(st)
}
