package funnel

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Step F6 (plan 06, "Code"): the answer of next_item names the exact commands of happiest-task (setup, integrate,
// cleanup) and the checks of the level, so that an agent does not make up the git commands.
func TestAssignmentCommands(t *testing.T) {
	t.Run("implementer: the worktree of the task and the submit checks", func(t *testing.T) {
		e := setup(t)
		e.ok(e.s.ConfigSet(e.human, "checks", `{"submit":["go test ./..."],"approve":["go vet ./..."],"integration":["nix flake check"]}`))
		e.ready(TaskSpec{Title: "x", Checks: []string{"go test ./cmd/x"}})
		a, err := e.s.NextItem(e.caller(RoleImplementer, "i1"))
		e.ok(err)
		want := "happiest-task worktree --from main /workspaces/p/.w/T-0001 happiest/T-0001 happiest/integration"
		if a.Setup != want {
			t.Errorf("setup\n got %q\nwant %q", a.Setup, want)
		}
		if a.Integrate != "" || a.Cleanup != "" {
			t.Errorf("integrate %q cleanup %q for an implementer", a.Integrate, a.Cleanup)
		}
		if !slices.Equal(a.Checks, []string{"go test ./...", "go test ./cmd/x"}) {
			t.Errorf("checks %q", a.Checks)
		}
	})
	t.Run("verifier: review with the commit, integrate, cleanup, approve checks", func(t *testing.T) {
		e := setup(t)
		e.ok(e.s.ConfigSet(e.human, "checks", `{"submit":["go test ./..."],"approve":["go vet ./..."],"integration":[]}`))
		e.ready(TaskSpec{Title: "it's done"})
		_, id := e.toReview("i1")
		a, err := e.s.NextItem(e.caller(RoleVerifier, "v1"))
		e.ok(err)
		if a.Task.ID != id {
			t.Fatalf("%+v", a)
		}
		want := "happiest-task worktree --from main --commit abcdef1234 /workspaces/p/.w/T-0001 happiest/T-0001 " +
			"happiest/integration"
		if a.Setup != want {
			t.Errorf("setup\n got %q\nwant %q", a.Setup, want)
		}
		want = `happiest-task integrate --from main --method rebase /workspaces/p/.w/_integration-happiest-integration ` +
			`happiest/integration abcdef1234 'T-0001: it'\''s done'`
		if a.Integrate != want {
			t.Errorf("integrate\n got %q\nwant %q", a.Integrate, want)
		}
		if a.Cleanup != "happiest-task remove /workspaces/p/.w/T-0001" {
			t.Errorf("cleanup %q", a.Cleanup)
		}
		if !slices.Equal(a.Checks, []string{"go vet ./..."}) {
			t.Errorf("checks %q", a.Checks)
		}
	})
	t.Run("a release: its target and its release branch; the merge method", func(t *testing.T) {
		e := setup(t)
		e.ok(e.s.ConfigSet(e.human, "integration_method", `"merge"`))
		r, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.35.1", Target: "happiest/release-0.35",
			ReleaseBranch: "release-0.35"})
		e.ok(err)
		_, err = e.s.UpdateItem(e.human, r.ID, map[string]string{"state": "active"})
		e.ok(err)
		e.ready(TaskSpec{Title: "fix", Release: r.ID})
		a, err := e.s.NextItem(e.caller(RoleImplementer, "i1"))
		e.ok(err)
		id := a.Task.ID
		want := "happiest-task worktree --from release-0.35 /workspaces/p/.w/" + id + " happiest/" + id + " happiest/release-0.35"
		if a.Setup != want {
			t.Errorf("setup\n got %q\nwant %q", a.Setup, want)
		}
		e.ok(heartbeatSubmit(e, "i1", a.Task.ID))
		v, err := e.s.NextItem(e.caller(RoleVerifier, "v1"))
		e.ok(err)
		want = "happiest-task integrate --from release-0.35 --method merge /workspaces/p/.w/_integration-happiest-release-0.35 " +
			"happiest/release-0.35 abcdef1234 '" + id + ": fix'"
		if v.Integrate != want {
			t.Errorf("integrate\n got %q\nwant %q", v.Integrate, want)
		}
	})
	t.Run("check: a detached worktree at the commit, the integration checks", func(t *testing.T) {
		e := setup(t)
		e.ok(e.s.ConfigSet(e.human, "checks", `{"submit":[],"approve":[],"integration":["nix flake check"]}`))
		r, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.38"})
		e.ok(err)
		_, err = e.s.UpdateItem(e.human, r.ID, map[string]string{"state": "active"})
		e.ok(err)
		e.ready(TaskSpec{Title: "feature", Release: r.ID})
		v, id := e.toApproved("i1", "v1")
		_, err = e.s.Integrated(v, id, "c0ffee0b")
		e.ok(err)
		a, err := e.s.NextItem(e.caller(RoleVerifier, "v2"))
		e.ok(err)
		if a == nil || a.Task.Kind != KindCheck {
			t.Fatalf("%+v", a)
		}
		want := "happiest-task checkout --from main /workspaces/p/.w/" + a.Task.ID + " c0ffee0b"
		if a.Setup != want {
			t.Errorf("setup\n got %q\nwant %q", a.Setup, want)
		}
		if a.Cleanup != "happiest-task remove /workspaces/p/.w/"+a.Task.ID || a.Integrate != "" {
			t.Errorf("cleanup %q integrate %q", a.Cleanup, a.Integrate)
		}
		if !slices.Equal(a.Checks, []string{"nix flake check"}) {
			t.Errorf("checks %q", a.Checks)
		}
	})
}

