# 07 – Reference project: Magrathea

Status: **draft** (2026-12-05; updated 2026-12-20). Magrathea (a management system for
Nebula networks) was the first project that the user wanted to develop with happiest and the work funnel (06). The
user decided on 2026-12-20 (question 90): Hotblack is the first project (08), and Magrathea is the second
(04, step F7). This document lists what Magrathea needs, what happiest gives, and the gaps.

The facts are from a read of both repositories on 2026-12-05. The agent did not build or run a part of Magrathea. The
numbers are from `origin/main` of Magrathea, commit `461cb731` (2026-12-05; `VERSION` 0.37.0, not released; the last
tag is `v0.36.0`). The numbers change each day: the VM tests grew from 39 to 50 in three days.

An agent of the Magrathea repository gave new facts on 2026-12-19 (`main` at commit `d25a2603`; `VERSION` 0.51.0,
not tagged; the last tag is `v0.50.0`). The text with the date 2026-12-19 uses these facts. The agent of happiest
did not check them. The repository of Magrathea is now on GitHub (`github.com/scm2342/magrathea`, public).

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
  On 2026-12-19: 62 VM tests. One full `check` makes 1517 builds and takes 84 minutes on the laptop. Each change of
  `README.md`, `doc/` or `mobile/` changes the source of all VM tests: the check then builds all of them again.
- **Checks outside `check`** (2026-12-19). The slow checks `k8s-https` and `chaos`. The platform checks: `check-bsd`
  (OpenBSD and FreeBSD in VMs with KVM), `check-windows` (the Go tests in a Windows VM; the ISO is from the owner
  and is not in git), `check-darwin` and `darwin-level-b` (the Mac of the owner, over SSH). A release runs the
  platform checks.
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
| The flake input `git+ssh://gitea@…` | No such input now (2026-12-19) | Gap 1 stays for a project on a Gitea host (08) |
| The memory and the disk of a session, the builder, the store | Gap 2 | |
| Sync with the laptop | Gap 3 | |
| The branches of the tasks | Solved in 06: `happiest/<task ID>` | The push filter stays |
| Release branches (`release-0.35`), cherry-picks | Gap 8 | |
| The review skills (`.claude/skills`) | Gap 9 | |
| An APK for a test on a phone; screenshots of the GUI review | Gap 10 | |
| `fuzz-long` (11 hours), `vm-test chaos` | The user, by the rule of Magrathea | A task of the role `human` (06) |
| Signatures, tags, the push to `main`, phones | Only the user | Tasks of the role `human`, with a result |
| The check `tested-records` (each "tested on a phone" needs a row in plan 14) | Works with a follow-up task | The result of the `human` task goes into the file on a task branch |
| The presentation (`docs/presentation/build.sh`) | A Nix build (2026-12-19), not tested in the builder | `legacyPackages.<system>.presentation` has python-pptx, LibreOffice and the fonts; each release changes the slides |
| The platform checks `check-bsd`, `check-windows`, `check-darwin`, `darwin-level-b` | `check-bsd`: the build gate, not tested. The others: only the user | The Windows ISO and the Mac are of the owner; a part of the release task |
| The hosting on GitHub, a check of each change there (from release 0.38) | Gap 11 | In use on 2026-12-19 |
| A Mac as a Nix builder and as a test host (from release 0.39) | Gap 12 | In use on 2026-12-19 |

## Gaps in happiest

1. **The SSH user of a git host.** The launcher changes `https://<host>/`, `git@<host>:` and `ssh://git@<host>/` to
   the route of the proxy. Magrathea has a flake input with the user `gitea@`. On the laptop Nix finds the source
   in the store and does not fetch. A new store of happiest has no such path: the evaluation of this check fails.
   Fix: an SSH user for each host in `gitHosts`. To check: the git fetcher of Nix reads the `GIT_CONFIG_*`
   variables.
   Built 2026-12-30: `sshUser` (question 106).
   Update 2026-12-19: Magrathea has no Gitea input now, and its repository is on GitHub. The gap stays for a
   project on a Gitea host: the remote of Hotblack has the form `gitea@<host>:<owner>/hotblack.git` (08).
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
    In use on 2026-12-19: GitHub Actions runs the fast checks, and a pre-push hook runs the full `check` on the
    machine of the owner.
12. **A Mac (release 0.39 of Magrathea).** The plan of Magrathea uses a Mac of the user as a Nix builder
    (`aarch64-darwin`) and as a test host over SSH. The build gate has only machines for `kvm`, and a session has
    no SSH. happiest has no place for this now. The user decided: not now (question 64).
    In use on 2026-12-19: the Mac is a remote Nix builder and a test host (`check-darwin`, `darwin-level-b`), and
    macOS is a supported device from release 0.39. Question 64 stays. The Mac checks are a part of the release task
    of the user ("The practice on 2026-12-19", "Releases").

