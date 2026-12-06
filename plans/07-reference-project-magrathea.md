# 07 – Reference project: Magrathea

Status: **draft** (2026-12-05). Magrathea (`~/temp/magrathea`, a management system for Nebula networks) is the first
project that the user wants to develop with happiest and the work funnel (06). This document lists what Magrathea
needs, what happiest gives, and the gaps.

The facts are from a read of both repositories on 2026-12-05. The agent did not build or run a part of Magrathea. The
numbers are from `origin/main` of Magrathea, commit `461cb731` (2026-12-05; `VERSION` 0.37.0, not released; the last
tag is `v0.36.0`). The numbers change each day: the VM tests grew from 39 to 50 in three days.

## Scope

Not in scope: KVM in a session pod. The NixOS VM tests of Magrathea need KVM, and gVisor has none. The build gate
sends these builds to build machines outside the cluster (02, "Build gate"; IDEA-0010; questions 43 to 49).

## What Magrathea needs

- **Tools.** A devshell from the flake (`.envrc`: `use flake`): Go, gopls, golangci-lint, buf, the pinned and
  patched Nebula, minisign. The devshell makes a link `third_party/nebula` and the caches (`.cache/`,
  approximately 1 GB) below the root of the checkout.
- **Checks.** `check` runs `nix flake check` with a maximum of 6 builds: 68 checks; 17 without KVM, and 51 with KVM
  (50 NixOS VM tests and the Android emulator). The largest VM needs 4 GB of memory. Some tests start a second
  QEMU with images of Debian, Ubuntu, Fedora and Alpine.
- **Android.** The SDK, the NDK, gomobile and Gradle come from Nix (unfree packages, accepted in the flake of
  Magrathea).
- **The network.** The Go module proxy, vuln.go.dev, github.com, cache.nixos.org, Google Maven, Maven Central, the
  Gradle plugin portal, the image hosts of Debian, Ubuntu, Fedora and Alpine, the private Gitea.
- **Only the user:** a push to `main`, tags, signatures with the offline keys, tests on phones, `fuzz-long`,
  `vm-test chaos`.

## Fit

| Need | Result | Note |
|------|--------|------|
| The devshell through `.envrc` in the workspace root | Works as designed | To check: `direnv export` runs the start hooks of the devshell |
| The devshell in the worktree of a task | Gap 7 | |
| `go test`, gopls, the linter, `gen-proto` in the session | Works as designed | Needs open egress (question 13) |
| The 17 checks without KVM, the Android build | Works in the Nix builder; sizes: gap 2 | The builder has no Nix sandbox (question 39); the checks of Magrathea expect it |
| The 50 NixOS VM tests, `vm-test <name>` | Works with the build gate | The entry of the gate has `kvm` and `nixos-test` |
| The check `android-emulator` | Works with the build gate, not tested | Magrathea did not test it at nixbuild.net; the SDK is approximately 2 GB to upload |
| `check-remote` of Magrathea | Not necessary | It needs the SSH key of the user; the gate replaces it |
| The flake input `git+ssh://gitea@…` | Gap 1 | |
| The memory and the disk of a session, the builder, the store | Gap 2 | |
| Sync with the laptop | Gap 3 | |
| The branches of the tasks | Solved in 06: `happiest/<task ID>` | The push filter stays |
| Release branches (`release-0.35`), cherry-picks | Gap 8 | |
| The review skills (`.claude/skills`) | Gap 9 | |
| An APK for a test on a phone; screenshots of the GUI review | Gap 10 | |
| `fuzz-long` (11 hours), `vm-test chaos` | The user, by the rule of Magrathea | A task of the role `human` (06) |
| Signatures, tags, the push to `main`, phones | Only the user | Tasks of the role `human`, with a result |
| The check `tested-records` (each "tested on a phone" needs a row in plan 14) | Works with a follow-up task | The result of the `human` task goes into the file on a task branch |
| The presentation (`docs/presentation/build.sh`) | Not available | It needs LibreOffice of the host |
| Release 0.38: the hosting on GitHub, a check of each change there | Gap 11 | |
| Release 0.39: a Mac as a Nix builder and as a test host | Gap 12 | |

## Gaps in happiest

1. **The SSH user of a git host.** The launcher changes `https://<host>/`, `git@<host>:` and `ssh://git@<host>/` to
   the route of the proxy. Magrathea has a flake input with the user `gitea@`. On the laptop Nix finds the source
   in the store and does not fetch. A new store of happiest has no such path: the evaluation of this check fails.
   Fix: an SSH user for each host in `gitHosts`. To check: the git fetcher of Nix reads the `GIT_CONFIG_*`
   variables.
2. **Sizes for one workspace.** The defaults are 2 CPU and 4 GiB for a session, 4 GiB for the builder, 50 GiB for
   the store, 10 GiB for a workspace, and a quota of 4 CPU and 12 GiB for the namespace. Magrathea evaluates 68
   checks, runs Gradle and 6 builds at the same time. With the funnel, 2 to 4 sessions run at the same time, each
   worktree has caches of 1 GB, and the container `funnel` and its PVC count too. Fix: sizes for each workspace (or
   for each user) in the manifest, and measured values from the first full check.
