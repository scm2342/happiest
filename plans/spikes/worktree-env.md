# Spike: the environment of a task worktree (F0-5)

- Date: 2026-12-06
- Versions: Magrathea d6554a3f (a copy), Nix 2.34.9, direnv 2.37.1, nix-direnv 3.1.2, Go 1.27.4 (the devshell of
  Magrathea); Claude Code 2.1.331 (only its source was read)
- Test: the check `env-load` (`nix/checks.nix`); the subtest `worktrees` of the VM test `k3s`; and manual runs of
  the full `go test` of Magrathea on the host (the reason: the full test needs about 6 minutes and the network for
  the Go modules; the VM tests have no network)

## Question

Can one session do two tasks of Magrathea in sequence, each in its own git worktree? For each task the session
changes into the worktree and runs `happiest-env-load` there (06, "Code"). Does `go test` of Magrathea then pass in
the worktree, with the caches and the GC roots of that worktree?

## Method

1. **The Claude Code source.** How does Claude Code use the file of `CLAUDE_ENV_FILE`?
2. **The host, with the full Magrathea.** A copy of Magrathea with the two worktrees `.worktrees/T-0001` and
   `.worktrees/T-0002` (`git worktree add`, branches `happiest/T-…`). The scripts `happiest-env-load` and
   `claude-env.sh` are the text of the session image; only the paths are different. A small program runs each step
   as Claude Code runs a Bash command: the environment of the session image (`env -i`, `PATH` with the tools of the
   image), then `claude-env.sh`, then the command. Steps: the start directory (the main checkout), then T-0001, then
   T-0002; in each, `happiest-env-load`, then `go test -count=1 -timeout 5m ./...`. The base path has almost the
   length of the path in the cluster (`/tmp/claude-1000/magrat`, 23 characters; `/workspaces/magrathea`, 21).
3. **The check `env-load`** (fast, without a VM): the real `happiest-env-load` and `claude-env.sh` with paths of the
   build sandbox, three checkouts in sequence, and a second load in the same directory.
4. **The subtest `worktrees` of the VM test `k3s`** (the real session pod: gVisor, the Nix builder of the user, the
   read-only store): a git repository with two worktrees, one session, `happiest-env-load` for each task, a commit
   in each worktree, the GC roots in the builder, and `git worktree remove`.

