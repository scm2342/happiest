package funnel

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/scm2342/happiest/internal/gittask"
)

// The push of an approved release onto its release branch (ADR-0020, question 109). The user approves it in the inbox
// session. The service then gives a grant: one push of exactly the commit of the release, to exactly its release branch
// in the repository of the project, from the session that asked. happiest-proxy asks PushAllowed for each push outside
// its push prefix. Only the user can turn this on for a project, in the terminal (release_push).

// GrantTTL is the time in which a grant is valid.
const GrantTTL = 15 * time.Minute

// PushGrant is the permission for one push.
type PushGrant struct {
	Session string    `json:"session"`
	Commit  string    `json:"commit"`
	Branch  string    `json:"branch"`
	Until   time.Time `json:"until"`
}

// Published is the answer of the tool publish.
type Published struct {
	Command string `json:"command"`
	Note    string `json:"note"`
}

var fullCommitRe = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// Publish is the tool publish: it records the approval of the user and gives the command for the push.
func (s *Service) Publish(c Caller, id string) (Published, error) {
	var out Published
	err := s.do(c, OpPublish, func(t *tx) error {
		if !t.cfg().ReleasePush {
			return refused("the project does not permit a push of a release from a session. The user can permit it in "+
				"the terminal of the machine: happiest-funnel --project %s config set release_push true", t.cfg().Project)
		}
		if task, ok := t.st.tasks[id]; ok && task.Kind == KindRelease {
			id = task.Release
		}
		r, ok := t.st.releases[id]
		if !ok {
			return fmt.Errorf("no release %s", id)
		}
		commit := releaseCommit(r)
		switch {
		case r.State != RelComplete:
			return refused("%s is %s, not complete", r.ID, r.State)
		case RepoKey(r.Remote) == "":
			return refused("%s has no known remote repository: the user pushes it", r.ID)
		case !fullCommitRe.MatchString(commit):
			return refused("the commit %q of %s is not a full commit hash: the user pushes it", commit, r.ID)
		}
		r.Grant = &PushGrant{Session: c.Session, Commit: commit, Branch: r.ReleaseBranch, Until: t.now.Add(GrantTTL)}
		out.Command = "happiest-task publish " + shellQuote(WorkspacesRoot+"/"+t.cfg().Project) + " " + commit + " " +
			shellQuote(r.ReleaseBranch)
		out.Note = fmt.Sprintf("Run the command as it is, one time, in the next %d minutes. After the push, call "+
			"complete for %s with the result \"pushed %s to %s\". If the push fails, tell the user the reason; a new "+
			"try needs a new call of publish.", int(GrantTTL.Minutes()), r.ReleaseTask, commit, r.ReleaseBranch)
		return t.save(r)
	})
	return out, err
}

// PushRequest is a push of one ref that the push filter of happiest-proxy does not permit by itself.
type PushRequest struct {
	Session string `json:"session"`
	Repo    string `json:"repo"` // RepoKey of the repository
	Ref     string `json:"ref"`
	Commit  string `json:"commit"`
}

// PushAllowed says if a grant permits the push, and uses the grant up.
func (s *Service) PushAllowed(q PushRequest) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	si, ok := s.info[q.Session]
	if !ok || si.Role != RoleInbox || q.Session == "" || q.Repo == "" {
		return false, nil
	}
	st, err := s.open(si.Project)
	if err != nil {
		return false, err
	}
	if !st.cfg.ReleasePush {
		return false, nil
	}
	for _, id := range sortedKeys(st.releases) {
		r := st.releases[id]
		g := r.Grant
		if g == nil || g.Session != q.Session || g.Commit != q.Commit || q.Ref != "refs/heads/"+g.Branch ||
			r.State != RelComplete || releaseCommit(r) != g.Commit || r.ReleaseBranch != g.Branch ||
			RepoKey(r.Remote) != q.Repo || !s.now().Before(g.Until) {
			continue
		}
		r.Grant = nil
		if err := st.put(r); err != nil {
			_ = st.rollback()
			return false, err
		}
		if err := st.commit("push_allowed", []string{r.ID}, Caller{Session: si.ID, Role: si.Role, Project: si.Project}); err != nil {
			_ = st.rollback()
			return false, err
		}
		s.bump()
		return true, nil
	}
	return false, nil
}

// RepoKey gives host/path of the URL of a git repository, the same for the HTTPS form and the SSH forms: without the
// user, the port and the end .git. "" for another text.
func RepoKey(remote string) string {
	host, path := "", ""
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil || !slices.Contains([]string{"https", "http", "ssh"}, u.Scheme) {
			return ""
		}
		host, path = u.Hostname(), u.Path
	} else if h, p, ok := strings.Cut(remote, ":"); ok && !strings.Contains(h, "/") {
		host, path = h[strings.LastIndex(h, "@")+1:], p
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if host == "" || path == "" {
		return ""
	}
	return strings.ToLower(host) + "/" + path
}

// releaseText is the body of the release task: where the commit is, and the exact commands for the user.
func releaseText(r *Release, project string) string {
	commit := releaseCommit(r)
	var b strings.Builder
	fmt.Fprintf(&b, "# Release %s\n\nCommit: %s (target branch %s)\nRelease branch: %s\n\n", r.Name, commit, r.Target,
		r.ReleaseBranch)
	if r.Remote == "" || r.Remote == gittask.NoRemote {
		fmt.Fprintf(&b, "The repository has no remote: the commit is only in the workspace %s/%s.\n", WorkspacesRoot, project)
		return b.String()
	}
	br := shellQuote(r.ReleaseBranch)
	fmt.Fprintf(&b, "The commit is on the remote %s, in the branch %s. In a clone on your machine:\n\n"+
		"    git fetch origin\n    git checkout %s && git pull --ff-only\n    git merge --ff-only %s\n"+
		"    # run your own check here\n    git push origin %s\n", r.Remote, gittask.RemoteBranch(r.Target), br, commit, br)
	return b.String()
}
