# 04 – Roadmap

The target changed on 2026-12-01 from podman on one host (ADR-0007) to k3s on dc1 (ADR-0008).

## Phase 0 – Spikes

| Step | Content | Status |
|------|---------|--------|
| S0-1 | The adapter `claude-agent-acp` on the host: CLAUDE.md, skills, writes, resume, loopback MCP, stdin EOF | Done 2026-11-25 (`spikes/claude-agent-acp-host.md`) |
| S0-2 | The life cycle of a session under gVisor (podman, stub agent): mounts, isolation, MCP, resume, cleanup | Done 2026-12-01 (`spikes/sandbox-vm.md`) |
| K0-1 | The Happier daemon in a pod on dc1: Happier from `nixpackages`, interactive login onto the PVC, machine identity after a restart, `happiest-launch` as a custom ACP backend (with the stub agent) | Done 2026-12-01 (`spikes/happier-on-dc1.md`) |
| K0-2 | `happiest-launch`, `acp-bridge` and `happiest-proxy` (MCP route): a session pod under gVisor, ACP over TCP, cleanup, reap. VM test with k3s and a stub agent | Done 2026-12-01 (`spikes/k3s-vm.md`) |
| K0-3 | The session image from Nix (`claude-code` + `claude-agent-acp`) with the session token as `CLAUDE_CODE_OAUTH_TOKEN` and `happiest-proxy` with the setup token (`happiest login claude`); which paths Claude Code calls; model, resume (ADR-0011) | Done 2026-12-01: tested in the VM with a fake upstream; on dc1 a real session from the web app works, also the MCP tools of Happier (after fix `91e280d`). Open: check the proxy log for refused paths |
| S0-3 | `container-test` (podman, real Claude) | Dropped: the podman backend was deleted (question 15) |

Exit: K0-1 to K0-3 pass. Then ADR-0008 and ADR-0012 can become Accepted.

## Phase 1 – happiest on dc1

- Done 2026-12-02: `lib.mkK3sManifest` and the images; the addon `happiest.nix` in `~/nixos-config`.
- Done 2026-12-02 in the VM tests, not on dc1 yet: the onboarding without cluster access (ADR-0014: the portal, the
  tokens from Happier saved secrets; 02, "Users"). `happiest setup` and `happiest login claude` stay for the admin
  until the portal works on dc1.
- Done 2026-12-02 in the VM test `k3s`: git through `happiest-proxy` (02, "Git"; questions 35 to 37): the hosts
  from Nix, the tokens from saved secrets, the push filter for `happiest/…`; a local git host in the VM.
- Done 2026-12-02 in the VM test `k3s`: environments (02, "Environments"; questions 33 and 34): the `.envrc` of
  the workspace through direnv and `CLAUDE_ENV_FILE`, one Nix store for each user with a builder pod. Later: a
  binary cache (IDEA-0009).
- Done 2026-12-02: metrics of `happiest-proxy` for the VictoriaMetrics of dc1 (02, "Monitoring"). No reaper
  CronJob: the reaper in the proxy is sufficient (02, "Monitoring"). Logs: `kubectl logs` (dc1 has no log store).
- Open, on dc1 (the user): a real session from the phone and the laptop: a prompt, a permission request, an abort,
  a resume after a restart of the daemon pod, the MCP tools of Happier; a `use flake` environment with the network;
  a push to GitLab or GitHub; the proxy log for refused model paths (K0-3).

## Phase 2 – Daily use

- Done 2026-12-03 in the VM test `k3s`: the Claude configuration (02, "Claude configuration"): the manifest option
  `claudeConfig` and `happiest mirror-claude-config` (devshell: `mirror-claude-config`).
- A second user (02, "Users"; ADR-0014), in this order:
  1. Done 2026-12-02: the VM test `happier-secrets` (plan 03) shows that a saved secret of Happier reaches a custom
     backend as an environment variable. It runs a self-hosted Happier server in the VM (no manual test on dc1;
     user, 2026-12-02).
  2. Done 2026-12-02 (VM test `k3s`): a namespace for each user, the admission policy, the StorageClass with
     `Retain`, the quota. Not deployed on dc1 yet.
  3. Done 2026-12-02 for the Claude token (VM test `k3s`): `HAPPIEST_CLAUDE_TOKEN` from a saved secret, through
     the launcher to `happiest-proxy`. The Secret `claude-oauth-<user>` stays as a second source until the onboarding
     without cluster access is built. The git credentials follow with the git route.
  4. Done 2026-12-02 in the VM tests, not on dc1: the Keycloak realm `happiest` and the read-only portal for the
     pairing link (02, "Portal"; questions 30 to 32). Not testable in a VM: the OIDC login through Envoy and
     Keycloak; the first test is on dc1.
