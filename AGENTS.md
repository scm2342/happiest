# AGENTS.md

Instructions for AI agents (and humans) who work in this repository.

## Project

happiest runs coding agents (first: Claude Code) in a central place. The user controls them through
[Happier](https://happier.dev) from more than one device. The agents continue to work when the user is offline.
The target is the k3s cluster on dc1 (`~/nixos-config`), in the pattern of agentbot (`agentbot`):
the Happier daemon in the cluster, one gVisor pod for each session, the model through the agent gateway
(ADR-0008, Proposed). kagent can become the runtime later; keep the seam of ADR-0009.

**Status: Phase 0 (spikes).** Done: the adapter `claude-agent-acp` on the host (S0-1), and the life cycle of a
session under gVisor with podman (S0-2, the local backend of ADR-0007). Next: K0-1 (the Happier daemon in a pod) and
K0-2 (the launcher and a VM test with k3s); questions 10 to 16 of plan 05 are open.

## Layout

| Path | Content |
|------|---------|
| `plans/` | The current design. `plans/README.md` lists the documents. |
| `plans/05-open-questions.md` | Questions without a decision. Decided questions are struck through, with the decision. |
| `plans/spikes/` | The results of the spikes (template: `plans/spikes/template.md`). |
| `adr/` | Architecture Decision Records (ADR-0001). |
| `ideas/` | Ideas for a later time (ADR-0006). |
| `bin/` | `happier-claude-sandbox`: the podman local backend (ADR-0007, superseded; question 15). |
| `image/` | The container image of the local backend (`Containerfile`) with the pinned adapter. |
| `test/` | Test scripts: the ACP test client, the loopback MCP server, the wrapper test, the smoke and container tests. |
| `nix/` | Flake modules (packages, devshell, checks), VM tests (`nix/tests/`), the git hook. |
| `README.md` | The entry point: what happiest is, the honest status, how to use it. |

## Writing rules

- Write plans, ADRs, ideas and spikes in **ASD-STE100 Simplified Technical English** (ADR-0002). The rules are in
  `plans/README.md`. Technical names and code are permitted.
- Prose lines have a maximum of 120 characters (tables can be longer).
- Refer to other documents by number (for example, "refer to 02") or by ADR number.

## Design rules

- Isolation of the agent is the main reason for this project. Do not weaken the sandbox of a session for ease of
  use without the agreement of the user. Write each conflict down.
- Use Happier as it is. Prefer its public extension points (custom ACP backends) to a fork or a patch.
- Follow the patterns of the agent platform on dc1 (agentbot, `~/nixos-config`): no secret in a sandbox, the
  gateway as the only way out, images from Nix, `lib.mkK3sManifest`, Secrets out of band. A change to
  `~/nixos-config` (an addon, a role) is a separate commit there; tell the user.
- Only the launcher knows the runtime (ADR-0009). When a step adds a dependency that kagent cannot give, add it to
  the table "kagent fit" in 02.
- Do not change core concepts or requirements without the agreement of the user.

## How we work

### Decisions

- A decision goes into the plans. An important decision also gets an ADR.
- Do not change the decision of an **Accepted** ADR. Write a new ADR, and set the old one to "Superseded by …".
  A **Proposed** ADR can change.
- Each new ADR has the section "Related ideas" (ADR-0006).
- When a question is decided, strike it through in `plans/05-open-questions.md` and add the decision and a
  reference. Do not renumber the questions.

### Open questions

- Put each unclear point into `plans/05-open-questions.md`, with the document that has the context.
- Ask the user in **batches, phase by phase**, in the order of the roadmap (plan 04). Each question must stand
  alone and give a recommendation.
- Decide small technical defaults yourself, write them into the plans, and tell the user.
- Record the answers immediately, then commit the batch.

### Flow of the work

- When a step is done, start the next step of the current plan at once. Stop only for open questions whose answer
  changes the next step, or for actions that only the user can do (logins, tokens, tests outside the sandbox,
  hosts). A push is not a reason to stop: the user does it later.
- Report the progress in short notes on the way; give a full summary at a real stop.

### Ideas

- Put possible later work into `ideas/` (template: `ideas/template.md`). Do not put it into the plans.
- Ideas must not change a decision implicitly. Flag the relation in the ADR and in the idea (ADR-0006).

### Testing

- `nix develop` (or direnv with `.envrc`: `direnv allow`) gives the devshell (Node, shellcheck, gVisor). The caches
  are in `.cache/` (ignored by git), so that the tools also operate in the sandbox. Commands:
  `check` (all checks, also the VM tests; the log in `.cache/check/`), `check-status` (the progress of the
  running or last check), `vm-test <name>` (one VM test), `install-adapter` (the pinned adapter into
  `.cache/adapter`), `smoke-host` (the adapter on the host with the login of the user; uses Claude turns),
  `container-test` (the real container tests; the user runs it outside the sandbox), `install-hooks` (pre-push hook
  that runs `check`).
- Run the devshell commands through `nix develop -c <command>` in a shell that may be older than the flake (for
  example the shell of an agent session). Else an old version of a command runs.
- Nix sees only the files that git tracks. Run `git add` on new files before `check`.
- The test plan is `plans/03-testing.md`. Tests that need containers, user namespaces or root run in NixOS VM
  tests (ADR-0004).
- Do not weaken the sandbox (for example, nono) to run tests. The Nix daemon runs the VM tests:
  `nix build -L .#checks.x86_64-linux.<test>` or `nix flake check -L`.
- Print diagnostic data into the test log. The log is the only output of a VM test.
- Write the tests that ran into the commit message (`Tested: …`). A bug fix includes a failing test first.
- `smoke-host` and `container-test` use Claude turns of the user. Run `smoke-host` only when the adapter or the
  ACP client changes. Agents do not run `container-test` (it needs podman outside the sandbox).

### Git

- There is no remote and no CI server yet (ADR-0005). Commit on `main`. Agents do not push.
- One commit for each logical change. The subject says what was decided or changed; the body lists the question
  numbers or ADRs.
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/):
  `<type>(<scope>): <subject>`. Types: `feat`, `fix`, `docs` (also plans, ADRs, decisions), `test`, `refactor`,
  `perf`, `build` (Nix, image), `chore`. Scopes, for example: `wrapper`, `image`, `test`, `nix`, `plans`.
- Do not commit temporary reports or test results unless the user asks.

## Implementation

- Go for the software of happiest (ADR-0010): one module, static binaries without cgo. New test tools in Go too.
- Upstream programs keep their language: `claude-agent-acp` and the Happier CLI (TypeScript, Node in the images).
- The podman local backend is Bash (`bin/happier-claude-sandbox`); the Nix package runs shellcheck on it. The older
  test tools are Node scripts without dependencies (`test/*.mjs`) until a step replaces them.
- Nix flake with flake-parts and devshell (ADR-0003). Linux only.
- The adapter version is pinned in `nix/devshells.nix` (`adapterVersion`) and `image/Containerfile`
  (`ADAPTER_VERSION`). Change both together.
