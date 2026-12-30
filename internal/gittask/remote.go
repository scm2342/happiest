package gittask

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The remote of the repository (plan 06, "Code"; questions 104, 107 and 109). All steps go to the remote origin. A
// repository without origin has no remote: each step then does nothing, and the work stays in the workspace.

// PushPrefix is the prefix of the branches that a session can push (the push filter of happiest-proxy, question 37).
const PushPrefix = "happiest/"

// NoRemote is the answer of Push for a repository without a remote.
const NoRemote = "none"

// remoteTimeout limits one fetch or push: the work continues without the remote.
const remoteTimeout = 3 * time.Minute

// RemoteBranch is the branch on the remote for a target branch: the same name, below PushPrefix.
func RemoteBranch(target string) string {
	if strings.HasPrefix(target, PushPrefix) {
		return target
	}
	return PushPrefix + target
}

// remoteURL gives the URL of origin as the user wrote it (without the rewrite to happiest-proxy and without a
// credential), or "" when there is no origin.
func remoteURL(ctx context.Context, repo string) string {
	u, err := git(ctx, repo, "config", "--get", "remote.origin.url")
	if err != nil {
		return ""
	}
	if p, err := url.Parse(u); err == nil && p.User != nil && strings.HasPrefix(p.Scheme, "http") {
		p.User = nil
		return p.String()
	}
	return u
}

func fetch(ctx context.Context, repo string) error {
	ctx, cancel := context.WithTimeout(ctx, remoteTimeout)
	defer cancel()
	_, err := git(ctx, repo, "fetch", "-q", "origin")
	return err
}

func isAncestor(ctx context.Context, repo, a, b string) bool {
	_, err := git(ctx, repo, "merge-base", "--is-ancestor", a, b)
	return err == nil
}

func commitOf(ctx context.Context, repo, ref string) string {
	c, err := git(ctx, repo, "rev-parse", "--verify", "-q", ref+"^{commit}")
	if err != nil {
		return ""
	}
	return c
}

// sync brings the base branch up to date before new work: it fetches origin, starts a missing base branch at its
// copy on the remote or at the release branch from, and puts new commits of origin/from into the base branch. The
// result is a status for the session. A remote that does not answer and a conflict do not stop the work; the status
// says what to do.
func sync(ctx context.Context, repo, base, from string) (string, error) {
	var st strings.Builder
	if remoteURL(ctx, repo) != "" {
		if err := fetch(ctx, repo); err != nil {
			fmt.Fprintf(&st, "note: the fetch of origin failed, the work starts from the local branches: %v\n", err)
		}
	}
	// The newest state of the release branch: origin, except when the local branch has more.
	upstream := from
	if o := "refs/remotes/origin/" + from; from != "" && commitOf(ctx, repo, o) != "" &&
		(!branchExists(ctx, repo, from) || !isAncestor(ctx, repo, o, "refs/heads/"+from)) {
		upstream = "origin/" + from
	}
	if !branchExists(ctx, repo, base) {
		start := upstream
		if commitOf(ctx, repo, "refs/remotes/origin/"+base) != "" {
			start = "origin/" + base
		}
		note, err := ensureBranch(ctx, repo, base, start)
		if err != nil {
			return "", err
		}
		st.WriteString(note)
	}
	// Only a branch of happiest gets the commits of the release branch: another base is a choice of the task.
	if !strings.HasPrefix(base, PushPrefix) || !strings.HasPrefix(upstream, "origin/") {
		return st.String(), nil
	}
	old := commitOf(ctx, repo, "refs/heads/"+base)
	if old == "" || isAncestor(ctx, repo, upstream, old) {
		return st.String(), nil
	}
	if at, err := checkedOutAt(ctx, repo, base); err != nil {
		return "", err
	} else if at != "" {
		fmt.Fprintf(&st, "note: %s has new commits, but %s is checked out in %s and was not changed\n", upstream, base, at)
		return st.String(), nil
	}
	next := commitOf(ctx, repo, upstream)
	if !isAncestor(ctx, repo, old, next) {
		// Both have commits: a merge commit, made without a worktree. merge-tree exits with 1 for a conflict.
		tree, err := git(ctx, repo, "merge-tree", "--write-tree", "--name-only", "--no-messages", old, next)
		if err != nil {
			_, files, _ := strings.Cut(tree, "\n")
			if files == "" {
				return "", err
			}
			fmt.Fprintf(&st, "note: %s has new commits that conflict with %s in %s. Resolve this in your task: run "+
				"`git merge %s` in the worktree, resolve the conflicts, and commit the merge.\n", upstream, base,
				strings.Join(strings.Fields(files), ", "), upstream)
			return st.String(), nil
		}
		next, err = git(ctx, repo, "commit-tree", tree, "-p", old, "-p", next, "-m",
			fmt.Sprintf("Merge %s into %s", upstream, base))
		if err != nil {
			return "", err
		}
	}
	if _, err := git(ctx, repo, "update-ref", "refs/heads/"+base, next, old); err != nil {
		fmt.Fprintf(&st, "note: %s moved at the same time; its new commits from %s come with the next task\n", base, upstream)
		return st.String(), nil
	}
	fmt.Fprintf(&st, "%s has the new commits of %s now\n", base, upstream)
	return st.String(), nil
}