- Done 2026-12-03 in the VM test `k3s`: workspaces (02, "Workspaces"; ADR-0015; question 29): one PVC for each
  workspace, `happiest-workspace new|list` in the terminal of the daemon pod, a session pod mounts only its
  workspace, the policy `happiest-daemon-changes`. The check of the MCP tools of Happier found tools that reach other
  sessions: the proxy now permits only a list (02, "MCP"; question 38). Question 39 (the Nix builder and the
  workspaces) is decided: accepted for now, with a spike. Open on dc1: the deploy controller of k3s keeps the added
  volumes; a command to delete a workspace.
- Done 2026-12-03 in the VM test `k3s`: sync of a workspace with the laptop (Syncthing in the daemon pod,
  `happiest-sync`), as an option. On dc1: the connection through the relays of Syncthing.
- The restriction of egress, with web access through MCP (IDEA-0003, IDEA-0005), when the user wants it. The option
  `sessionEgress = "restricted"` exists.
- Done 2026-12-03 in the VM test `k3s`: limits of the model requests (02, "Limits"), off by default.
- Done 2026-12-03: an update procedure (02, "Updates"), the devshell command `update-adapter`.
- Planned 2026-12-03: deletion (02, "Deletion"; questions 40 to 42), in this order:
  1. `happiest-workspace delete` and the changes to the Role and to the policy `happiest-daemon-changes`.
  2. The trash: the CronJob `happiest-trash`, its policy, `happiest restore-workspace` (admin); the trash of the
     directories of the old PVC.
  3. `happiest-session` (`list`, `delete`, `prune`), the file `.happiest-session.json`, the option
     `sessionRetention`.

- Must (user, 2026-12-03): the build gate in `happiest-proxy` (02, "Build gate"; IDEA-0010; questions 43 to 45,
  48 and 49). The Nix builder of the user sends builds that need `kvm` (NixOS VM tests) to build machines outside
  the cluster. The projects need no change. In this order:
  1. The gate: port 7006 of `happiest-proxy` (the queue, the limits, the metrics), the credentials (the saved secret
     `HAPPIEST_NIXBUILD_TOKEN`, else the Secret `happiest-build-<user>`), the IP of the session pod in the registry,
     the `ssh` program of `happiest-nix` and the entry in `builders` for the workspaces of `buildWorkspaces`, the
     manifest options `buildMachines` and `buildWorkspaces`. VM test `k3s`: a second VM as the build machine with a
     test feature; a workspace on the list builds there, a workspace not on the list does not; no key in the
     builder pod; only the builder reaches port 7006; the queue at the limit.
     Also (07, gaps 4 and 5): the limit of the gate is for each user, because some sessions share it; the entry of
     the gate has `builders-use-substitutes`.
  2. nixbuild.net as the first machine. On dc1 (the user): the account, the Secret or the saved secret, magrathea
     in `buildWorkspaces`, one full check of magrathea (time and CPU hours).
  3. After one month: questions 46 and 47, and again 48 (all builds out of gVisor).
  4. The MCP tools of Happier (question 38, user 2026-12-05): the default of `mcpAllowTools` becomes all tools; the
     check of the action of `action_execute`. The list for sessions with a role and the refusal of calls to role
     sessions come with step F2 of phase 3. Change the README and the VM test `k3s` with it.
  5. A spike for question 39: the sandbox of Nix in the builder under gVisor (user namespaces). Then a decision
     between option C and option D of question 39.

## Phase 3 – Work funnel (06, ADR-0016)

Planned 2026-12-05. The first project is Magrathea (07). "M1" to "M7" are the milestones of the funnel specification
(06). M0 (one ADR for each decision) is not taken: ADR-0016 is the one ADR (06). M7 is not taken as it is: the
`.envrc` of the workspace and the saved secrets replace a part of it (02); the runners, the images of users, the
credential store and the grants are not taken (questions 59 and 60; IDEA-0012, IDEA-0014). The funnel specification
moves its own roadmap into the funnel at M3; happiest does not (06).

Spikes:

