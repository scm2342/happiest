package gittask

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@localhost")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@localhost")
	r := &repo{t: t, dir: filepath.Join(t.TempDir(), "p")}
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r.git("", "init", "-q", "-b", "main")
	r.commit("", "README", "start\n", "start")
	return r
}

func (r *repo) git(dir string, args ...string) string {
	r.t.Helper()
	if dir == "" {
		dir = r.dir
	}
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *repo) commit(dir, file, content, msg string) string {
	r.t.Helper()
	if dir == "" {
		dir = r.dir
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.git(dir, "add", file)
	r.git(dir, "commit", "-q", "-m", msg)
	return r.git(dir, "rev-parse", "HEAD")
}

func (r *repo) wt(name string) string { return filepath.Join(r.dir, ".w", name) }

func TestWorktreeMakesBaseBranchAndExclude(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	p := r.wt("T-0001")
	// The base happiest/integration does not exist yet: it starts at the release branch main.
	st, err := Worktree(ctx, WorktreeSpec{Path: p, Branch: "happiest/T-0001", Base: "happiest/integration", From: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st, "made") {
		t.Errorf("status %q", st)
	}
	if got := r.git(p, "symbolic-ref", "--short", "HEAD"); got != "happiest/T-0001" {
		t.Errorf("branch %s", got)
	}
	if r.git("", "rev-parse", "happiest/integration") != r.git("", "rev-parse", "main") {
		t.Error("the base branch does not start at main")
	}
	ex, _ := os.ReadFile(filepath.Join(r.dir, ".git", "info", "exclude"))
	if !strings.Contains(string(ex), "\n.w/\n") && !strings.HasPrefix(string(ex), ".w/\n") {
		t.Errorf("exclude %q", ex)
	}
	if out := r.git("", "status", "--porcelain"); out != "" {
		t.Errorf("the main checkout is not clean: %q", out)
	}
	// A second call (the task again after reject) keeps the commits of the branch.
	c := r.commit(p, "a.txt", "a\n", "a")
	st, err = Worktree(ctx, WorktreeSpec{Path: p, Branch: "happiest/T-0001", Base: "happiest/integration", From: "main"})
	if err != nil || !strings.Contains(st, "reused") {
		t.Fatalf("%q %v", st, err)
	}
	if r.git(p, "rev-parse", "HEAD") != c {
		t.Error("the commit of the branch is lost")
	}
	// The exclude line is written once.
	ex, _ = os.ReadFile(filepath.Join(r.dir, ".git", "info", "exclude"))
	if strings.Count(string(ex), ".w/") != 1 {
		t.Errorf("exclude %q", ex)
	}
}

func TestWorktreeRefusals(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	if _, err := Worktree(ctx, WorktreeSpec{Path: r.wt("T-0001"), Branch: "happiest/T-0001", Base: "nope"}); err == nil {
		t.Error("a missing base without --from: no error")
	}
	if _, err := Worktree(ctx, WorktreeSpec{Path: filepath.Join(r.dir, "x", "T-0001"), Branch: "b", Base: "main"}); err == nil {
		t.Error("a path outside .w: no error")
	}
	empty := filepath.Join(t.TempDir(), "q")
	if _, err := Worktree(ctx, WorktreeSpec{Path: filepath.Join(empty, ".w", "T-1"), Branch: "b", Base: "main"}); err == nil ||
		!strings.Contains(err.Error(), "clone") {
		t.Errorf("no repository: %v", err)
	}
}

func TestWorktreeReviewChecksTheCommit(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	p := r.wt("T-0001")
	spec := WorktreeSpec{Path: p, Branch: "happiest/T-0001", Base: "main"}
	if _, err := Worktree(ctx, spec); err != nil {
		t.Fatal(err)
	}
	c := r.commit(p, "a.txt", "a\n", "a")
	spec.Commit = c[:10]
	if _, err := Worktree(ctx, spec); err != nil {
		t.Fatalf("the submitted commit: %v", err)
	}
	r.commit(p, "b.txt", "b\n", "b") // the branch moved after submit
	if _, err := Worktree(ctx, spec); err == nil || !strings.Contains(err.Error(), "not at the submitted commit") {
		t.Errorf("a moved branch: %v", err)
	}
	r.git(p, "reset", "-q", "--hard", c)
	if err := os.WriteFile(filepath.Join(p, "dirty"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Worktree(ctx, spec); err == nil || !strings.Contains(err.Error(), "changes") {
		t.Errorf("a dirty worktree: %v", err)
	}
	// The worktree was removed (a new pod, an old PVC): the review makes it again on the branch.
	if err := Remove(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := Worktree(ctx, spec); err != nil {
		t.Fatalf("after remove: %v", err)
	}
}

func TestCheckoutDetached(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	head := r.git("", "rev-parse", "HEAD")
	p := r.wt("T-0009")
	got, err := Checkout(ctx, CheckoutSpec{Path: p, Commit: "happiest/integration", From: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if got != head {
		t.Errorf("commit %s, want %s", got, head)
	}
	if out := r.git(p, "rev-parse", "HEAD"); out != head {
		t.Errorf("HEAD %s", out)
	}
	c := r.commit("", "n.txt", "n\n", "n") // main moves; the check of a newer commit reuses the directory
	got, err = Checkout(ctx, CheckoutSpec{Path: p, Commit: c})
	if err != nil || got != c {
		t.Fatalf("%s %v", got, err)
	}
}

func TestIntegrateSquashOneCommitForEachTask(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	p := r.wt("T-0001")
	if _, err := Worktree(ctx, WorktreeSpec{Path: p, Branch: "happiest/T-0001", Base: "happiest/integration", From: "main"}); err != nil {
		t.Fatal(err)
	}
	r.commit(p, "a.txt", "a\n", "a")
	c := r.commit(p, "b.txt", "b\n", "b")
	in := IntegrateSpec{Path: r.wt("_integration-happiest-integration"), Target: "happiest/integration", From: "main",
		Commit: c, Message: "T-0001: add a and b", Method: "rebase"}
	got, err := Integrate(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if r.git("", "rev-parse", "happiest/integration") != got {
		t.Error("the target branch is not at the new commit")
	}
	if n := r.git("", "rev-list", "--count", "main..happiest/integration"); n != "1" {
		t.Errorf("%s commits on the target, want 1", n)
	}
	if msg := r.git("", "log", "-1", "--format=%s", "happiest/integration"); msg != "T-0001: add a and b" {
		t.Errorf("message %q", msg)
	}
	if r.git("", "show", "happiest/integration:b.txt") != "b" {
		t.Error("the change is not on the target")
	}
	// The same task again (an earlier integration made it): nothing to integrate, with the head in the message.
	if _, err := Integrate(ctx, in); err == nil || !strings.Contains(err.Error(), got[:7]) {
		t.Errorf("again: %v", err)
	}
	// Merge method: a merge commit.
	p2 := r.wt("T-0002")
	if _, err := Worktree(ctx, WorktreeSpec{Path: p2, Branch: "happiest/T-0002", Base: "happiest/integration"}); err != nil {
		t.Fatal(err)
	}
	c2 := r.commit(p2, "c.txt", "c\n", "c")
	in2 := in
	in2.Commit, in2.Message, in2.Method = c2, "T-0002: c", "merge"
	got2, err := Integrate(ctx, in2)
	if err != nil {
		t.Fatal(err)
	}
	if parents := strings.Fields(r.git("", "log", "-1", "--format=%P", got2)); len(parents) != 2 {
		t.Errorf("parents %v", parents)
	}
}

func TestIntegrateConflict(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	p := r.wt("T-0001")
	if _, err := Worktree(ctx, WorktreeSpec{Path: p, Branch: "happiest/T-0001", Base: "happiest/integration", From: "main"}); err != nil {
		t.Fatal(err)
	}
	c := r.commit(p, "README", "from the task\n", "task")
	// Another task changed the same line on the target first.
	other := r.wt("T-0002")
	if _, err := Worktree(ctx, WorktreeSpec{Path: other, Branch: "happiest/T-0002", Base: "happiest/integration"}); err != nil {
		t.Fatal(err)
	}
	c2 := r.commit(other, "README", "from the other task\n", "other")
	in := IntegrateSpec{Path: r.wt("_integration-happiest-integration"), Target: "happiest/integration",
		Commit: c2, Message: "T-0002: other", Method: "rebase"}
	head, err := Integrate(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Commit, in.Message = c, "T-0001: task"
	_, err = Integrate(ctx, in)
	var ce *ConflictError
	if !errors.As(err, &ce) || len(ce.Files) != 1 || ce.Files[0] != "README" {
		t.Fatalf("err %v", err)
	}
	if r.git("", "rev-parse", "happiest/integration") != head {
		t.Error("a conflict moved the target")
	}
	if out := r.git(in.Path, "status", "--porcelain"); out != "" {
		t.Errorf("the integration worktree is not clean after a conflict: %q", out)
	}
	// The implementer rebases the branch onto the target and resolves the conflict: then the integration passes.
	if out, err := exec.Command("git", "-C", p, "rebase", "-q", "happiest/integration").CombinedOutput(); err == nil {
		t.Fatalf("the rebase had no conflict: %s", out)
	}
	if err := os.WriteFile(filepath.Join(p, "README"), []byte("both\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.git(p, "add", "README")
	cmd := exec.Command("git", "-C", p, "-c", "core.editor=true", "rebase", "--continue")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("rebase --continue: %v %s", err, out)
	}
	in.Commit = r.git(p, "rev-parse", "HEAD")
	if _, err := Integrate(ctx, in); err != nil {
		t.Fatalf("after the rebase: %v", err)
	}
}

func TestIntegrateMovesACleanCheckoutOfTheTarget(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	p := r.wt("T-0001")
	if _, err := Worktree(ctx, WorktreeSpec{Path: p, Branch: "happiest/T-0001", Base: "main"}); err != nil {
		t.Fatal(err)
	}
	c := r.commit(p, "a.txt", "a\n", "a")
	// main is checked out in the main checkout of the workspace, without changes: the integration moves it there.
	// A file that git does not track does not stop it.
	if err := os.WriteFile(filepath.Join(r.dir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	head, err := Integrate(ctx, IntegrateSpec{Path: r.wt("_integration-main"), Target: "main", Commit: c, Message: "m",
		Method: "rebase"})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.git("", "rev-parse", "main"); got != head {
		t.Errorf("main is at %s, not at %s", got, head)
	}
	if data, err := os.ReadFile(filepath.Join(r.dir, "a.txt")); err != nil || string(data) != "a\n" {
		t.Errorf("the checkout of main does not have the file: %q %v", data, err)
	}
	if out := r.git("", "status", "--porcelain", "--untracked-files=no"); out != "" {
		t.Errorf("the checkout of main is not clean: %s", out)
	}
}

func TestIntegrateRefusesACheckoutOfTheTargetWithChanges(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	p := r.wt("T-0001")
	if _, err := Worktree(ctx, WorktreeSpec{Path: p, Branch: "happiest/T-0001", Base: "main"}); err != nil {
		t.Fatal(err)
	}
	c := r.commit(p, "a.txt", "a\n", "a")
	old := r.git("", "rev-parse", "main")
	// The user has a change in the main checkout that is not committed: the integration must not move main.
	if err := os.WriteFile(filepath.Join(r.dir, "README"), []byte("work of the user\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Integrate(ctx, IntegrateSpec{Path: r.wt("_integration-main"), Target: "main", Commit: c, Message: "m",
		Method: "rebase"})
	if err == nil || !strings.Contains(err.Error(), "not a conflict") {
		t.Fatalf("err %v", err)
	}
	var ce *ConflictError
	if errors.As(err, &ce) {
		t.Errorf("the error is a conflict: %v", err)
	}
	if got := r.git("", "rev-parse", "main"); got != old {
		t.Errorf("main moved to %s", got)
	}
}

func TestRemove(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	p := r.wt("T-0001")
	if _, err := Worktree(ctx, WorktreeSpec{Path: p, Branch: "happiest/T-0001", Base: "main"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "untracked"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("the worktree is still there: %v", err)
	}
	if err := Remove(ctx, p); err != nil {
		t.Errorf("a second remove: %v", err)
	}
	r.git("", "rev-parse", "happiest/T-0001") // the branch stays
	// The main checkout and a directory that is no worktree are refused, and nothing is deleted.
	plain := filepath.Join(r.dir, "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{r.dir, plain, filepath.Dir(filepath.Dir(p))} {
		if err := Remove(ctx, d); err == nil {
			t.Errorf("Remove(%s) gave no error", d)
		}
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s was deleted: %v", d, err)
		}
	}
}

// The module cache of Go in a worktree has directories without the write permission. `git worktree remove` cannot
// delete them (the second run with a real model, 2026-12-22: each remove failed with "Permission denied").
func TestRemoveAWorktreeWithAReadOnlyDirectory(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can delete in a directory without the write permission")
	}
	r := newRepo(t)
	ctx := context.Background()
	p := r.wt("T-0001")
	if _, err := Worktree(ctx, WorktreeSpec{Path: p, Branch: "happiest/T-0001", Base: "main"}); err != nil {
		t.Fatal(err)
	}
	mod := filepath.Join(p, ".cache", "go", "pkg", "mod", "example.org", "m@v1.0.0")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "m.go"), []byte("package m\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	for d := mod; d != filepath.Join(p, ".cache"); d = filepath.Dir(d) {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = filepath.WalkDir(p, func(path string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(path, 0o755)
			}
			return nil
		})
	})
	if err := Remove(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("the worktree is still there: %v", err)
	}
	if out := r.git("", "worktree", "list"); strings.Contains(out, "T-0001") {
		t.Errorf("the record of the worktree is still there:\n%s", out)
	}
}
