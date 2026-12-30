package funnel

import (
	"strings"
	"testing"
	"time"
)

const (
	relCommit = "0d0acadb16f8cc4c658aa848c85cbbdd9f892ce9"
	relRemote = "gitea@git.example:me/app.git"
)

// completeRelease makes a release, integrates one task and passes the check on commit.
func (e *env) completeRelease(name, commit, remote string) Release {
	e.t.Helper()
	r, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: name})
	e.ok(err)
	_, err = e.s.UpdateItem(e.human, r.ID, map[string]string{"state": "active"})
	e.ok(err)
	e.ready(TaskSpec{Title: "work of " + name, Release: r.ID})
	v, id := e.toApproved("i"+name, "v"+name)
	_, err = e.s.Integrated(v, id, commit)
	e.ok(err)
	cv := e.caller(RoleVerifier, "c"+name)
	a, err := e.s.NextItem(cv)
	e.ok(err)
	if a == nil || a.Push != "happiest-task push "+a.Worktree+" happiest/integration" {
		e.t.Fatalf("the check has no command push: %+v", a)
	}
	// Question 104: a passed check needs the remote of the commit.
	_, err = e.s.ReportCheck(cv, a.Task.ID, commit, true, "ok", "")
	e.refused(err)
	_, err = e.s.ReportCheck(cv, a.Task.ID, commit, true, "ok", remote)
	e.ok(err)
	rel := e.release(r.ID)
	if rel.State != RelComplete || rel.Remote != remote {
		e.t.Fatalf("%+v", rel)
	}
	return rel
}

func TestReleaseTaskHasTheCommands(t *testing.T) {
	e := setup(t)
	body := e.task(e.completeRelease("1", relCommit, relRemote).ReleaseTask).Body
	for _, want := range []string{relRemote, "in the branch happiest/integration", "git merge --ff-only " + relCommit, "git push origin main"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
	if b := e.task(e.completeRelease("2", relCommit, "none").ReleaseTask).Body; !strings.Contains(b, "only in the workspace") {
		t.Error(b)
	}
}

// Question 108: a complete release that waits for the user holds back neither the next release nor the backlog.
func TestCompleteReleaseDoesNotBlock(t *testing.T) {
	e := setup(t)
	first := e.completeRelease("1", relCommit, "none")
	backlog := e.ready(TaskSpec{Title: "backlog"})
	i := e.caller(RoleImplementer, "i9")
	a, err := e.s.NextItem(i)
	e.ok(err)
	if a == nil || a.Task.ID != backlog {
		t.Fatalf("%+v", a)
	}
	second, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "2"})
	e.ok(err)
	_, err = e.s.UpdateItem(e.human, second.ID, map[string]string{"state": "active"})
	e.ok(err)
	third, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "3"})
	e.ok(err)
	_, err = e.s.UpdateItem(e.human, third.ID, map[string]string{"state": "active"})
	e.refused(err)
	if e.release(first.ID).State != RelComplete {
		t.Fatal("the first release changed")
	}
	e.ok(e.s.Complete(e.human, first.ReleaseTask, "v1"))
}

// Question 109, ADR-0020: one push of exactly the approved release.
func TestPublishGrant(t *testing.T) {
	e := setup(t)
	r := e.completeRelease("1", relCommit, relRemote)
	in := e.caller(RoleInbox, "in1")
	e.s.NoteSession(SessionInfo{ID: "in1", Role: RoleInbox, Project: "p"})
	e.s.NoteSession(SessionInfo{ID: "in2", Role: RoleInbox, Project: "p"})
	q := PushRequest{Session: "in1", Repo: "git.example/me/app", Ref: "refs/heads/main", Commit: relCommit}
	allowed := func(q PushRequest) bool {
		t.Helper()
		ok, err := e.s.PushAllowed(q)
		e.ok(err)
		return ok
	}
	_, err := e.s.Publish(in, r.ID)
	e.refused(err) // off by default
	if _, err := e.s.Dispatch(in, OpConfigSet, []byte(`{"key":"release_push","value":"true"}`)); err == nil {
		t.Fatal("a session turned release_push on")
	}
	e.ok(e.s.ConfigSet(e.human, "release_push", "true"))
	if allowed(q) {
		t.Fatal("a push without an approval")
	}
	_, err = e.s.Publish(e.caller(RoleVerifier, "v"), r.ID)
	e.refused(err)
	p, err := e.s.Publish(in, r.ReleaseTask)
	e.ok(err)
	if p.Command != "happiest-task publish /workspaces/p "+relCommit+" main" {
		t.Fatal(p.Command)
	}
	for name, change := range map[string]func(*PushRequest){
		"session": func(q *PushRequest) { q.Session = "in2" },
		"repo":    func(q *PushRequest) { q.Repo = "git.example/me/other" },
		"branch":  func(q *PushRequest) { q.Ref = "refs/heads/prod" },
		"tag":     func(q *PushRequest) { q.Ref = "refs/tags/main" },
		"commit":  func(q *PushRequest) { q.Commit = strings.Repeat("a", 40) },
		"delete":  func(q *PushRequest) { q.Commit = strings.Repeat("0", 40) },
	} {
		bad := q
		change(&bad)
		if allowed(bad) {
			t.Errorf("a push with another %s was permitted", name)
		}
	}
	if !allowed(q) {
		t.Fatal("the approved push is refused")
	}
	if allowed(q) {
		t.Fatal("a second push with one approval")
	}
	// The approval ends with its time, and when the release is active again.
	_, err = e.s.Publish(in, r.ID)
	e.ok(err)
	e.clk.advance(GrantTTL + time.Second)
	if allowed(q) {
		t.Fatal("an old approval")
	}
	_, err = e.s.Publish(in, r.ID)
	e.ok(err)
	e.ready(TaskSpec{Title: "late", Release: r.ID})
	if allowed(q) || e.release(r.ID).Grant != nil {
		t.Fatal("an approval of a release that is active again")
	}
}

func TestRepoKey(t *testing.T) {
	for in, want := range map[string]string{
		"gitea@git.example:me/app.git":            "git.example/me/app",
		"https://Git.example/me/app.git":          "git.example/me/app",
		"https://u:p@git.example/me/app/":         "git.example/me/app",
		"ssh://gitea@git.example:2222/me/app.git": "git.example/me/app",
		"none": "", "": "", "/srv/git/app.git": "", "https://git.example/": "",
	} {
		if got := RepoKey(in); got != want {
			t.Errorf("RepoKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// The inbox pushes happiest/ branches when the user asks (question 105), and offers the push of a release only when the
// project permits it.
func TestInboxBriefPush(t *testing.T) {
	e := setup(t)
	in := e.caller(RoleInbox, "in1")
	b, err := e.s.HookStart(in)
	e.ok(err)
	if !strings.Contains(b, "git push origin <branch>") || strings.Contains(b, "call publish") {
		t.Fatal(b)
	}
	e.ok(e.s.ConfigSet(e.human, "release_push", "true"))
	b, err = e.s.HookStart(in)
	e.ok(err)
	if !strings.Contains(b, "call publish") || strings.Contains(b, "[shortened]") {
		t.Fatal(b)
	}
}
