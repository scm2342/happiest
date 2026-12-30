# AGENTS.md

Instructions for AI agents (and humans) who work in this repository.

## Project

happiest runs coding agents (first: Claude Code) in a central place. The user controls them through
[Happier](https://happier.dev) from more than one device. The agents continue to work when the user is offline.
The target is k3s: the Happier daemon in the cluster, one gVisor pod for each session, the model, git and MCP
through `happiest-proxy` (ADR-0008, ADR-0012, Proposed). kagent can become the runtime later; keep the seam of
ADR-0009.

**The target changed on 2026-12-20** (questions 89 to 93 of `plans/05-open-questions.md`). The first development
used dc1, a cluster of a company, and its configuration repository `~/nixos-config`. Both are not available any
more: do not plan work there, and do not search for that repository. The user takes happiest private and makes it
open source (plan 04, "Publication"); happiest stays usable on a cluster with many users. The new target is one
NixOS host of the user, with nixda for the builds (plan 09). The first
project of the work funnel is Hotblack (plan 08); Magrathea (plan 07) is the second. `dc1` is the name of that first
cluster in the documents (not its real name). Text about dc1 is history.

**Status: Phase 0 (spikes).** Done: S0-1 (the adapter on the host), S0-2 (podman, deleted), K0-2 (the launcher, the
bridge and the proxy in Go, tested on k3s with gVisor in a VM), K0-1 (Happier in the daemon pod on dc1, a session from
the phone reaches the stub agent), K0-3 (a real Claude session on dc1 works, also the MCP tools of Happier). Built, not
on dc1 yet: `happiest setup`, `status`, `logout`, `remove`; a namespace for each user with an admission policy
(ADR-0014), the Claude token from a Happier saved secret, the portal (Keycloak); phase 1 of plan 04: git through the
proxy, environments (`.envrc`, a Nix builder for each user), metrics; phase 2 of plan 04: workspaces (one PVC each,
`happiest-workspace`), the list of MCP tools, the Claude configuration, limits, `update-adapter`. Syncthing
(`happiest-sync`). The build gate, step 1 (IDEA-0010; 02, "Build gate"): built and tested in the VM test
`build-gate`, off by default, not on dc1. The MCP tools of Happier (questions 38 and 69): a table in the proxy with
a check for each tool, all tools by default, built and tested in the VM, not on dc1. Next: deletion (questions 40
to 42), nixbuild.net for the build gate (step 2, the user), the test on dc1, the spike for question 39. Planned
(2026-12-05): the work funnel (plan 06, ADR-0016 Proposed, phase 3 of plan 04): work items, roles and questions
that do not block a session; the first project is Magrathea (plan 07); steps F1 (the core), F2 (the service in the
cluster, the second instance) and F3 (the dispatcher) are built, tested in the VM tests and on dc1
(`happiest-next`, ADR-0019 provisioning); step F4 (the hooks, `happiest-funnel-hook`) is built, tested in the VM
test `funnel-hooks` and deployed to dc1, not tested there with a project yet; step F5 (the inbox: batches of
answers, the tools `inbox` and `roadmap` for the role `inbox`) is built, tested in Go tests and deployed to dc1;
step F6 (a worktree for each task, the integration by the verifier: `happiest-task`) is built and tested in Go
tests and in the VM test `k3s`, not on dc1; the push of the integration, the fetch before new work and the push of an
approved release (ADR-0020, questions 104 to 109) are built; questions 50 to 83 are decided (ADR-0018 is the model
credential, after ADR-0011 and ADR-0017). Open questions: 46 and 47. Next (2026-12-20): step F9 (the single-host
instance, plan 09), then step F10 (Hotblack, plan 08).
- The configuration of the host is not in this repository, and it has its own rules. A deploy is an action of the
  user. Never connect to a host of the user.
- This repository becomes public. Keep the documents, the code comments and the commit messages general: no names
  or addresses of the hosts of the user, no paths of a home directory, no private git hosts, no hardware of the
  user, no network plans. Such data belong into the configuration of the operator.

## Layout

| Path | Content |
|------|---------|
| `plans/` | The current design. `plans/README.md` lists the documents. |
| `plans/05-open-questions.md` | Questions without a decision. Decided questions are struck through, with the decision. |
| `plans/06-work-funnel.md`, `plans/08-first-project-hotblack.md`, `plans/07-reference-project-magrathea.md` | The work funnel (ADR-0016), its first project (Hotblack) and its second (Magrathea). Steps F1 to F6 built (VM tests, Go tests), the rest planned. |
| `plans/09-single-host-instance.md` | The single-host instance: one NixOS host with k3s, happiest and nixda (step F9). |
| `plans/spikes/` | The results of the spikes (template: `plans/spikes/template.md`). |
| `adr/` | Architecture Decision Records (ADR-0001). |
| `ideas/` | Ideas for a later time (ADR-0006). |
| `cmd/` | Go programs: `happiest-launch`, `happiest-proxy`, `acp-bridge`, `happiest` (the CLI of the user: `setup`, `status`, `login`, `logout`, `remove`, `mirror-claude-config`); `happiest-nix` (the Nix builder, its forwarder, and the `ssh` of the build gate); `happiest-workspace`, `happiest-sync` (in the daemon pod); `happiest-funnel` (the work funnel: `serve`, `dispatch`, and the commands of the user); `happiest-task` (the git steps of a task in a session pod: worktree, integration); `happiest-funnel-hook` (the
hooks of Claude Code in the session image); test tools `acp-smoke`, `stub-agent`, `mcp-test-server`, `fake-anthropic`, `git-test-server`. |
| `internal/` | Go packages: `session` (names), `acp` (the MCP rewrite), `kube` (pods), `runtime` (the seam of ADR-0009) and `runtime/k8spod`, `proxy` (registry, `/mcp` and its tool list, `/model` and its limits, `/git`, reaper, the build gate), `metrics`, `nixfwd` (Nix client to builder, the client side of the build gate), `workspace`, `claudeconfig`, `stsync` (Syncthing), `bridge`, `launch`, `login` (Claude), `onboard` (`setup`, `status`, Happier login, `logout`, `remove`), `funnel` (the core of the work funnel: the store, the task states, the tools, the hooks; the managed settings of
Claude Code are `nix/claude-managed.nix`), `funnelsrv` (its sockets and its MCP server), `dispatch` (the dispatcher: the Happier CLI, the start rule), `gittask` (the worktrees of the tasks and the integration, for `happiest-task`). |
| `test/` | `smoke-host.sh` (the real adapter on the host). |
| `nix/` | Flake modules: `nixpkgs.nix` (unfree: only claude-code), `package.nix` (the Go binaries), `happier.nix` and `happier/` (the package of Happier), `logo.nix` (the logo files of `docs/logo/`), `adapter.nix` and `adapter/` (the pinned claude-agent-acp, the manifest of the Agent SDK), `images.nix`, `k8s.nix` (`lib.mkK3sManifest`), `module.nix` (`nixosModules.default`: happiest on a NixOS host with k3s), devshell, checks; VM tests (`nix/tests/`), the git hook. |
| `research/` | Reports in Typst with their PDFs: `build-offload` (IDEA-0010), `work-funnel` (a guide for the user to plan 06; PlantUML sources in `research/work-funnel/`). |
| `README.md` | The entry point: what happiest is, the honest status, how to use it. |
| `docs/` | Documentation for users: `user-guide.md` (the steps for a new user, linked from the README); `dc1-funnel-test.md` (the tutorial of the dc1 test of the work funnel, spike F0-4). Keep it true to the portal, the backend values and the app when they change. |

## Writing rules

- Write plans, ADRs, ideas and spikes in **ASD-STE100 Simplified Technical English** (ADR-0002). The rules are in
  `plans/README.md`. Technical names and code are permitted.
- Prose lines have a maximum of 120 characters (tables can be longer).
- Refer to other documents by number (for example, "refer to 02") or by ADR number.

## Design rules

- Isolation and ease of use have equal priority (ADR-0013). Do not decide a conflict between them yourself: put it
  into `plans/05-open-questions.md` with the options, the risks and a recommendation, and ask the user.
- Use Happier as it is. Prefer its public extension points (custom ACP backends) to a fork or a patch.
- Keep these patterns: no secret in a sandbox, the gateway as the only way out, images from Nix,
  `lib.mkK3sManifest`, Secrets out of band. A change to the configuration of a host or to nixda is a separate
  commit there; tell the user.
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
  `install-hooks` (pre-push hook that runs `check`), `happiest` (the CLI of the user, built from the checkout),
  `mirror-claude-config`, `update-adapter VERSION|latest` (plan 02, "Updates").
- Run the devshell commands through `nix develop -c <command>` in a shell that may be older than the flake (for
  example the shell of an agent session). Else an old version of a command runs.
- Nix sees only the files that git tracks. Run `git add` on new files before `check`.
- The test plan is `plans/03-testing.md`. Tests that need containers, user namespaces or root run in NixOS VM
  tests (ADR-0004).
- Do not weaken the sandbox (for example, nono) to run tests. The Nix daemon runs the VM tests:
  `nix build -L .#checks.x86_64-linux.<test>` or `nix flake check -L`.
- Print diagnostic data into the test log. The log is the only output of a VM test.
- Write the tests that ran into the commit message (`Tested: …`). A bug fix includes a failing test first.
- `smoke-host` uses Claude turns of the user. Run it only when the adapter or the ACP client changes.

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
- The package of Happier is `nix/happier/package.nix` (the npm tarball of the project, with a lock file;
  question 95; plan 04, step P3).
- Nix flake with flake-parts and devshell (ADR-0003). Linux only.
- The adapter version is pinned in `nix/adapter/package-lock.json` (the session image) and `nix/devshells.nix`
  (`adapterVersion`, for `smoke-host`). To change it: `update-adapter VERSION` (devshell; it changes all three
  pins), then `check` and `smoke-host`.
