// Package gittask does the git steps of a task of the work funnel in a session pod (plan 06, "Code"; step F6): the
// worktree of a task, the worktree of a check, the integration onto the target branch, and the removal of a
// worktree. It also keeps the target branch and the remote together (remote.go). The program happiest-task in the session image calls it; the answer of next_item names the exact
// command, so that an agent does not make up the git commands.
//
// All worktrees are in the directory .w of the main checkout of the workspace (question 83): <repo>/.w/<name>. The
// main checkout itself is not changed (no checkout, no reset), except the line .w/ in .git/info/exclude.
package gittask

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// WorktreeSpec is the worktree of a task.
type WorktreeSpec struct {
	Path   string // <repo>/.w/<task ID>
	Branch string // happiest/<task ID>
	Base   string // the start of a new branch
	From   string // the start of the base branch when it does not exist yet (the release branch); optional
	Commit string // review: the branch must be at this commit, and the worktree clean; optional
}

// CheckoutSpec is the worktree of a check: detached at a commit or at the head of a branch.
type CheckoutSpec struct {
	Path   string
	Commit string // a commit ID or a branch name
	From   string // the start of the branch Commit when it does not exist yet; optional
}

// IntegrateSpec is the integration of an approved commit onto the target branch.
type IntegrateSpec struct {
	Path    string // <repo>/.w/_integration-<target>
	Target  string
	From    string // the start of the target branch when it does not exist yet; optional
	Commit  string // the approved commit
	Message string
	Method  string // rebase (one commit for each task) or merge
}

// ConflictError is a conflict at the integration. The target branch did not change.
type ConflictError struct{ Files []string }

func (e *ConflictError) Error() string {
	return "conflict in " + strings.Join(e.Files, ", ")
}

// repoOf gives the main checkout for a path <repo>/.w/<name>.
func repoOf(ctx context.Context, path string) (string, error) {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || filepath.Base(filepath.Dir(path)) != ".w" || strings.HasPrefix(filepath.Base(path), ".") {
		return "", fmt.Errorf("%s is not a path <workspace>/.w/<name>", path)
	}
	repo := filepath.Dir(filepath.Dir(path))
	top, err := git(ctx, repo, "rev-parse", "--show-toplevel")
	if err != nil || filepath.Clean(top) != repo {
		return "", fmt.Errorf("no git repository in %s: clone the repository of the project there first", repo)
	}
	return repo, nil
}

// git runs git in dir and gives stdout without the last newline. The error has stderr.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	// No session can type a password: a remote without a credential is an error, not a question.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = 5 * time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		return strings.TrimSpace(out.String()), fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, msg)
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func branchExists(ctx context.Context, repo, branch string) bool {
	_, err := git(ctx, repo, "rev-parse", "--verify", "-q", "refs/heads/"+branch)
	return err == nil
}

// ensureBranch makes the branch at from when it does not exist. It gives a note for a new branch.
func ensureBranch(ctx context.Context, repo, branch, from string) (string, error) {
	if branchExists(ctx, repo, branch) {
		return "", nil
	}
	if from == "" {
		return "", fmt.Errorf("the branch %s does not exist", branch)
	}
	if _, err := git(ctx, repo, "rev-parse", "--verify", "-q", from+"^{commit}"); err != nil {
		return "", fmt.Errorf("the branch %s does not exist, and its start %s does not exist either", branch, from)
	}
	if _, err := git(ctx, repo, "branch", branch, from); err != nil {
		return "", err
	}
	return fmt.Sprintf("made the branch %s at %s\n", branch, from), nil
}

// exclude writes .w/ into .git/info/exclude once.
func exclude(ctx context.Context, repo string) error {
	common, err := git(ctx, repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	file := filepath.Join(common, "info", "exclude")
	data, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if slices.Contains(strings.Split(string(data), "\n"), ".w/") {
		return nil
	}
	if len(data) > 0 && !bytes.HasSuffix(data, []byte("\n")) {
		data = append(data, '\n')
	}
	data = append(data, ".w/\n"...)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, data, 0o644)
}