Gap 7 and the entry `.w` of gap 3 go to step F6 of 04. Gaps 1, 2, the other parts of 3, and 8 to 10 go to
step F7. Gaps 4 and 5 go to the build gate (04, phase 2). Gap 6 needs no work. Gap 11 changes gap 1 when Magrathea
moves to GitHub. Gap 12 has no step (question 64).

## The process of Magrathea today

| Artefact | Where | 2026-12-05 | 2026-12-19 | ID |
|----------|-------|------------|------------|----|
| Plans | `plans/NN-….md` | 48 | 60 | Two digits |
| Questions | `plans/06-open-questions.md` | 390, one open; 1355 lines | 521; 2003 lines | A number, never used again |
| ADRs | `adr/` | 77 | 93 | `ADR-NNNN` |
| Ideas | `ideas/` | 39 | 55 | `IDEA-NNNN` |
| Findings of reviews | `plans/30-security-fixes.md` | 195 | Approximately 474; the last ID is `S-462` | `F…`, `M-…`, `E-…`, `S-…`; reviewers use `A-…` to `E-…` in a round |
| Security rounds | A section of plan 30; the report is not in git | 6 | 22 | `SR-YYYY-MM-DD` |
| Releases | `VERSION`, tags, release branches | 49 tags in 14 days | 67 tags in 26 days; 26 release branches | Semver |
| VM tests | `nix/tests/*.nix` | 50 | 62 | |
| Commits | | Approximately 67 each day | Approximately 61 each day (859 in 14 days) | |
| Questions that the agent decided | | 9 | 24 or more | |

- The flow starts with an idea or a request. The agent writes a plan and questions with options and a
  recommendation. The user answers in batches. Then the agent implements step by step: a test first, the code and
  the documentation in one commit, a line `Tested: …`.
- The user decided almost all questions. The agent decided 9 of 390, in the "auto mode" of a security round (the
  release of a finding, by fixed rules). A small technical default has no question number: its count is not known.
- The questions are a part of the planning dialogue. On 2026-12-05 the user answered 35 questions in 40 minutes.
  The last security round made 14 findings and 14 fix commits in 25 minutes, without the user.
- Some sessions work on `main` at the same time, in one tree. Of the last 74 commits, 53 change the findings list
  or the questions file.
- On 2026-12-05 the repository had no Stop hook and no "continue" mechanism. This changed: refer to the next
  section.

## The practice on 2026-12-19, and the funnel

The practice of Magrathea changed in two weeks. Each item gives the practice, and the consequence for the funnel.
Hotblack uses the same work setup (08): the items also apply there.

- **A Stop hook.** Magrathea has a local Stop hook (`.claude/hooks/stop-gate.local.py`, not in git). The last line
  of each final message is `[hold]` (a real stop) or `[ready]` (the next step has a name). After `[ready]`, the user
  has 30 seconds to type; then the hook tells Claude to continue. After 3 stops without a marker, the stop goes
  through. Sessions also use `ScheduleWakeup` and `/loop` to wait for a check. Consequence: the hooks of 06 replace
  this hook. The AGENTS.md of the project must not ask for the markers in a session with a role.
- **Parallel work.** One main session works on `main`. It starts sub-agents with the Agent tool, each in its own
  worktree (`isolation: worktree`). It reads their commits, runs the tests, and puts each commit onto `main` with a
  cherry-pick. Each finding or logical change is one commit, and the integration keeps these commits.
  Consequence: the integration of `happiest-task` makes one commit for each task (a squash). A task with more than
  one finding loses the rule "one commit for each finding". Question 87.
- **Who verifies.** The session that implements also verifies. An independent read comes only from the skills:
  `security-round` (5 reviewer sub-agents; the main session then checks each finding against the code) and
  `gui-review`. Consequence: the verifier of the funnel is a new cost for each task. It is also a gain: the check
  of a security round rejects a part of the findings of the reviewers.
- **Auto mode.** The user sets "auto mode" for a session. The agent then decides more: the release of each finding
  of a security round (by the rules of the skill), the order of small work, small technical defaults. It records
  each one as "decision by the agent (auto mode)". Consequence: 06 goes the other way (a question that does not
  block, thus more items in the inbox). Question 86.
- **Rules outside the repository.** The user gave many rules in the conversation. The agent keeps them in the
  memory files of Claude Code on the laptop (36 files), not in git. A session in a pod has none of them. Refer to
  "Changes in the Magrathea repository".
