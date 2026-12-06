package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scm2342/happiest/internal/funnel"
)

// words splits a command line as sh does for the words that funnel.shellQuote makes (plain words and '…' with '\”).
func words(t *testing.T, line string) []string {
	t.Helper()
	var out []string
	var cur strings.Builder
	quoted, word := false, false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		switch {
		case quoted:
			if ch == '\'' {
				quoted = false
			} else {
				cur.WriteByte(ch)
			}
		case ch == '\'':
			quoted, word = true, true
		case ch == '\\' && i+1 < len(line):
			i++
			cur.WriteByte(line[i])
			word = true
		case ch == ' ':
			if word {
				out = append(out, cur.String())
				cur.Reset()
				word = false
			}
		default:
			cur.WriteByte(ch)
			word = true
		}
	}
	if quoted {
		t.Fatalf("open quote in %q", line)
	}
	if word {
		out = append(out, cur.String())
	}
	return out
}

// The two Accept lines of step F6 (plan 04) with the service, happiest-task and git: the verifier rejects a task
// with findings, and the implementer takes it again (its worktree and its commits stay); a conflict at the
// integration sends the task back, and after a rebase the integration passes. The session runs the commands of the
// answer as they are; only the root /workspaces is a temporary directory here.
func TestFlowRejectConflictIntegrate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	for k, v := range map[string]string{"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@l", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@l"} {
		t.Setenv(k, v)
	}
	ctx := context.Background()
	root := t.TempDir()
	repo := filepath.Join(root, "p")
	g := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(dir, file, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	g(repo, "init", "-q", "-b", "main")
	write(repo, "f", "0\n")
	g(repo, "add", "f")
	g(repo, "commit", "-qm", "start")

	// sh runs a command of the answer: the words as sh gives them, with the temporary root for /workspaces.
	sh := func(line string) (int, string, string) {
		t.Helper()
		w := words(t, line)
		if len(w) < 2 || w[0] != "happiest-task" {
			t.Fatalf("not a command of happiest-task: %q", line)
		}
		for i := range w {
			if p, ok := strings.CutPrefix(w[i], funnel.WorkspacesRoot+"/"); ok {
				w[i] = filepath.Join(root, p)
			}
		}
		var o, e bytes.Buffer
		code := run(ctx, w[1:], &o, &e)
		return code, o.String(), e.String()
	}
	local := func(p string) string { return filepath.Join(root, strings.TrimPrefix(p, funnel.WorkspacesRoot+"/")) }

	svc := funnel.New(t.TempDir(), nil)
	human := funnel.Caller{User: "scm", Session: "terminal", Role: funnel.RoleHuman, Project: "p"}
	if err := svc.Init(human, "p", "scm"); err != nil {
		t.Fatal(err)
	}
	task, err := svc.CreateTask(human, funnel.TaskSpec{Title: "change f", Role: funnel.RoleImplementer,
		Acceptance: []string{"f says task"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.MarkReady(human, task.ID, nil); err != nil {
		t.Fatal(err)
	}
	impl := funnel.Caller{User: "scm", Session: "i1", Role: funnel.RoleImplementer, Project: "p"}
	verifier := func(s string) funnel.Caller {
		return funnel.Caller{User: "scm", Session: s, Role: funnel.RoleVerifier, Project: "p"}
	}
	state := func(want string) {
		t.Helper()
		v, err := svc.GetItem(human, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := v.(funnel.Task).State; got != want {
			t.Fatalf("state %s, want %s", got, want)
		}
	}
	take := func(c funnel.Caller) *funnel.Assignment {
		t.Helper()
		a, err := svc.NextItem(c)
		if err != nil || a == nil || a.Task.ID != task.ID {
			t.Fatalf("%s: next_item %+v %v", c.Session, a, err)
		}
		if code, out, errs := sh(a.Setup); code != 0 {
			t.Fatalf("%s: setup %q: %d %s %s", c.Session, a.Setup, code, out, errs)
		}
		return a
	}
	submit := func(a *funnel.Assignment) string {
		t.Helper()
		if _, err := svc.Heartbeat(impl, task.ID, ""); err != nil {
			t.Fatal(err)
		}
		c := g(local(a.Worktree), "rev-parse", "HEAD")
		if _, err := svc.Submit(impl, task.ID, a.Branch, c, "go test ./...: ok"); err != nil {
			t.Fatal(err)
		}
		return c
	}

	// The implementer: setup, a commit, submit.
	a := take(impl)
	wt := local(a.Worktree)
	write(wt, "f", "task\n")
	g(wt, "commit", "-qam", "task")
	first := submit(a)

	// Accept 1: the verifier rejects with findings; the implementer takes the task again, with its commit.
	v1 := take(verifier("v1"))
	if v1.Integrate == "" || v1.Cleanup == "" {
		t.Fatalf("a review without integrate or cleanup: %+v", v1)
	}
	if _, err := svc.Reject(verifier("v1"), task.ID, []string{"no test"}); err != nil {
		t.Fatal(err)
	}
	state(funnel.StateReady)
	a = take(impl)
	if g(wt, "rev-parse", "HEAD") != first {
		t.Fatal("the commit of the first round is lost")
	}
	write(wt, "f_test", "test\n")
	g(wt, "add", "f_test")
	g(wt, "commit", "-qm", "test")
	submit(a)

	// Meanwhile another task changed the same line on the target branch.
	other := filepath.Join(repo, ".w", "T-9999")
	if code, _, errs := sh("happiest-task worktree " + funnel.WorkspacesRoot + "/p/.w/T-9999 happiest/T-9999 " + a.Base); code != 0 {
		t.Fatal(errs)
	}
	write(other, "f", "other\n")
	g(other, "commit", "-qam", "other")
	if code, _, errs := sh("happiest-task integrate " + funnel.WorkspacesRoot + "/p/.w/_integration-x " + a.Target + " " +
		g(other, "rev-parse", "HEAD") + " 'T-9999: other'"); code != 0 {
		t.Fatal(errs)
	}

	// Accept 2: the integration conflicts; integration_failed sends the task back to the implementer.
	v2 := take(verifier("v2"))
	if err := svc.Approve(verifier("v2"), task.ID, v2.Commit); err != nil {
		t.Fatal(err)
	}
	code, _, errs := sh(v2.Integrate)
	if code != 3 || !strings.Contains(errs, "conflict in f") {
		t.Fatalf("integrate: %d %s", code, errs)
	}
	reason := strings.TrimSpace(strings.SplitN(strings.TrimPrefix(errs, "happiest-task: "), ".", 2)[0])
	if _, err := svc.IntegrationFailed(verifier("v2"), task.ID, reason); err != nil {
		t.Fatal(err)
	}
	state(funnel.StateReady)

	// The implementer rebases onto the target (the brief), resolves the conflict and submits again.
	a = take(impl)
	if out, err := exec.Command("git", "-C", wt, "rebase", "-q", a.Target).CombinedOutput(); err == nil {
		t.Fatalf("the rebase had no conflict: %s", out)
	}
	write(wt, "f", "task and other\n")
	g(wt, "add", "f")
	if out, err := exec.Command("git", "-C", wt, "-c", "core.editor=true", "rebase", "--continue").CombinedOutput(); err != nil {
		t.Fatalf("rebase --continue: %v %s", err, out)
	}
	submit(a)

	// The verifier approves, integrates, cleans up, and reports the new commit: the task is done.
	v3 := take(verifier("v3"))
	if err := svc.Approve(verifier("v3"), task.ID, v3.Commit); err != nil {
		t.Fatal(err)
	}
	code, out, errs := sh(v3.Integrate)
	if code != 0 {
		t.Fatalf("integrate: %d %s", code, errs)
	}
	commit := strings.TrimPrefix(strings.TrimSpace(out[strings.LastIndex(out, "commit "):]), "commit ")
	if code, _, errs := sh(v3.Cleanup); code != 0 {
		t.Fatal(errs)
	}
	if _, err := svc.Integrated(verifier("v3"), task.ID, commit); err != nil {
		t.Fatal(err)
	}
	state(funnel.StateDone)
	if got := g(repo, "show", a.Target+":f"); got != "task and other" {
		t.Errorf("the target has f %q", got)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("the worktree of the task is still there: %v", err)
	}
	if out := g(repo, "status", "--porcelain"); out != "" {
		t.Errorf("the main checkout changed: %q", out)
	}
}