func heartbeatSubmit(e *env, session, id string) error {
	c := e.caller(RoleImplementer, session)
	if _, err := e.s.Heartbeat(c, id, ""); err != nil {
		return err
	}
	_, err := e.s.Submit(c, id, "happiest/"+id, "abcdef1234", "ok")
	return err
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{"abc": "abc", "a b": "'a b'", "it's": `'it'\''s'`, "": "''",
		"happiest/T-1": "happiest/T-1", "$(x)": "'$(x)'"} {
		if got := shellQuote(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// A session says what it works on, also with a brief of the project (question 117).
func TestSessionsSayWhatTheyDo(t *testing.T) {
	e := setup(t)
	for _, own := range []bool{false, true} {
		for _, role := range SessionRoles {
			st, err := e.s.open(e.caller(role, "x").Project)
			e.ok(err)
			if own {
				dir := filepath.Join(st.dir, "config", "briefs")
				e.ok(os.MkdirAll(dir, 0o755))
				e.ok(os.WriteFile(filepath.Join(dir, role+".md"), []byte("An own brief."), 0o644))
			}
			out, err := e.s.HookStart(e.caller(role, "say-"+role))
			e.ok(err)
			if own != strings.Contains(out, "An own brief.") {
				t.Errorf("%s: own brief %v: %s", role, own, out)
			}
			want := SayRule
			if role == RoleInbox {
				want = SayRuleInbox
			}
			if role == RoleUpdates {
				want = "Your role: updates." // its brief says what it writes
			}
			if strings.Count(out, want) != 1 {
				t.Errorf("%s (own brief %v): the rule is not there one time", role, own)
			}
			// The text about the sandbox needs room too: aboutLimit of internal/proxy/about.go.
			if len(out) > MaxContext-3000 {
				t.Errorf("%s: %d characters", role, len(out))
			}
		}
	}
}

// The briefs name the commands of the answer and the long timeout of the first environment load (spike F0-5).
func TestBriefsNameTheCommands(t *testing.T) {
	for role, words := range map[string][]string{
		RoleImplementer: {"setup", "happiest-env-load", "600000", "checks", "integration failed", "git rebase",
			"merge-base --is-ancestor", "not the command", "never start a second copy", "findings of the last review"},
		RoleVerifier: {"setup", "happiest-env-load", "600000", "checks", "integrate", "cleanup", "integration_failed", "report_check",
			"not a conflict", "do not review it again", "git merge-tree --write-tree", "After reject, do not run cleanup",
			"git range-diff", "never start a second copy"},
	} {
		for _, w := range words {
			if !strings.Contains(DefaultBriefs[role], w) {
				t.Errorf("the brief of %s does not name %q", role, w)
			}
		}
	}
}
