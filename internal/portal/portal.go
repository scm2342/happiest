package portal

import (
	"context"
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Group names of the realm happiest (question 30 to 32).
const (
	GroupUsers  = "happiest-users"
	GroupAdmins = "happiest-admins"
)

var userName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)

// Pairing is the answer of GET /pairing of a daemon (proxy.PairingState).
type Pairing struct {
	State        string `json:"state"`
	SyncDeviceID string `json:"syncDeviceId"`
	WebURL       string `json:"webUrl"`
	MobileURL    string `json:"mobileUrl"`
	ExpiresAt    string `json:"expiresAt"`
	ClaudeToken  bool   `json:"claudeToken"`
}

// Portal is the HTTP handler.
type Portal struct {
	Verifier *Verifier
	// Users are the happiest users (the Nix list); the admin view shows them.
	Users []string
	// DaemonURL gives the address of the pairing port of a user, for example
	// http://happier-daemon.happiest-<user>.svc.cluster.local:7003.
	DaemonURL func(user string) string
	HTTP      *http.Client
	// BasePath is the path of the HTTPRoute, for example "/happiest".
	BasePath string
	Log      *slog.Logger
}

type userView struct {
	User    string
	Known   bool
	Pairing *Pairing
	Err     string
	// The links after the check of their schemes (html/template refuses the scheme happier: by itself).
	WebLink, MobileLink template.URL
}

type pageData struct {
	Viewer string
	Admin  bool
	Own    *userView
	All    []userView
}

func (p *Portal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, p.BasePath)
	if path == "/healthz" {
		_, _ = w.Write([]byte("ok\n"))
		return
	}
	if r.Method != http.MethodGet || (path != "" && path != "/") {
		http.NotFound(w, r)
		return
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	c, err := p.Verifier.Verify(tok)
	if tok == "" || err != nil {
		p.Log.Warn("refused", "err", err)
		http.Error(w, "not logged in", http.StatusUnauthorized)
		return
	}
	isUser, isAdmin := slices.Contains(c.Groups, GroupUsers), slices.Contains(c.Groups, GroupAdmins)
	if !isUser && !isAdmin {
		p.Log.Warn("refused: no group", "user", c.Username)
		http.Error(w, "your account is not in the group "+GroupUsers, http.StatusForbidden)
		return
	}
	d := pageData{Viewer: c.Username, Admin: isAdmin}
	if userName.MatchString(c.Username) {
		v := p.view(r.Context(), c.Username, true)
		d.Own = &v
	}
	if isAdmin {
		for _, u := range p.Users {
			v := p.view(r.Context(), u, false)
			d.All = append(d.All, v)
		}
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	if err := page.Execute(w, d); err != nil {
		p.Log.Error("page", "err", err)
	}
}

// view asks the daemon of a user. Links only when withLinks (the own daemon) and only with the expected schemes.
func (p *Portal) view(ctx context.Context, user string, withLinks bool) userView {
	v := userView{User: user, Known: slices.Contains(p.Users, user)}
	if !v.Known {
		return v
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, p.DaemonURL(user)+"/pairing", nil)
	c := p.HTTP
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		v.Err = "the daemon does not answer"
		p.Log.Warn("daemon", "user", user, "err", err)
		return v
	}
	defer resp.Body.Close()
	var pr Pairing
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&pr) != nil {
		v.Err = "the daemon gives no state"
		return v
	}
	if withLinks && scheme(pr.WebURL, "https") {
		v.WebLink = template.URL(pr.WebURL) // #nosec G203 -- the scheme is checked
	}
	if withLinks && scheme(pr.MobileURL, "happier") {
		v.MobileLink = template.URL(pr.MobileURL) // #nosec G203 -- the scheme is checked
	}
	pr.WebURL, pr.MobileURL = "", ""
	v.Pairing = &pr
	return v
}

func scheme(raw, want string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == want
}

var page = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>happiest</title>
<style>body{font-family:sans-serif;max-width:46rem;margin:2rem auto;padding:0 1rem;line-height:1.5}
.ok{color:#176117}.missing{color:#a3191b}a.button{display:inline-block;padding:.5rem 1rem;border:1px solid #333;border-radius:.4rem;margin:.3rem 0;text-decoration:none}
td,th{padding:.2rem .8rem;text-align:left}</style></head><body>
<h1>happiest</h1>
<p>Logged in as <b>{{.Viewer}}</b>.</p>
{{with .Own}}
<h2>Your daemon</h2>
{{if not .Known}}<p class="missing">There is no happiest daemon for {{.User}}. Ask the admin to add you.</p>
{{else if .Err}}<p class="missing">{{.Err}}. Try again in a minute.</p>
{{else if eq .Pairing.State "waiting"}}
<p>Your daemon is not logged in to Happier yet. Approve it with your Happier account (you must be logged in there):</p>
{{if .WebLink}}<p><a class="button" href="{{.WebLink}}" rel="noreferrer">Approve in the Happier web app</a></p>{{end}}
{{if .MobileLink}}<p><a class="button" href="{{.MobileLink}}" rel="noreferrer">Approve in the Happier app (on the phone)</a></p>{{end}}
<p>The links are valid until {{.Pairing.ExpiresAt}}. Do not give them to another person: the first account that approves gets the daemon. Reload this page after the approval.</p>
{{else if eq .Pairing.State "loggedIn"}}
<p class="ok">Your daemon is logged in to Happier.</p>
{{if .Pairing.ClaudeToken}}<p class="ok">The proxy has a Claude token.</p>
{{else}}<p class="missing">The proxy has no Claude token yet.</p>{{end}}
<p>In the Happier app: save your Claude setup token (from <code>claude setup-token</code>) as a saved secret, and add the custom ACP backend
<b>happiest</b> (command <code>/bin/happiest-launch</code>, session resume on) with the environment variable <code>HAPPIEST_CLAUDE_TOKEN</code> = that saved secret.
The proxy gets the token at the first message of a session.</p>
{{if .Pairing.SyncDeviceID}}<p>Sync of a workspace with your laptop (optional): in Syncthing on the laptop, add the device <code>{{.Pairing.SyncDeviceID}}</code>.
Then, in the terminal of the daemon: <code>happiest-sync pair LAPTOP-DEVICE-ID</code> and <code>happiest-sync share WORKSPACE laptop</code>.</p>{{end}}
{{else}}<p class="missing">The state of your daemon is not known yet. Try again in a minute.</p>{{end}}
{{end}}
{{if .Admin}}
<h2>All users (admin)</h2>
<table><tr><th>User</th><th>Happier</th><th>Claude token</th></tr>
{{range .All}}<tr><td>{{.User}}</td>
{{if .Err}}<td class="missing" colspan="2">{{.Err}}</td>
{{else}}<td>{{.Pairing.State}}</td><td>{{if .Pairing.ClaudeToken}}yes{{else}}no{{end}}</td>{{end}}</tr>
{{end}}</table>
{{end}}
</body></html>
`))
