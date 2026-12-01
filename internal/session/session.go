// Package session names the objects of one Happier session (plan 02, ADR-0009: the session ID names the sandbox).
package session

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Labels on every session pod.
const (
	LabelApp       = "app.kubernetes.io/name"
	LabelComponent = "app.kubernetes.io/component"
	LabelSession   = "happiest.dev/session"
	LabelUser      = "happiest.dev/user"
	LabelDaemonUID = "happiest.dev/daemon-uid"
	// AnnotationSessionID keeps the full Happier session ID (a label value is limited to 63 characters).
	AnnotationSessionID = "happiest.dev/session-id"

	AppName       = "happiest"
	ComponentPod  = "session"
	probePrefix   = "probe-"
	maxNameLength = 63
)

// Session is one start of the backend by the Happier daemon.
type Session struct {
	// ID is HAPPIER_SESSION_ID. Empty for a capability probe.
	ID string
	// Probe is true when Happier starts the backend without a session (capability probe).
	Probe bool
	// User owns the session (plan 02, "Users").
	User string
}

// Key is a DNS-1123 label for the session: unique, at most 63 characters, stable for the same ID.
// Two IDs that differ only in characters that a label cannot have get different keys (the hash suffix).
func (s Session) Key() string {
	if s.Probe {
		return probePrefix + shortHash(s.ID)
	}
	return label(s.ID, maxNameLength)
}

// PodName is the name of the session pod: "hl-<user>-<key>", at most 63 characters.
func (s Session) PodName() string {
	return label("hl-"+s.User+"-"+s.Key(), maxNameLength)
}

// ConfigSubPath is the directory of the Claude configuration of the session on its volume.
// A probe has none (empty string).
func (s Session) ConfigSubPath() string {
	if s.Probe {
		return ""
	}
	return s.Key()
}

// label makes a lower-case DNS-1123 label from v. If v is not already a valid label of at most max characters,
// the result is a cleaned prefix plus "-" plus 8 hex characters of the SHA-256 of v.
func label(v string, max int) string {
	if isLabel(v) && len(v) <= max {
		return v
	}
	var b strings.Builder
	for _, r := range strings.ToLower(v) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	clean := strings.Trim(b.String(), "-")
	for strings.Contains(clean, "--") {
		clean = strings.ReplaceAll(clean, "--", "-")
	}
	h := shortHash(v)
	if room := max - len(h) - 1; len(clean) > room {
		clean = strings.TrimRight(clean[:room], "-")
	}
	if clean == "" {
		return "x-" + h
	}
	return clean + "-" + h
}

func isLabel(v string) bool {
	if v == "" || v[0] == '-' || v[len(v)-1] == '-' {
		return false
	}
	for _, r := range v {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

func shortHash(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:4])
}
