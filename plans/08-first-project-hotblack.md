# 08 – The first project: Hotblack

Status: **draft** (2026-12-20). Hotblack coordinates disruptions in a fleet of hosts, for
example the reboot after an unattended update. The user decided on 2026-12-20 (question 90): Hotblack is the first
project that the user develops with happiest and the work funnel (06), from its Phase 1. Magrathea (07) is the
second project.

The facts are from a read of the Hotblack repository on 2026-12-20 (`main` at commit `d4a9d71`, 38 commits). The
agent did not build or run a part of Hotblack. The instance is the single-host instance (09).

## Why Hotblack is first

- It is small: 38 commits, one binary with only `hotblack version`, one VM test (a spike). Phase 1 starts the code.
- Its registers are small: 51 questions, all decided; no list of findings. No task branch conflicts on them yet.
- It has no Android build, no Mac, no Windows VM and no phone. Each check is a Go check or a NixOS VM test.
- Its flake has only public inputs (nixpkgs, flake-parts, devshell).
- Its work setup is a copy of the setup of Magrathea. Thus each result is also a result for Magrathea (07, "The
  practice on 2026-12-19").

## What Hotblack needs

- **Tools.** A devshell from the flake (`.envrc`): Go, gopls, golangci-lint, govulncheck, minisign. The Go caches
  are in `.cache/` below the root of the checkout.
- **Checks.** `check` runs all checks with a maximum of 6 builds: the Go tests with `go vet`, golangci-lint,
  govulncheck with a pinned database, and the VM tests. Phase 1 adds VM tests with a real reboot, for each system
  family that has a VM image (NixOS; Debian and Ubuntu; one RPM family). `vm-test <name>` runs one VM test.
- **The network.** The Go module proxy, github.com, cache.nixos.org, the image hosts of the other distributions,
  the private Gitea instance of the user.
- **The presentation.** A Nix build (`legacyPackages.<system>.presentation`). Each release changes the slides.
- **Only the user:** a push to `main`, tags, `release sign`, the release keys, the move of the repository to GitHub.

## Fit

| Need | Result | Note |
|------|--------|------|
| The devshell through `.envrc`, also in the worktree of a task | Works as designed (step F6) | Not tested with Hotblack |
| `go test`, gopls, the linter in the session | Works as designed | Needs open egress (question 13) |
| The checks without KVM | Through the build gate to the Nix daemon of the host (09) | With the sandbox of Nix; question 39 does not apply |
| The VM tests, `vm-test <name>` | Through the build gate (09) | The host has KVM; an overflow goes to EC2 through nixda |
| A VM test with an image of another distribution | Through the build gate | The image is a fixed-output derivation; the host or the worker fetches it |
| `check-remote` of Hotblack | Not necessary | The gate replaces it |
| The presentation | Through the build gate | A Nix build; not tested |
| The remote on a Gitea instance (`gitea@<host>:<owner>/hotblack.git`) | Gap 1 | |
| The stop gate (`[hold]`, `[ready]`) | Gap 2 | The hooks of 06 replace it |
| The workflow scripts (`.claude/workflows/`) | Not examined | Phase 1 does not need them |
| The release: the tag, `release sign`, the push | Only the user | The release task (06) |

## Gaps in happiest

1. **The SSH user of a git host** (07, gap 1). The launcher changes `git@<host>:` and `ssh://git@<host>/` to the
   route of the proxy. A Gitea instance has the SSH user `gitea`. Built 2026-12-30: `sshUser` in
   `gitHosts` (question 106). An instance without this setting uses the HTTPS address. A session pushes `happiest/…`
   branches with a token of Gitea (a saved secret, 02, "Git").
2. **The stop gate of the project.** The AGENTS.md of Hotblack tells each session to end its last message with
   `[hold]` or `[ready]`. The hook file is local and is not in a pod. A session with a role gets its stops from the
   hooks of 06. Fix: a change of the AGENTS.md (below).
3. **All builds through the gate** (question 92; 09). The gate sends only derivations that need `kvm` today.
4. **The integration keeps the commits** (question 87). Hotblack has the rule "one commit for each logical change",
   and the ID of a finding in the subject.
5. **The `integration` check only for a release** (question 84).
6. **Sizes.** Hotblack is small. The defaults of 02 are sufficient for the session and the workspace. The builder
   of the user builds nothing (gap 3): its memory can be small. Measure at the first use.

Gaps 1, 2, 4 and 5 go to step F10 of 04. Gap 3 goes to step F9.

## Changes in the Hotblack repository

The AGENTS.md of Hotblack and the brief of a role must agree (as 07, "Changes in the Magrathea repository"). The
user agreed for Magrathea (question 63); the same applies here (question 90). The changes are tasks of step F10:

- AGENTS.md, "Open questions": a new question goes to the service (`ask`), not into `plans/03-open-questions.md`.
  The file stops at question 51 and stays as history.
- AGENTS.md, "Flow of the work": no `[hold]` and `[ready]` in a session with a role. The rule stays for a session
  on the laptop.
- AGENTS.md, "Git": a session with a role commits on the branch of its task, not on `main`.
- The rules that the user gave to the sessions of Hotblack in the conversation, and that are only in the memory
  files of Claude Code on the laptop. A session on the laptop lists them, and they go into the AGENTS.md. Known
  from Magrathea (07): heavy VM tests run one at a time; the full check runs only before a release; no tests by
  hand; examine the suggestions of a report on their merits.
- Later (Phase 5 of Hotblack): the skill `security-round` of Magrathea comes to Hotblack. It then needs the changes
  of 07, gap 9.

## The configuration of the project

Defaults of the agent for `config/project.yaml` (06, "Configuration"). The user can change each one.

- **ID formats.** Tasks `T-<n>`. Questions continue after the file: the first is 52. Findings `S-<n>` (the format
  of the commit subjects of Hotblack), the first is 1.
- **Roles.** `spec`, `implementer`, `verifier`, `inbox`, `human`. `max_sessions`: 1 implementer and 1 verifier at
  first; 2 implementers after the first week without a fault of the funnel.
- **Checks.** `submit`: `go test` of the changed packages, `golangci-lint`, and the VM test that the task names.
  `approve`: the checks of the task and its acceptance criteria. `integration`: the full `check`, only for a
  release (question 84).
- **The integration method:** `rebase`, which keeps the commits of the branch (question 87).
- **Auto mode** (question 86): the subjects that an agent decides itself. At first only one: a small technical
  default that changes no format, no command and no document for users. The user adds subjects after the first
  week.
- **Models** (question 88): the list of each role has one model at first.
- **Subjects that make a question blocking** (question 62): a conflict between security and resilience (ADR-0002
  of Hotblack); a data format, a wire format or a trust anchor (the roadmap of Hotblack: "hard to change later");
  a change of a core concept or of a requirement; an action that only the user can do.
- **Template tasks of a release:** the status of `README.md`, the section of `CHANGELOG.md`, the slides, the
  roadmap (plan 02 of Hotblack), `update-vulndb` before the release, `VERSION` after the tag. No task "test by
  hand" (07).
- **The directory of the publish step:** not set. Step F8 is not necessary for the first use.

## Releases of the funnel and phases of Hotblack

Hotblack has no release before its Phase 5. In the funnel, a release is the unit with a target branch, a Definition
of Done and a release task of the user (06). Default of the agent:

- One release item of the funnel for each slice of a phase, not for each phase. Phase 1 has these slices in the
  roadmap of Hotblack: the host file and the detectors; a session without pledges; the commands; the unit and the
  NixOS module; the VM tests of the system families.
- The Definition of Done of a slice: its tasks are integrated, and the full `check` passed on the target branch.
- The release task of a slice: the user puts the target branch onto `main` and pushes. There is no tag and no
  signature before release 0.1.0 of Hotblack.
- A session with the role `spec` makes the slices and their tasks from the roadmap and the architecture (plans 02
  and 05 of Hotblack). The user makes a slice active.

Reason: with one release for the whole phase, `main` does not move for many days, and the user sees the result
late.

## The first use (04, step F10)

1. The single-host instance operates (09): a session from the phone, and a build through the gate.
2. A workspace `hotblack` with a clone from the git host of the project; the Gitea token as a saved secret.
3. `happiest-funnel init hotblack`, and the configuration above. The limits of the model requests (02, "Limits").
4. The changes in the Hotblack repository (above), made on the laptop before the first task.
5. A session with the role `spec` makes the first slice of Phase 1 and its tasks. The user makes it active.
6. Exit test:
   - The dispatcher starts the implementer and the verifier sessions; the user starts none.
   - One implementer session completes two tasks in sequence without a message of the user.
   - A blocking question parks the first task, and the session takes the second task.
   - The user gets a notification, and answers in a session with the role `inbox`. The parked task continues
     without a message of the user.
   - A verifier session rejects one task with a finding, and the implementer takes the task again.
   - The `submit` check of one task is a named VM test with a real reboot, through the build gate.
   - Two tasks that change the same file reach the target branch.
   - A question and its answer are items of the service; no task branch changes `plans/03-open-questions.md`.
   - One full `check` runs as an `integration` task; record the time, and the builds on the host and on EC2.
   - One slice goes from `active` to `complete` by its Definition of Done. The user completes the release task
     with the push to `main`.
   - A run of two hours needs no "continue" and no start of a session by the user (the exit of phase 3 in 04).
   - Spike F0-4 (04): how the app shows a turn that the Stop hook continues; the abort; a message during the turn.

Not in this exit test (they stay in the exit test of 07): a review round with sub-agents, a patch release on a
release branch, a result of a task of the role `human` that goes into a file.

## Open points

- The decisions of questions 84 to 88 are not built: the triggers of the `integration` check, the second run of a
  failed check, the auto mode, the method `rebase` that keeps the commits, the list of models of a role. They are
  work of step F10.
- The first run of the funnel with a real model. Until now, each test of steps F3 to F6 used a stub agent or a
  fake model. Expect faults of the briefs and of the hooks in the first days; record each one as a finding of
  happiest.
- The cost: the verifier is a second session for each task (07, "The practice on 2026-12-19"). Measure the model
  requests for each task in the first week.