| Step | Content | Status |
|------|---------|--------|
| F0-1 | Hooks under the adapter, on the host (as `smoke-host`; uses Claude turns): a SessionStart hook gives a word as context; a Stop hook blocks once, then always (count the continuations, read `stop_hook_active`); Claude asks a question in the text (no tool `AskUserQuestion`); a turn with sub-agents (the Agent tool) and the Stop hook | Open |
| F0-2 | The same hooks from the managed settings path in the session image (VM test `k3s` or dc1) | Open |
| F0-3 | In the daemon pod: a backend entry with a fixed environment variable reaches the launcher; `happier session create --backend happiest --path … --tag … --prompt …`, `send`, `wait`, `notify`; a message to a stopped session starts a new pod with `session/load` | Open |
| F0-4 | On dc1 (the user): how the app shows a turn that the Stop hook continues; the abort; a message during the turn; the files of a worktree | Open |
| F0-5 | One session, two worktrees of Magrathea in sequence: `happiest-env-load` in each worktree, then `go test` | Open |

Steps. F1 does not depend on the spikes. F2 and F3 need F0-3 (the role, the Happier CLI). If F0-3 fails, the user
starts the sessions (option A of question 55) until another way exists.

- F1 (M1): the core of `happiest-funnel`: the store with one commit for each operation, the item types `task` and
  `question`, each transition of the table of 06, the Definition of Ready, leases, the role `human`, the field
  `owner`, aliases, the ID formats of a project; releases, the order of the work and the Definition of Done of a
  release (06, "Releases and the roadmap"; questions 65 to 68); the CLI (`create`, `list`, `mark-ready`, `inbox`, `answer`).
  Accept: a test for each transition and for each refused transition; one commit for each operation with the
  session in the trailer; a lease ends; each item has an owner.
- F2 (M2): the MCP server; the routes `/funnel/mcp` and `/funnel/hook` of the proxy; the role from the launcher;
  the container `funnel`, its socket and its PVC in the manifest; the `may` lists; the lease follows the
  registration of the session; the credential kind `api-key` in the proxy (ADR-0018; no session needs it at the
  start); the list of Happier
  tools for sessions with a role, and the refusal of calls to role backends and role sessions (question 38).
  Accept (VM test `k3s`, a stub agent): two roles claim, ask, submit with a commit ID, approve; a blocking `ask`
  parks the first task and gives the second; a session without a role gets no server; the service refuses a tool
  outside `may`; a session that sends its own identity headers does not change its role; the route `/mcp` does not
  reach the service; no session pod can mount the state; a session cannot start a session with a role backend or
  send a message to a session with a role; two sessions with different credential kinds at the same
  time (`fake-anthropic`).
- F3: the dispatcher (question 55: from the start; its sessions use the subscription by default, ADR-0018): it starts a
  session for a role when a task is ready, sends a message to a stopped session, and runs `happier notify` for a
  blocking question; a limit of sessions for each role. After F0-3.
  Accept: a task that becomes ready starts a session without the user; a parked task that gets its answer continues
  without the user; no session starts without a credential of the configured kind.
- F4 (M3): `happiest-funnel-hook` and the managed settings in the session image; the loop guard;
  `tasks_per_session`. After F0-1 and F0-2.
  Accept: a session does two tasks in sequence without a message; a session without a role stops as today; the
  session stops when the proxy does not answer.
- F5 (M4): the inbox: the role `inbox` with a batch of answers, the terminal.
  Accept: the answer to the last open blocking question puts its task to `ready` in one second; an answer against a
  guess flags the task for the verifier, or makes a finding; 35 answers need not more than 40 minutes.
- F6 (M5, without the second harness): the worktree and the environment of a task (after F0-5), the integration
  (question 53), the role `verifier`.
  Accept: the verifier rejects a task with findings, and the implementer takes it again; a conflict at the
  integration sends the task back.
- F7: Magrathea (07): the gaps 1 to 3 and 7 to 10, the workspace, the configuration of the project, the changes in
  the Magrathea repository (question 63). Needs the build gate of phase 2, and values for the limits of the model
  requests (06).
  Accept: the exit test of 07.
- F8 (M6): the publish step (question 58).
  Accept: a branch `happiest/publish-<tag>` with the items, the IDs not changed, no configuration, no private item.

Exit: the exit test of 07 passes on dc1. A run of two hours needs no "continue" and no start of a session by the
user. ADR-0016 can then become Accepted, if the user has
answered its questions (ADR-0016).

## Phase 4 – kagent (when IDEA-0001 is promoted)

- The runtime `kagent` behind the launcher (ADR-0009), with the list "kagent fit" of 02.