3. **The ignore list of Syncthing** has only `.git` and `.direnv`. Add `.cache`, `result`, `dist` and `.w`,
   or read a list from the workspace.
4. **The limit of builds at the gate.** `--max-jobs 6` does not limit remote builds: 51 builds go to the gate at the
   same time. The limit of the gate sets the cost and the queue. 02 specifies a limit for each user; some sessions
   share it.
5. **Uploads.** Without `builders-use-substitutes`, the builder uploads each closure to the build machine, also the
   Android SDK and the images of the other distributions. Set it in the entry of the gate.
6. **Long runs.** No gap. A session pod has no time limit (`activeDeadlineSeconds` is not set; 02, "Session
   pod"). A session of the funnel can thus run for hours.
7. **The environment of a worktree.** The session loads the environment of its start directory once. In a new
   worktree the link `third_party/nebula` is not there: `go build` fails. The devshell commands are those of the
   start directory, not of the task branch. Fix: 06, "Code" (`happiest-env-load` in the worktree for each task);
   spike F0-5. Each worktree gets its own caches and its own GC root: delete the worktree when its task is on
   `main`. Closed by step F6 (2026-12-06): the command `setup` of `next_item` makes the worktree in `.w/<task ID>`,
   the brief loads its environment, and the verifier deletes it after the integration (`cleanup`).
8. **Release branches.** A patch release of Magrathea is a branch `release-<major>.<minor>` with cherry-picks. The
   push filter refuses this name. Fix in 06: a task has a `base` and a `target`; the integration branch of a
   release is `happiest/release-0.35`; the user moves it to `release-0.35`. The integration keeps one commit for
   each task (a rebase), because a cherry-pick needs it.
9. **The review skills.** `security-round` and `gui-review` start 5 sub-agents with the Agent tool, ask the user
   with `AskUserQuestion` (not in a happiest session), take the next free ID from a file, and write plan 30 and the
   questions file. One prompt has a fixed path of the laptop. Fix: tasks of step F7 that change the skills (IDs from
   the service, `ask`, no fixed path); a role that can make findings (`spec`, or a new role `reviewer`); spike F0-1
   checks the sub-agents. `gui-review` builds a gallery with Chromium in a Nix build: not tested in the builder.
10. **Artefacts for the user.** The user needs the APK for a test on a phone, and the gallery of a GUI review. They
    are in the Nix store of the cluster or in the workspace. Fix: a directory of the workspace that Syncthing does
    not ignore, or the download of the Happier app. To decide at step F7.
11. **GitHub (release 0.38 of Magrathea).** The repository moves to GitHub; the Gitea goes away. Gap 1 then changes.
    GitHub runs the fast checks; the full `check` stays "on the machine of the owner before a push". In happiest
    this is the `integration` check of 06.
12. **A Mac (release 0.39 of Magrathea).** The plan of Magrathea uses a Mac of the user as a Nix builder
    (`aarch64-darwin`) and as a test host over SSH. The build gate has only machines for `kvm`, and a session has
    no SSH. happiest has no place for this now. The user decided: not now (question 64).

Gap 7 and the entry `.w` of gap 3 go to step F6 of 04. Gaps 1, 2, the other parts of 3, and 8 to 10 go to
step F7. Gaps 4 and 5 go to the build gate (04, phase 2). Gap 6 needs no work. Gap 11 changes gap 1 when Magrathea
moves to GitHub. Gap 12 has no step (question 64).

## The process of Magrathea today

| Artefact | Where | Count | ID |
|----------|-------|-------|----|
| Plans | `plans/NN-….md` | 48 | Two digits |
| Questions | `plans/06-open-questions.md` (1355 lines) | 390, one open | A number, never used again |
| ADRs | `adr/` | 77 | `ADR-NNNN` |
| Ideas | `ideas/` | 39 | `IDEA-NNNN` |
| Findings of reviews | `plans/30-security-fixes.md` | 195 | `F…`, `M-…`, `E-…`, `S-…`; reviewers use `A-…` to `E-…` in a round |
| Security rounds | A section of plan 30; the report is not in git | 6 | `SR-YYYY-MM-DD` |
| Releases | `VERSION`, tags, release branches | 49 tags in 14 days | Semver |

- The flow starts with an idea or a request. The agent writes a plan and questions with options and a
  recommendation. The user answers in batches. Then the agent implements step by step: a test first, the code and
  the documentation in one commit, a line `Tested: …`.
- The user decided almost all questions. The agent decided 9 of 390, in the "auto mode" of a security round (the
  release of a finding, by fixed rules). A small technical default has no question number: its count is not known.
- The questions are a part of the planning dialogue. On 2026-12-05 the user answered 35 questions in 40 minutes.
  The last security round made 14 findings and 14 fix commits in 25 minutes, without the user.
- Some sessions work on `main` at the same time, in one tree. Of the last 74 commits, 53 change the findings list
  or the questions file.
- The repository has no Stop hook and no "continue" mechanism.

## What the funnel does for Magrathea

Rules of its AGENTS.md that become a mechanism (06):

| Rule today | Mechanism |
|------------|-----------|
| "Do not renumber the questions" | The service gives the IDs |
| "Each question must stand alone and give a recommendation" | A question needs options and a guess |
| "Record the answers immediately, then commit the batch" | One commit for each operation |
| "Stop only for open questions… start the next step at once" | The Stop hook and `next_item` |
| "`Tested: …` in the commit message" | `submit` needs the summary of the tests |
| "A bug fix includes a failing test first" | A check of the verifier |
| "Agents do not push to `main`, tag or sign" | The push filter of the proxy (question 37); tasks of the role `human` |
| Sessions in parallel on `main` | Leases, one worktree for each task, the integration branch |
| The roadmap as phases and release sections of a file | Releases as items, with an order and a Definition of Done |

"Decide small technical defaults yourself, and tell the user" can become a question that does not block. This
makes a new stream of questions (06, "Risks").

Rules that stay conventions: ASD-STE100, the line length, the design priorities, the documentation in the same
commit, Conventional Commits, "do not weaken the sandbox".

## What does not fit, and the answer of 06

- **Plans** are long documents that questions and ADRs cite by section. They stay files in the project repository;
  a task of the role `spec` changes them (question 51).
- **Review rounds** make a batch of findings in minutes: a parent task with child tasks of the kind `finding`. With
  one branch, one verifier and one integration for each finding, a round is slower than today. A project can set
  that a parent task with its children is one unit of work, with one branch. To decide at step F7.
- **Registers.** Each fix of a finding changes one line of plan 30 today. On task branches these lines cause a
  conflict at almost each integration. The state of a finding and the answer to a question must be state of the
  service (the user, question 63).
- **Releases.** Gap 8, and 06, "Releases and the roadmap": a release is an item with a Definition of Done. The
  last steps (the release branch, the tag, the signature, the push) are one task of the role `human`, the release
  task. The tasks that each release of Magrathea needs (`VERSION`, the README status, the upgrade test) are
  template tasks of the project. With 49 tags in 14 days, the user gets some release tasks each day.
- **Old IDs** ("question 271", `S-47`) are in some hundred commit messages, in code and in test names. They stay
  the names of entries in the history files. An item gets an alias only when an old entry is imported. New numbers
  continue after the old ones.
- **`doc/` of Magrathea must not refer to plans, ADRs or questions.** The publish step writes to a directory that
  the project sets, not into `doc/`.

## Changes in the Magrathea repository

The AGENTS.md of Magrathea says: put each question into `plans/06-open-questions.md`, commit on `main`, take the
next finding number from plan 30. A session with a role gets this file and the brief of the role. The two must
agree. Thus the first use needs changes in Magrathea, as tasks of step F7:

- AGENTS.md: the sections "Open questions", "Flow of the work" and "Git".
- The two skills (gap 9), and `release/README.md` (gap 8).
- The registers: the questions file and plan 30 stop at their last number.

This changes the process of another project. The user agreed (question 63, 2026-12-05).

## The first use (04, step F7)

1. A workspace `magrathea` with the sizes of gap 2, on the list `buildWorkspaces`.
2. The backend entries of the roles in Happier, and the configuration of the project (06, "Configuration"): the
   roles with their backend IDs and limits, the ID formats, the checks of 06, the integration method (rebase), the
   subjects that make a question blocking, the template tasks of a release, the directory for the publish step.
3. The limits of the model requests in the manifest (02, "Limits"). The credential kind stays `subscription`
   (ADR-0018).
4. The changes in the Magrathea repository (above).
5. No import of the old registers at first. The 390 questions and the 195 findings stay in their files as history.
   Exception: the open question and the open findings become items, with the old ID as an alias.
6. A session with the role `spec` makes the next release and the open work (the next plan steps) as tasks of this
   release. The user makes the release active.
7. Exit test:
   - The dispatcher starts the implementer and the verifier sessions; the user starts none.
   - One implementer session completes two tasks in sequence without a message of the user.
   - A blocking question parks the first task, and the session takes the second task.
   - The user gets a notification, and answers in a session with the role `inbox`. The parked task continues
     without a message of the user.
   - A verifier session rejects one task with a finding, and the implementer takes the task again.
   - The `submit` check of one task is a named VM test through the build gate.
   - One task changes code and `doc/`, and the checks `tested-records` and `gen-up-to-date` pass.
   - Two tasks that change the same file reach the integration branch.
   - A finding and an answer are items of the service; no task branch changes plan 30 or the questions file.
   - One full `check` runs as an `integration` task; record the time and the CPU hours.
   - One review round with sub-agents makes findings as tasks.
   - One release goes from `active` to `complete` by its Definition of Done. The user completes the release task
     with the tag. The template tasks of the release exist.
