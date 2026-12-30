package gittask

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const integ = "happiest/integration"

// withRemote gives the repository a bare remote origin, and a second clone: the laptop of the user.
func withRemote(t *testing.T) (r *repo, laptop string) {
	t.Helper()
	r = newRepo(t)
	bare := filepath.Join(t.TempDir(), "o.git")
	laptop = filepath.Join(t.TempDir(), "laptop")
	r.git("", "init", "-q", "--bare", "-b", "main", bare)
	r.git("", "remote", "add", "origin", bare)
	r.git("", "push", "-q", "origin", "main")
	r.git("", "fetch", "-q", "origin")
	r.git("", "clone", "-q", bare, laptop)
	return r, laptop
}

func (r *repo) remoteHead(branch string) string {
	return strings.Split(r.git("", "ls-remote", "origin", "refs/heads/"+branch)+"\t", "\t")[0]
}

func (r *repo) task(id string) string {
	r.t.Helper()
	st, err := Worktree(context.Background(), WorktreeSpec{Path: r.wt(id), Branch: "happiest/" + id, Base: integ, From: "main"})
	if err != nil {
		r.t.Fatal(err)
	}
	return st
}

func (r *repo) integrate(id string) string {
	r.t.Helper()
	c, err := Integrate(context.Background(), IntegrateSpec{Path: r.wt("_integration"), Target: integ, From: "main",
		Commit: r.git(r.wt(id), "rev-parse", "HEAD"), Message: id, Method: "rebase"})
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

// Question 104: the target branch and the commit of a check are on the remote.
func TestPushTarget(t *testing.T) {
	r, _ := withRemote(t)
	ctx := context.Background()
	r.task("T-1")
	r.commit(r.wt("T-1"), "a", "a\n", "a")
	first := r.integrate("T-1")
	if st := PushTarget(ctx, r.wt("_integration"), integ); !strings.HasPrefix(st, "pushed "+integ) {
		t.Fatal(st)
	}
	if got := r.remoteHead(integ); got != first {
		t.Fatalf("remote %s, want %s", got, first)
	}
	r.task("T-2")
	r.commit(r.wt("T-2"), "b", "b\n", "b")
	r.integrate("T-2")
	PushTarget(ctx, r.wt("_integration"), integ)
	// The check of the older commit: the remote has it in its history already.
	if _, err := Checkout(ctx, CheckoutSpec{Path: r.wt("T-3"), Commit: first}); err != nil {
		t.Fatal(err)
	}
	c, remote, err := Push(ctx, r.wt("T-3"), integ)
	if err != nil || c != first || remote == "" || remote == NoRemote {
		t.Fatalf("%s %s %v", c, remote, err)
	}
	// A remote that does not answer: an error for the check, a note for the integration.
	r.git("", "remote", "set-url", "origin", "/no/such/repository")
	if _, _, err := Push(ctx, r.wt("T-3"), integ); err == nil {
		t.Fatal("a failed push is no error")
	}
	if st := PushTarget(ctx, r.wt("_integration"), integ); !strings.HasPrefix(st, "not pushed") {
		t.Fatal(st)
	}
	r.git("", "remote", "remove", "origin")
	if _, remote, err := Push(ctx, r.wt("T-3"), integ); err != nil || remote != NoRemote {
		t.Fatalf("no remote: %q %v", remote, err)
	}
	if RemoteBranch("main") != "happiest/main" || RemoteBranch(integ) != integ {
		t.Error("RemoteBranch")
	}
}

// Question 107: the commits that the user pushed to main come into the target branch before new work.
func TestSyncFromTheReleaseBranch(t *testing.T) {
	r, laptop := withRemote(t)
	r.task("T-1")
	r.commit(r.wt("T-1"), "a", "a\n", "a")
	r.integrate("T-1")
	user := r.commit(laptop, "user", "u\n", "user")
	r.git(laptop, "push", "-q", "origin", "main")
	if st := r.task("T-2"); !strings.Contains(st, "has the new commits of origin/main") {
		t.Fatal(st)
	}
	r.git(r.wt("T-2"), "merge-base", "--is-ancestor", user, "HEAD")
	if got := r.git(r.wt("T-2"), "show", "HEAD:a"); got != "a" {
		t.Fatal(got)
	}

	// A conflict: the target stays, the session merges in its task, and the integration keeps the merge.
	r.commit(laptop, "a", "user\n", "conflict")
	r.git(laptop, "push", "-q", "origin", "main")
	before := r.git("", "rev-parse", integ)
	if st := r.task("T-3"); !strings.Contains(st, "conflict with "+integ+" in a.") || !strings.Contains(st, "git merge origin/main") {
		t.Fatal(st)
	}
	if r.git("", "rev-parse", integ) != before {
		t.Fatal("the target moved")
	}
	if err := exec.Command("git", "-C", r.wt("T-3"), "merge", "-q", "origin/main").Run(); err == nil {
		t.Fatal("no conflict")
	}
	r.commit(r.wt("T-3"), "a", "both\n", "merge")
	r.integrate("T-3")
	r.git("", "merge-base", "--is-ancestor", "origin/main", integ)
	if st := r.task("T-4"); strings.Contains(st, "conflict") {
		t.Fatal(st)
	}
	// A remote that does not answer does not stop the work.
	r.git("", "remote", "set-url", "origin", "/no/such/repository")
	if st := r.task("T-5"); !strings.Contains(st, "fetch of origin failed") {
		t.Fatal(st)
	}
}

// A new clone continues the target branch of the remote.
func TestSyncStartsAtTheRemoteTarget(t *testing.T) {
	r, laptop := withRemote(t)
	r.git(laptop, "checkout", "-q", "-b", integ)
	c := r.commit(laptop, "x", "x\n", "x")
	r.git(laptop, "push", "-q", "origin", integ)
	r.task("T-1")
	if got := r.git("", "rev-parse", integ); got != c {
		t.Fatalf("%s, want %s", got, c)
	}
}

// Question 109: the release goes onto main only as a fast-forward.
func TestPublish(t *testing.T) {
	r, laptop := withRemote(t)
	ctx := context.Background()
	r.task("T-1")
	r.commit(r.wt("T-1"), "a", "a\n", "a")
	c := r.integrate("T-1")
	if _, err := Publish(ctx, r.dir, c, "main"); err != nil {
		t.Fatal(err)
	}
	if got := r.remoteHead("main"); got != c {
		t.Fatalf("main %s, want %s", got, c)
	}
	if st, err := Publish(ctx, r.dir, c, "main"); err != nil || !strings.Contains(st, "already") {
		t.Fatalf("%q %v", st, err)
	}
	r.task("T-2")
	r.commit(r.wt("T-2"), "b", "b\n", "b")
	next := r.integrate("T-2")
	r.git(laptop, "pull", "-q")
	user := r.commit(laptop, "user", "u\n", "user")
	r.git(laptop, "push", "-q", "origin", "main")
	if _, err := Publish(ctx, r.dir, next, "main"); err == nil || !strings.Contains(err.Error(), "nothing was pushed") {
		t.Fatalf("main has other commits: %v", err)
	}
	if got := r.remoteHead("main"); got != user {
		t.Fatal("the commit of the user is lost")
	}
	if _, err := Publish(ctx, r.dir, next, "nope"); err == nil {
		t.Fatal("a missing branch")
	}
}
