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

// ValidUserName is true for a happiest user name: a part of a Kubernetes name (lowercase letters, digits and "-",
// 1 to 32 characters, a letter or a digit at both ends).
func ValidUserName(s string) bool { return userName.MatchString(s) }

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
	// ProvisionURL is the address of happiest-provision (ADR-0019), for example
	// http://happiest-provision.happiest-next-portal.svc.cluster.local/provision. Empty: no provisioning; only the
	// users of the list have a daemon.
	ProvisionURL string
	Log          *slog.Logger
}

type userView struct {
	User    string
	Known   bool
	Pairing *Pairing
	Err     string
	// Making: the provisioner made (or makes) the daemon, and it does not answer yet.
	Making bool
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
		provisioned := false
		if isUser && p.ProvisionURL != "" && !slices.Contains(p.Users, c.Username) {
			provisioned = p.provision(r.Context(), tok, c.Username)
		}
		var v userView
		if provisioned {
			v = p.view2(r.Context(), c.Username)
		} else {
			v = p.view(r.Context(), c.Username, true)
		}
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

// provision asks happiest-provision to make the parts of the user of the token (it checks the token itself). True
// when the user has (or now gets) a daemon.
func (p *Portal) provision(ctx context.Context, token, user string) bool {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, p.ProvisionURL, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	// Not p.HTTP: its timeout is for the short answers of the daemons; the provisioner applies some objects.
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		p.Log.Warn("provision", "user", user, "err", err)
		return false
	}
	defer resp.Body.Close()
	var out struct {
		State string `json:"state"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&out) != nil {
		p.Log.Warn("provision", "user", user, "status", resp.StatusCode)
		return false
	}
	p.Log.Info("provision", "user", user, "state", out.State)
	return true
}

// view asks the daemon of a user. Links only when withLinks (the own daemon) and only with the expected schemes.
func (p *Portal) view(ctx context.Context, user string, withLinks bool) userView {
	v := userView{User: user, Known: slices.Contains(p.Users, user)}
	if !v.Known {
		return v
	}
	return p.ask(ctx, v, withLinks)
}

// view2 asks the daemon of a provisioned user. While the daemon does not answer, the page says that it is made.
func (p *Portal) view2(ctx context.Context, user string) userView {
	v := p.ask(ctx, userView{User: user, Known: true}, true)
	if v.Err != "" {
		v.Err, v.Making = "", true
	}
	return v
}

func (p *Portal) ask(ctx context.Context, v userView, withLinks bool) userView {
	user := v.User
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
{{else if .Making}}<p>Your daemon is being made. Reload this page in a minute.</p>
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
<p>In the Happier app, save your Claude setup token (from <code>claude setup-token</code>) as a saved secret with the name <code>HAPPIEST_CLAUDE_TOKEN</code>,
and your git tokens with the names <code>HAPPIEST_GIT_TOKEN_&lt;HOST&gt;</code>. Your daemon then makes the backend <b>happiest</b> and binds these secrets
(within five minutes). If the backend does not appear, add it yourself: the custom ACP backend <b>happiest</b>, command <code>/bin/happiest-launch</code>,
session resume on, and each of these variables = the saved secret of the same name.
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