- **Checks.** The `submit` level of today: `go test` of the changed packages; the parity test of `internal/mcp`;
  golangci-lint for Linux, for `GOOS=windows` and with the build tag `magrathea_agent`; `go vet` for darwin,
  openbsd and freebsd; the VM tests that the change touches, one at a time. The full `check` runs only before a
  release (a rule of the user). 06 runs the `integration` check also after a number of integrations and once each
  day. Question 84.
- **Tests that fail under load.** The full check sometimes fails because of the load: `TestStopDuringLongPoll` (a
  time limit), an ANR of the Android emulator. The agent then runs the test alone and decides between "load" and
  "bug". Consequence: a `check` task needs this judgment or a rule. Question 85.
- **A bug that the check finds.** The check of 2026-12-19 found a race (`S-462`). The practice: a new finding, a
  failing test first, a fix commit, then a new full check. In the funnel this is a new task of the release, and the
  release goes back to `active` (06 has this).
- **Releases.** Approximately one release each day (0.38 to 0.51 in 14 days), and patch releases on branches. The
  release commit changes more files than this document said: `README.md` (the status), `CHANGELOG.md`, the status
  paragraph of `AGENTS.md`, plan 05 (the roadmap), plan 14 (the record of the VM tests), and the slides (`build.py`,
  the `.odp` and the `.pdf`, checked page by page). Before the release: `update-vulndb`. After the tag: the
  `VERSION` of the next release, and the upgrade test from the new tag. The user does `release sign` (the signed
  release, the APK, the apt and dnf repositories), the tag, the push, and the platform checks on the release commit.
  `release sign` and the check `tested-records` read the tables of plan 14: a template task must not change their
  format.
- **No tests by hand.** The user decided on 2026-12-19: no tests by hand for a release, only in exceptional cases.
  Automate the test, or mark the part "not tested". Consequence: fewer tasks of the role `human`. A session with
  the role `spec` does not make a "test by hand" task for each release. There is no such template task.
- **Registers.** A security round is larger now (`S-431` to `S-461` in one round). It writes a section into plan 30,
  one question for each release decision, one fix commit for each finding, then one commit that marks the findings.
  Consequence: as before (question 63); the skill `security-round` must change (gap 9).
- **Skills.** `security-round` has an auto mode that does not use `AskUserQuestion`: gap 9 is smaller there. The
  rest of gap 9 stays. The skills ask for the model `fable` for the reviewer sub-agents. Question 88.
- **Socket paths.** Not done: `internal/agent/connlimit_test.go` still makes its sockets in `t.TempDir()`
  (question 83). It stays a task of step F7.
- **The build gate.** `check-remote` of Magrathea is not measured. The first run on a remote store stopped at a
  limit of 32 vCPUs. Gaps 4 and 5 stay.
- **No change:** ASD-STE100 and 120 characters; Conventional Commits; a failing test first; `Tested: …`; the
  documentation in the same commit; no push, tag or signature by an agent; `nix develop -c <command>`; `git add`
  before a Nix build; the decision rules. The `doc/` directory has no history and no references to plans, ADRs or
  questions; the publish step respects this.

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
- The rules of the user that are only in the memory files of Claude Code on the laptop (2026-12-19). They go into
  the AGENTS.md of Magrathea before the first use:
  - Never run `fuzz-long` or `vm-test chaos`, and do not recommend them before release 1.0.
  - Heavy VM tests run one at a time.
  - The full check runs only before a release, not after each step.
  - Before the full check: `go test` of the changed packages and the parity test of `internal/mcp`.
  - Tests are hermetic: no test uses the Magrathea agent of the host.
  - No tests by hand for a release, only in exceptional cases.
  - Examine the suggestions of a report on their merits; decline or defer with a reason.
  - Update the slides in each release.
- Two rules of the laptop are not necessary in the funnel: "commit with explicit paths" (each task has its own
  worktree) and "ignore the false messages of the nono hook" (a pod uses gVisor).

This changes the process of another project. The user agreed (question 63, 2026-12-05).

## The first use (04, step F7)

1. A workspace `magrathea` with the sizes of gap 2, on the list `buildWorkspaces`.
2. The backend entries of the roles in Happier, and the configuration of the project (06, "Configuration"): the
   roles with their backend IDs and limits, the ID formats, the checks of 06, the integration method (question 87), the
   subjects that make a question blocking, the template tasks of a release, the directory for the publish step.
3. The limits of the model requests in the manifest (02, "Limits"). The credential kind stays `subscription`
   (ADR-0018).
4. The changes in the Magrathea repository (above).
5. No import of the old registers at first. The questions and the findings (521 and approximately 474 on
   2026-12-19) stay in their files as history.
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