// isWorktree says whether path is the top of a worktree.
func isWorktree(ctx context.Context, path string) bool {
	top, err := git(ctx, path, "rev-parse", "--show-toplevel")
	return err == nil && filepath.Clean(top) == filepath.Clean(path)
}

func sameCommit(a, b string) bool {
	if len(a) < 7 || len(b) < 7 {
		return a == b
	}
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

// prepare checks the path, writes the exclude line, and removes the records of deleted worktrees.
func prepare(ctx context.Context, path string) (string, error) {
	repo, err := repoOf(ctx, path)
	if err != nil {
		return "", err
	}
	if err := exclude(ctx, repo); err != nil {
		return "", err
	}
	if _, err := git(ctx, repo, "worktree", "prune"); err != nil {
		return "", err
	}
	return repo, nil
}

// Worktree makes the worktree of a task, or uses the one that is there (the task again after reject: the commits of
// the branch stay). It gives a status for the user of the command.
func Worktree(ctx context.Context, s WorktreeSpec) (string, error) {
	repo, err := prepare(ctx, s.Path)
	if err != nil {
		return "", err
	}
	var status strings.Builder
	if s.Commit == "" { // new work, not a review: the base gets the new commits of the remote first
		note, err := sync(ctx, repo, s.Base, s.From)
		if err != nil {
			return "", fmt.Errorf("the base of %s: %w", s.Branch, err)
		}
		status.WriteString(note)
	}
	if _, err := os.Stat(s.Path); err == nil {
		if !isWorktree(ctx, s.Path) {
			return "", fmt.Errorf("%s exists, but it is not a worktree", s.Path)
		}
		b, _ := git(ctx, s.Path, "symbolic-ref", "--short", "-q", "HEAD")
		if b != s.Branch {
			return "", fmt.Errorf("the worktree %s is on %q, not on %s", s.Path, b, s.Branch)
		}
		fmt.Fprintf(&status, "reused the worktree %s on %s\n", s.Path, s.Branch)
	} else {
		if branchExists(ctx, repo, s.Branch) {
			if _, err := git(ctx, repo, "worktree", "add", "-q", s.Path, s.Branch); err != nil {
				return "", err
			}
		} else {
			note, err := ensureBranch(ctx, repo, s.Base, s.From)
			if err != nil {
				return "", fmt.Errorf("the base of %s: %w", s.Branch, err)
			}
			status.WriteString(note)
			if _, err := git(ctx, repo, "worktree", "add", "-q", "-b", s.Branch, s.Path, s.Base); err != nil {
				return "", err
			}
		}
		fmt.Fprintf(&status, "made the worktree %s on %s\n", s.Path, s.Branch)
	}
	if s.Commit != "" {
		head, err := git(ctx, s.Path, "rev-parse", "HEAD")
		if err != nil {
			return "", err
		}
		if !sameCommit(head, s.Commit) {
			return "", fmt.Errorf("the branch %s is at %s, not at the submitted commit %s", s.Branch, head, s.Commit)
		}
		if out, _ := git(ctx, s.Path, "status", "--porcelain"); out != "" {
			return "", fmt.Errorf("the worktree %s has changes that are not committed:\n%s", s.Path, out)
		}
		fmt.Fprintf(&status, "the branch is at the submitted commit %s\n", head)
	}
	return status.String(), nil
}

// Checkout makes or reuses a detached worktree at a commit (a check). It gives the full commit ID.
func Checkout(ctx context.Context, s CheckoutSpec) (string, error) {
	repo, err := prepare(ctx, s.Path)
	if err != nil {
		return "", err
	}
	ref := s.Commit
	if _, err := git(ctx, repo, "rev-parse", "--verify", "-q", ref+"^{commit}"); err != nil {
		if _, err := ensureBranch(ctx, repo, ref, s.From); err != nil {
			return "", err
		}
	}
	commit, err := git(ctx, repo, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(s.Path); err == nil {
		if !isWorktree(ctx, s.Path) {
			return "", fmt.Errorf("%s exists, but it is not a worktree", s.Path)
		}
		if _, err := git(ctx, s.Path, "checkout", "-q", "-f", "--detach", commit); err != nil {
			return "", err
		}
		if _, err := git(ctx, s.Path, "clean", "-fdq"); err != nil {
			return "", err
		}
	} else if _, err := git(ctx, repo, "worktree", "add", "-q", "--detach", s.Path, commit); err != nil {
		return "", err
	}
	return commit, nil
}

// checkedOutAt gives the worktree where the branch is checked out, or "".
func checkedOutAt(ctx context.Context, repo, branch string) (string, error) {
	out, err := git(ctx, repo, "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	var path string
	for line := range strings.SplitSeq(out, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			path = p
		}
		if line == "branch refs/heads/"+branch {
			return path, nil
		}
	}
	return "", nil
}

// Integrate puts the approved commit onto the target branch in the worktree of the integration (detached; the
// target branch moves only at the end, with a check of its old value; a target that is checked out moves with its
// checkout, when that checkout is clean). Method rebase: one new commit with the
// changes of the task (a squash of the branch onto the target). Method merge: a merge commit. A conflict gives a
// *ConflictError, and the target branch does not change. It gives the new commit ID.
func Integrate(ctx context.Context, s IntegrateSpec) (string, error) {
	if s.Commit == "" || s.Message == "" || s.Target == "" {
		return "", errors.New("integrate needs the target, the commit and the message")
	}
	if s.Method != "rebase" && s.Method != "merge" {
		return "", fmt.Errorf("unknown method %q (rebase or merge)", s.Method)
	}
	repo, err := prepare(ctx, s.Path)
	if err != nil {
		return "", err
	}
	if _, err := ensureBranch(ctx, repo, s.Target, s.From); err != nil {
		return "", fmt.Errorf("the target: %w", err)
	}
	// The target can be checked out, for example main in the main checkout of the workspace. Then the integration
	// moves the branch in that checkout (a fast-forward, with its files), but only when it has no change that is
	// not committed: the work of the user there is never lost.
	at, err := checkedOutAt(ctx, repo, s.Target)
	if err != nil {
		return "", err
	}
	if at != "" {
		if out, err := git(ctx, at, "status", "--porcelain", "--untracked-files=no"); err != nil {
			return "", err
		} else if out != "" {
			return "", fmt.Errorf("the target %s is checked out in %s, and that checkout has changes that are not "+
				"committed: the integration does not move it (commit or remove the changes there, or switch that "+
				"checkout to another branch); this is not a conflict of the task", s.Target, at)
		}
	}
	commit, err := git(ctx, repo, "rev-parse", "--verify", s.Commit+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("the commit %s: %w", s.Commit, err)
	}
	old, err := git(ctx, repo, "rev-parse", "refs/heads/"+s.Target)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(s.Path); err == nil {
		if !isWorktree(ctx, s.Path) {
			return "", fmt.Errorf("%s exists, but it is not a worktree", s.Path)
		}
		if _, err := git(ctx, s.Path, "checkout", "-q", "-f", "--detach", old); err != nil {
			return "", err
		}
		if _, err := git(ctx, s.Path, "clean", "-fdq"); err != nil {
			return "", err
		}
	} else if _, err := git(ctx, repo, "worktree", "add", "-q", "--detach", s.Path, old); err != nil {
		return "", err
	}
	conflict := func() error {
		files, _ := git(ctx, s.Path, "diff", "--name-only", "--diff-filter=U")
		_, _ = git(ctx, s.Path, "merge", "--abort")
		_, _ = git(ctx, s.Path, "reset", "-q", "--hard", old)
		_, _ = git(ctx, s.Path, "clean", "-fdq")
		f := strings.Fields(files)
		if len(f) == 0 {
			f = []string{"(unknown)"}
		}
		return &ConflictError{Files: f}
	}
	method := s.Method
	if o := "refs/remotes/origin/" + s.From; s.From != "" && commitOf(ctx, repo, o) != "" &&
		isAncestor(ctx, repo, o, commit) && !isAncestor(ctx, repo, o, old) {
		// The task merged the release branch (a conflict that sync reported). A squash would lose that merge, and the
		// same conflict would come again.
		method = "merge"
	}
	switch method {
	case "rebase":
		if _, err := git(ctx, s.Path, "merge", "-q", "--squash", commit); err != nil {
			return "", conflict()
		}
		if _, err := git(ctx, s.Path, "diff", "--cached", "--quiet"); err == nil {
			_, _ = git(ctx, s.Path, "reset", "-q", "--hard", old)
			return "", fmt.Errorf("nothing to integrate: the target %s at %s has the changes of %s already; if an "+
				"earlier integration of this task made %s, report that commit", s.Target, old, s.Commit, old)
		}
		if _, err := git(ctx, s.Path, "commit", "-q", "-m", s.Message); err != nil {
			return "", err
		}
	case "merge":
		if _, err := git(ctx, s.Path, "merge-base", "--is-ancestor", commit, old); err == nil {
			return "", fmt.Errorf("nothing to integrate: %s is in the target %s at %s already", s.Commit, s.Target, old)
		}
		if _, err := git(ctx, s.Path, "merge", "-q", "--no-ff", "-m", s.Message, commit); err != nil {
			return "", conflict()
		}
	}
	head, err := git(ctx, s.Path, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if at != "" {
		// A fast-forward in the checkout of the target: git refuses it when the branch moved, or when a file of the
		// checkout is in the way.
		if now, _ := git(ctx, repo, "rev-parse", "refs/heads/"+s.Target); now != old {
			return "", fmt.Errorf("the target %s moved during the integration; run the command again", s.Target)
		}
		if _, err := git(ctx, at, "merge", "-q", "--ff-only", head); err != nil {
			return "", fmt.Errorf("the target %s is checked out in %s, and that checkout cannot move to the new "+
				"commit (this is not a conflict of the task): %w", s.Target, at, err)
		}
		return head, nil
	}
	if _, err := git(ctx, repo, "update-ref", "refs/heads/"+s.Target, head, old); err != nil {
		return "", fmt.Errorf("the target %s moved during the integration; run the command again: %w", s.Target, err)
	}
	return head, nil
}

// Remove deletes a worktree (also with files that are not committed) and its record. The branch stays. A missing
// worktree is no error.
//
// A worktree can have directories without the write permission (the module cache of Go in `.cache`): git cannot
// delete them. Remove gives the owner the write permission on each directory first. It also deletes a directory
// that git left behind, or that has no record any more.
func Remove(ctx context.Context, path string) error {
	repo, err := repoOf(ctx, path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		// Only a linked worktree (its .git is a file): never the main checkout or another directory.
		if data, err := os.ReadFile(filepath.Join(path, ".git")); err != nil || !strings.HasPrefix(string(data), "gitdir: ") {
			return fmt.Errorf("%s is not a worktree of a task (no .git file of a linked worktree)", path)
		}
		makeWritable(path)
		if _, gerr := git(ctx, repo, "worktree", "remove", "--force", "--force", path); gerr != nil {
			// Git deleted the record but not the files, or git failed: delete the files.
			if err := os.RemoveAll(path); err != nil {
				return errors.Join(gerr, err)
			}
		}
	}
	_, err = git(ctx, repo, "worktree", "prune")
	return err
}

// makeWritable gives the owner the write and search permission on each directory below path. It does not follow
// symbolic links, and it ignores errors: the delete reports what stays.
func makeWritable(path string) {
	_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if d == nil || !d.IsDir() {
			return nil
		}
		if err != nil {
			// The directory cannot be read: give the permission, then read it again.
			if os.Chmod(p, 0o700) == nil {
				makeWritable(p)
			}
			return filepath.SkipDir
		}
		if info, ierr := d.Info(); ierr == nil && info.Mode().Perm()&0o300 != 0o300 {
			_ = os.Chmod(p, info.Mode().Perm()|0o700)
		}
		return nil
	})
}
