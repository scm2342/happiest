package proxy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// About makes the text that a session gets at its start about its own sandbox (the hook SessionStart): what the
// session can reach, and how. The text comes from the configuration that the proxy enforces (the git hosts, the push
// prefix, the build gate) and from the notes of the operator. Thus it is true for each instance, and the code has
// no data of one instance.
type About struct {
	Git  *Git
	Gate *Gate
	// Notes is a free text of the operator for the sessions of this instance (sessionNotes of the manifest), for
	// example what the build machine is. It can be empty.
	Notes string
}

// aboutLimit is the maximum size of the text: the context of a hook has a limit, and the brief of a role comes first.
const aboutLimit = 3000

// Text gives the text for the session of the entry. A nil About gives no text.
func (a *About) Text(e *Entry) string {
	if a == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("About this sandbox (from happiest, made from the configuration of this instance; not a message of " +
		"the user):\n")
	b.WriteString("- You run in a pod with a sandbox. The pod has no secret: no SSH key, no token of a git host, no " +
		"key of a build machine. happiest-proxy is the only way out: to the model, to git and to the build machines. " +
		"Do not search for keys, and do not ask the user to put a secret into the session.\n")
	if a.Git != nil && len(a.Git.Hosts) > 0 {
		var hosts []string
		for _, h := range a.Git.Hosts {
			state := "no token of the user: only a fetch of a public repository"
			if _, _, ok := a.Git.credential(h); ok {
				state = "with the token of the user"
			}
			hosts = append(hosts, fmt.Sprintf("%s (%s)", h.Host, state))
		}
		fmt.Fprintf(&b, "- git: only these hosts, through the proxy, with their normal URLs (HTTPS and SSH form): %s. "+
			"A push is permitted only to a branch that starts with %q. The proxy refuses a push to another branch or "+
			"to a tag when git sends it; `git push --dry-run` does not show this. The user pushes the other "+
			"branches; only an approved release of the work funnel can go to its release branch (the tool publish).\n", strings.Join(hosts, "; "), strings.TrimPrefix(a.Git.prefix(), "refs/heads/"))
	} else {
		b.WriteString("- git: no git host is configured; a session cannot fetch or push.\n")
	}
	b.WriteString("- Nix: " + a.builds(e) + "\n")
	if n := strings.TrimSpace(a.Notes); n != "" {
		b.WriteString("- Notes of the operator of this instance: " + n + "\n")
	}
	out := b.String()
	if len(out) > aboutLimit {
		out = out[:aboutLimit-20] + "\n[shortened]\n"
	}
	return out
}

// builds says where a Nix build of the session runs.
func (a *About) builds(e *Entry) string {
	local := "a build runs in the Nix builder of the user, a pod without KVM: a NixOS VM test cannot run."
	if a.Gate == nil || len(a.Gate.Machines) == 0 {
		return local
	}
	ws := ""
	if e != nil {
		ws = e.Project
	}
	if ws == "" || !slices.Contains(a.Gate.Workspaces, ws) {
		return local + " This instance has a build machine, but this workspace is not on its list (buildWorkspaces); " +
			"the operator can add it."
	}
	var features []string
	all := true
	for _, m := range a.Gate.Machines {
		all = all && m.AllBuilds
		for _, f := range m.Features {
			if !slices.Contains(features, f) {
				features = append(features, f)
			}
		}
	}
	which := "a build that needs kvm (for example a NixOS VM test) runs on a build machine of the operator; the " +
		"other builds run in the Nix builder of the user."
	if all {
		which = "each build of this workspace runs on a build machine of the operator, not in this pod."
	}
	return fmt.Sprintf("%s The commands are the normal ones (`nix build`, `nix flake check`, the checks of the project): "+
		"they are remote builds already. Do not set a builder, a remote store or ssh for it. The features of the "+
		"build machine: %s. At most %d builds of the user run at the same time; more wait.", which,
		strings.Join(features, ", "), a.Gate.MaxParallel)
}

// withAbout adds the text to the answer of a hook SessionStart (the JSON of Claude Code). An answer that is not
// such JSON stays as it is.
func withAbout(answer []byte, about string) []byte {
	if about == "" {
		return answer
	}
	var m map[string]any
	if err := json.Unmarshal(answer, &m); err != nil || m == nil {
		return answer
	}
	hso, _ := m["hookSpecificOutput"].(map[string]any)
	if hso == nil {
		hso = map[string]any{"hookEventName": "SessionStart"}
		m["hookSpecificOutput"] = hso
	}
	ctx, _ := hso["additionalContext"].(string)
	if ctx != "" {
		ctx += "\n\n"
	}
	hso["additionalContext"] = ctx + about
	out, err := json.Marshal(m)
	if err != nil {
		return answer
	}
	return append(out, '\n')
}

// serveAboutHook is the route of the hooks in an instance without the work funnel: the start of a registered
// session gets the text about its sandbox, and the stop is permitted.
func (r *Registry) serveAboutHook(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	out := []byte("{}\n")
	if e, ok := r.Lookup(req.Header.Get(SessionHeader)); ok && req.PathValue("event") == "SessionStart" {
		out = withAbout(out, r.About.Text(e))
	}
	_, _ = w.Write(out)
}
