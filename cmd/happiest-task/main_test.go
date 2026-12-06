package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// The commands as the answer of next_item names them: worktree, a commit, integrate (also a conflict with exit code
// 3), remove; usage errors give exit code 2.
func TestCommands(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	for k, v := range map[string]string{"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@l", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@l"} {
		t.Setenv(k, v)
	}
	repo := filepath.Join(t.TempDir(), "p")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "f"), []byte("0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "f")
	gitIn(t, repo, "commit", "-qm", "start")
	ctx := context.Background()
	call := func(args ...string) (int, string, string) {
		var o, e bytes.Buffer
		code := run(ctx, args, &o, &e)
		return code, o.String(), e.String()
	}
	wt := filepath.Join(repo, ".w", "T-0001")
	code, out, errs := call("worktree", "--from", "main", wt, "happiest/T-0001", "happiest/integration")
	if code != 0 || !strings.Contains(out, "next: cd "+wt+" && happiest-env-load") {
		t.Fatalf("worktree: %d %q %q", code, out, errs)
	}
	if err := os.WriteFile(filepath.Join(wt, "f"), []byte("task\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, wt, "commit", "-qam", "task")
	c := gitIn(t, wt, "rev-parse", "HEAD")
	if code, out, errs = call("worktree", "--commit", c, wt, "happiest/T-0001", "happiest/integration"); code != 0 {
		t.Fatalf("review: %d %q %q", code, out, errs)
	}
	// Another change on the target first: a conflict, exit code 3, and the reason for integration_failed.
	iw := filepath.Join(repo, ".w", "_integration-happiest-integration")
	ow := filepath.Join(repo, ".w", "T-0002")
	if code, _, errs = call("worktree", ow, "happiest/T-0002", "happiest/integration"); code != 0 {
		t.Fatal(errs)
	}
	if err := os.WriteFile(filepath.Join(ow, "f"), []byte("other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, ow, "commit", "-qam", "other")
	if code, out, errs = call("integrate", iw, "happiest/integration", gitIn(t, ow, "rev-parse", "HEAD"), "T-0002: other"); code != 0 ||
		!strings.Contains(out, "commit ") {
		t.Fatalf("integrate: %d %q %q", code, out, errs)
	}
	code, _, errs = call("integrate", iw, "happiest/integration", c, "T-0001: task")
	if code != 3 || !strings.Contains(errs, "integration_failed") || !strings.Contains(errs, "conflict in f") {
		t.Fatalf("conflict: %d %q", code, errs)
	}
	if code, _, errs = call("remove", wt); code != 0 {
		t.Fatal(errs)
	}
	if code, out, _ = call("checkout", filepath.Join(repo, ".w", "T-0003"), "happiest/integration"); code != 0 ||
		!strings.Contains(out, "commit ") {
		t.Fatalf("checkout: %d %q", code, out)
	}
	for _, args := range [][]string{nil, {"nope"}, {"worktree", "a"}, {"remove"}} {
		if code, _, _ := call(args...); code != 2 {
			t.Errorf("%v: exit code %d, want 2", args, code)
		}
	}
}