// PushTarget pushes the target branch after an integration. It gives a status; a failure is a part of the status,
// because the integration is done, and the next integration and the check of the release push again.
func PushTarget(ctx context.Context, path, target string) string {
	repo, err := repoOf(ctx, path)
	if err != nil {
		return fmt.Sprintf("not pushed: %v\n", err)
	}
	remote, err := push(ctx, repo, commitOf(ctx, repo, "refs/heads/"+target), target)
	switch {
	case err != nil:
		return fmt.Sprintf("not pushed: %v\nThe integration is done all the same: call integrated. The next "+
			"integration pushes again.\n", err)
	case remote == NoRemote:
		return "not pushed: the repository has no remote origin\n"
	}
	return fmt.Sprintf("pushed %s to %s\n", RemoteBranch(target), remote)
}

// Push makes sure that the commit of the worktree path is on the remote branch of the target (the check of a
// release). It gives the commit and the URL of the remote, or NoRemote.
func Push(ctx context.Context, path, target string) (commit, remote string, err error) {
	repo, err := repoOf(ctx, path)
	if err != nil {
		return "", "", err
	}
	if !isWorktree(ctx, path) {
		return "", "", fmt.Errorf("%s is not a worktree", path)
	}
	commit = commitOf(ctx, path, "HEAD")
	remote, err = push(ctx, repo, commit, target)
	return commit, remote, err
}

func push(ctx context.Context, repo, commit, target string) (string, error) {
	remote := remoteURL(ctx, repo)
	if remote == "" {
		return NoRemote, nil
	}
	if commit == "" {
		return "", fmt.Errorf("the branch %s does not exist", target)
	}
	branch := RemoteBranch(target)
	pctx, cancel := context.WithTimeout(ctx, remoteTimeout)
	defer cancel()
	_, err := git(pctx, repo, "push", "-q", "origin", commit+":refs/heads/"+branch)
	if err == nil {
		return remote, nil
	}
	// A newer commit can be on the remote already, with this commit in its history.
	if fetch(ctx, repo) == nil && isAncestor(ctx, repo, commit, "refs/remotes/origin/"+branch) {
		return remote, nil
	}
	return "", err
}

// Publish pushes the commit of a release onto the release branch of the remote, only as a fast-forward. happiest-proxy
// permits this push once, after the user approved it (the tool publish; question 109).
func Publish(ctx context.Context, repo, commit, branch string) (string, error) {
	repo = filepath.Clean(repo)
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		return "", fmt.Errorf("no git repository in %s", repo)
	}
	remote := remoteURL(ctx, repo)
	if remote == "" {
		return "", fmt.Errorf("the repository %s has no remote origin", repo)
	}
	if err := fetch(ctx, repo); err != nil {
		return "", err
	}
	full := commitOf(ctx, repo, commit)
	if full == "" {
		return "", fmt.Errorf("the commit %s is not in %s", commit, repo)
	}
	upstream := "refs/remotes/origin/" + branch
	if commitOf(ctx, repo, upstream) == "" {
		return "", fmt.Errorf("the branch %s is not on the remote: the user makes it", branch)
	}
	if isAncestor(ctx, repo, full, upstream) {
		return fmt.Sprintf("%s has the commit %s already\n", branch, full), nil
	}
	if !isAncestor(ctx, repo, upstream, full) {
		return "", fmt.Errorf("%s on the remote has commits that the release does not have; nothing was pushed. Make a "+
			"task in this release that brings origin/%s into the target branch: the release then gets a new check",
			branch, branch)
	}
	pctx, cancel := context.WithTimeout(ctx, remoteTimeout)
	defer cancel()
	if _, err := git(pctx, repo, "push", "-q", "origin", full+":refs/heads/"+branch); err != nil {
		return "", err
	}
	return fmt.Sprintf("pushed %s to %s of %s\n", full, branch, remote), nil
}