The limit of the method: no real model ran. The model only has to follow the brief of the role ("change into the
worktree, run `happiest-env-load` there"). The mechanics do not depend on the model.

## Result

| # | Question | Result |
|---|----------|--------|
| 1 | Does a new `happiest-env-load` change the environment of the next Bash command? | Yes. Claude Code reads the file of `CLAUDE_ENV_FILE` once and keeps its text. Our file only loads `/tmp/happiest-env/env.sh`, and it runs before each Bash command. Thus the next command gets the new `env.sh` |
| 2 | Does `happiest-env-load` give the environment of the worktree? | **No, before the fix.** Refer to "The defect" below. After the fix: yes |
| 3 | Is the environment of the worktree the environment of that worktree? | Yes. `PRJ_ROOT`, `GOCACHE`, `GOMODCACHE`, `GOTMPDIR` are below the worktree; the link `third_party/nebula` is made in the worktree (gap 7 of 07 is closed) |
| 4 | Time of `happiest-env-load` in a worktree | 2 s on the host (the devshell was in the store; the evaluation is cached). The first load of a new `flake.lock` builds the devshell: refer to "For F6" |
| 5 | Does `go test` of Magrathea pass in the worktree? | All packages compile. The tests give the same result as in the main checkout, but one test fails only in a worktree: refer to "The length of a socket path" |
| 6 | Each worktree has its own caches and GC roots | Yes. `.direnv/` (the GC root of nix-direnv) and `.cache/` (Go) are in each worktree. The builder has a GC root for each worktree (the subtest `worktrees`). `git worktree remove` deletes them; the GC then removes the store paths |
| 7 | A commit in the worktree from the session pod | Works (the subtest `worktrees`) |

### The defect: an incomplete env.sh after the first load

`happiest-env-load` wrote the output of `direnv export bash` into `env.sh`. direnv writes only the **difference** to
the environment of its own process. When a Bash command of Claude runs `happiest-env-load`, that command has already
loaded the `env.sh` of the checkout before. Claude Code, however, loads `env.sh` into the environment of the pod,
without the earlier load. Two effects:

- A variable with the same value in both checkouts is not in `env.sh`. In T-0001 (after the main checkout)
  `CGO_ENABLED=0` and `GOTOOLCHAIN=local` were missing. Thus `go test` needed `gcc`, and 40 of the 61 packages with
  tests did not compile. The next load (T-0002) was complete again, the load after it incomplete: each second change.
- A second `happiest-env-load` in the same directory gave an empty `env.sh` when nothing had changed: all tools
  were missing. After a change (for example of `flake.nix`), `env.sh` had only the changed variables.

The first load of a session (the session entry) has no earlier load, and was always complete. Thus the VM test `k3s`
did not show the defect.

The fix (`nix/session-env.nix`): before the export, `happiest-env-load` undoes an earlier load in its own process
(`direnv export bash` in `/`, where no `.envrc` is). Then the export gives the full difference to the environment of
the pod. The check `env-load` failed before the fix (the two effects above) and passes after it.

Magrathea on the host after the fix (each checkout in sequence, in one "session"):

| Checkout | `happiest-env-load` | `go test` | Packages that fail |
|----------|---------------------|-----------|--------------------|
| main checkout (the start directory) | 0 s | 305 s; 59 packages pass | `internal/admin`, `internal/zone` |
| T-0001 | 0 s | 329 s; 58 pass | the same, and `internal/agent` (the socket path, below) |
| T-0002 | 1 s | 305 s; 58 pass | the same, and `internal/agent` (the socket path, below) |

The failures of the main checkout come from the sandbox of the host (nono), not from happiest:

- `internal/zone` `TestStub`: "bind of a foreign address" (the sandbox refuses it).
- `internal/admin`: more than the 5 minutes of this run (Magrathea uses `-timeout 30m`).

### The length of a socket path

The devshell of Magrathea sets `GOTMPDIR` to `$PRJ_ROOT/.cache/go-tmp`. The tests make Unix sockets below it. A
socket path has a limit (108 bytes in Linux; Magrathea checks 103). A worktree adds `.worktrees/<task ID>/` (18
characters) to the path. `internal/agent` `TestReloadWhenNebulaAnswers` failed in each worktree: 106 bytes on the
host. In the cluster:

| Path of the checkout | Length of the socket path of the test |
|----------------------|---------------------------------------|
| `/workspaces/magrathea` (the main checkout) | 86 |
| `/workspaces/magrathea/.worktrees/T-0002` (06 now) | **104: fails** |
| `/workspaces/magrathea/.w/T-0002` | 96 |

## Decision

- F0-5 passes after the fix of `happiest-env-load`. One session can change into a worktree for each task and load
  its environment there; the caches and the GC roots are those of the worktree.
- The fix is in this commit, with the check `env-load` and the subtest `worktrees` of the VM test `k3s`.

For F6 (06, "Code"; 04, step F6):

1. **The path of a worktree is too long for Magrathea.** Options (the user decides; question 83 in 05):
   - A. A shorter directory, for example `/workspaces/<project>/.w/<task ID>`. Risk: a long project name or task ID
     makes the path too long again.
   - B. Magrathea makes the sockets of its tests in a short directory (a task of step F7, question 63). Risk: other
     projects have the same problem.
   - C. Both.
   Recommendation: C.
2. **The time of the first load.** A task branch with a new `flake.lock` builds a new devshell in the first load.
   The Bash tool of Claude Code stops a command after 2 minutes (default). The brief of the role must tell the
   session to run `happiest-env-load` with a long timeout of the Bash tool (or in the background, and to wait for
   `ready`). Else the load stops and `env.sh` stays "still loading".
3. **Cold caches in each worktree.** The Go caches of Magrathea are below `PRJ_ROOT`. Thus each new worktree
   downloads all Go modules again (118 modules) and compiles all packages. On the host the first `go test` in a new
   worktree took 58 s (download and compile, no test), against 6 s with a full cache. The caches of one worktree
   are 1.5 GB. The Go caches are safe to share (they
   are content-addressed). A project can share them (for example `GOMODCACHE` in the main checkout); happiest
   cannot, because the devshell sets them. Recommendation: a note for Magrathea (07), not a change of happiest.
4. **One `env.sh` for each pod.** A new load replaces the environment for all later commands of the session, also
   for its sub-agents. While a load runs, a Bash command sees "still loading". This is correct for one task at a
   time (06: one session does its tasks in sequence).
5. **`.worktrees` and Syncthing.** `.git` and `.direnv` are not synced (`internal/stsync`), but `.worktrees` is not
   on the list yet. F6 must add it (06 says so already). The `.cache` of the main checkout is synced today; this is
   a separate point (the caches of Magrathea are large).

## Effect on ADRs and ideas

- ADR-0016 (Proposed): the condition "the spikes F0-1 to F0-5 pass" needs only F0-4 now.
- No idea changes.
