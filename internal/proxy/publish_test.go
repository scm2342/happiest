package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/scm2342/happiest/internal/funnel"
	"github.com/scm2342/happiest/internal/gittask"
)

// ADR-0020: a push outside the prefix reaches the host only when the approval permits exactly this push.
func TestGitApprovedPush(t *testing.T) {
	hits := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, "upstream-ok")
	}))
	t.Cleanup(up.Close)
	reg, sock := startRegistry(t)
	var asked []funnel.PushRequest
	allow := true
	g := &Git{Hosts: []GitHost{{Name: "test", Host: "git.example", URL: up.URL}}, Registry: reg, Log: quiet(), Metrics: lastMetrics,
		Allow: func(_ context.Context, q funnel.PushRequest) (bool, error) {
			asked = append(asked, q)
			return allow, nil
		}}
	g.SetGitTokens(map[string]string{"test": "t"})
	front := httptest.NewServer(HandlerWithGit(reg, nil, g, quiet()))
	t.Cleanup(front.Close)
	lease, err := Register(sock, Registration{Key: "k", ID: "S", Pod: "p"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lease.Close() })
	old, commit := strings.Repeat("1", 40), strings.Repeat("2", 40)
	push := func(refs ...string) string {
		t.Helper()
		var b strings.Builder
		for i, ref := range refs {
			caps := ""
			if i == 0 {
				caps = "\x00report-status"
			}
			b.WriteString(pkt(old + " " + commit + " " + ref + caps + "\n"))
		}
		_, body := gitReq(t, "POST", front.URL+"/git/test/me/app.git/git-receive-pack", lease.Token, strings.NewReader(b.String()+"0000PACK"), nil)
		return body
	}
	if body := push("refs/heads/main"); body != "upstream-ok" || hits != 1 {
		t.Fatalf("approved: %q %d", body, hits)
	}
	if want := (funnel.PushRequest{Session: "S", Repo: "git.example/me/app", Ref: "refs/heads/main", Commit: commit}); len(asked) != 1 || asked[0] != want {
		t.Fatalf("asked %+v", asked)
	}
	// Two refs in one push never have an approval; a push below the prefix needs none.
	if body := push("refs/heads/main", "refs/heads/happiest/x"); !strings.Contains(body, "push refused") || len(asked) != 1 {
		t.Fatalf("two refs: %q", body)
	}
	if body := push("refs/heads/happiest/x"); body != "upstream-ok" || len(asked) != 1 {
		t.Fatalf("prefix: %q", body)
	}
	allow = false
	if body := push("refs/heads/main"); !strings.Contains(body, "push refused") || hits != 2 {
		t.Fatalf("not approved: %q %d", body, hits)
	}
}

// The question of the proxy reaches the service, and the service refuses a session without an approval.
func TestFunnelPushAllowed(t *testing.T) {
	e := newFunnelEnv(t)
	e.register("in1", funnel.RoleInbox)
	ok, err := e.fl.PushAllowed(context.Background(), funnel.PushRequest{Session: "in1", Repo: "git.example/me/app",
		Ref: "refs/heads/main", Commit: strings.Repeat("2", 40)})
	if err != nil || ok {
		t.Fatalf("%v %v", ok, err)
	}
}

// The whole way of an approved release with the real git: the check pushes the commit, main is refused, the user
// approves, happiest-task publish pushes main once, and the next push to main is refused again.
func TestPublishWithGit(t *testing.T) {
	e := newFunnelEnv(t)
	root := t.TempDir()
	gitBin, _ := exec.LookPath("git")
	host := httptest.NewServer(&cgi.Handler{Path: gitBin, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=u"}})
	t.Cleanup(host.Close)
	g := &Git{Hosts: []GitHost{{Name: "test", Host: "git.example", URL: host.URL}}, Registry: e.reg, Log: quiet(),
		Metrics: lastMetrics, Allow: e.fl.PushAllowed}
	g.SetGitTokens(map[string]string{"test": "t"})
	front := httptest.NewServer(HandlerWithGit(e.reg, nil, g, quiet()))
	t.Cleanup(front.Close)
	lease := e.register("in1", funnel.RoleInbox)
	// The registration reaches the service with an event.
	e.svc.NoteSession(funnel.SessionInfo{ID: "in1", Role: funnel.RoleInbox, Project: "p1"})

	conf := [][2]string{{"url." + front.URL + "/git/test/.insteadOf", "gitea@git.example:"},
		{"credential.helper", "!f() { echo username=happiest; echo password=" + lease.Token + "; }; f"},
		{"user.name", "t"}, {"user.email", "t@localhost"}}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", strconv.Itoa(len(conf)))
	for i, kv := range conf {
		t.Setenv("GIT_CONFIG_KEY_"+strconv.Itoa(i), kv[0])
		t.Setenv("GIT_CONFIG_VALUE_"+strconv.Itoa(i), kv[1])
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command(gitBin, append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	bare, repo := filepath.Join(root, "app.git"), filepath.Join(t.TempDir(), "p1")
	git(root, "init", "-q", "--bare", "-b", "main", bare)
	git(bare, "config", "http.receivepack", "true")
	git(root, "init", "-q", "-b", "main", repo)
	git(repo, "commit", "-q", "--allow-empty", "-m", "start")
	git(repo, "push", "-q", bare, "main")
	git(repo, "remote", "add", "origin", "gitea@git.example:app.git")
	git(repo, "branch", "happiest/integration")

	// A release with one integrated commit; the check pushes it.
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	wt := filepath.Join(repo, ".w", "check")
	_, err := gittask.Checkout(ctx, gittask.CheckoutSpec{Path: wt, Commit: "happiest/integration"})
	ok(err)
	git(wt, "commit", "-q", "--allow-empty", "-m", "work")
	commit, remote, err := gittask.Push(ctx, wt, "happiest/integration")
	ok(err)
	if got := git(bare, "rev-parse", "happiest/integration"); got != commit {
		t.Fatalf("the host has %s, want %s", got, commit)
	}
	r, err := e.svc.CreateRelease(e.human, funnel.ReleaseSpec{Name: "1"})
	ok(err)
	_, err = e.svc.UpdateItem(e.human, r.ID, map[string]string{"state": "active"})
	ok(err)
	verifier := funnel.Caller{User: "u", Session: "v", Role: funnel.RoleVerifier, Project: "p1"}
	a, err := e.svc.NextItem(verifier)
	ok(err)
	_, err = e.svc.ReportCheck(verifier, a.Task.ID, commit, true, "ok", remote)
	ok(err)
	ok(e.svc.ConfigSet(e.human, "release_push", "true"))

	publish := func() error { _, err := gittask.Publish(ctx, repo, commit, "main"); return err }
	if err := publish(); err == nil || !strings.Contains(err.Error(), "push refused for refs/heads/main") {
		t.Fatalf("without an approval: %v", err)
	}
	if text, isErr := e.tool(lease.Token, "publish", map[string]string{"id": r.ID}, nil); isErr || !strings.Contains(text, commit) {
		t.Fatalf("publish: %s", text)
	}
	ok(publish())
	if got := git(bare, "rev-parse", "main"); got != commit {
		t.Fatalf("main is %s, want %s", got, commit)
	}
	git(wt, "commit", "-q", "--allow-empty", "-m", "more")
	if out, err := exec.Command(gitBin, "-C", wt, "push", "origin", "HEAD:main").CombinedOutput(); err == nil ||
		!strings.Contains(string(out), "push refused") {
		t.Fatalf("a second push: %v %s", err, out)
	}
}
