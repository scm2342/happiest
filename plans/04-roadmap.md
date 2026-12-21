# 04 – Roadmap

The target changed on 2026-12-01 from podman on one host (ADR-0007) to k3s on dc1 (ADR-0008).

The target changed again on 2026-12-20 (questions 89 to 92). dc1 was a cluster of a company, and it is not
available for the next steps. The new target is one NixOS host of the user (09), with nixda for the
builds. The first project of the work funnel is Hotblack (08); Magrathea (07) is the second. In the text below, each
open item "on dc1" is now an item for the single-host instance. The steps that were done on dc1 stay as history.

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
     Built 2026-12-06 in the VM test `build-gate` (a separate test: k3s and a second VM), not on dc1. Changes to the
     item: the gate finds the session pod of a source IP through the k8s API, not through an IP from the launcher;
     the gate runs OpenSSH (daemon image), thus the Go module keeps no dependencies (ADR-0010); one build of Nix
     can open more than one connection, thus the gate gives one entry for each machine, the limit of builds is the
     `maxJobs` of the entries (Nix counts it for all sessions of the user), and the gate has a connection limit with
     the queue as a guard. The option `buildLimits` (`maxParallel`, `maxConnections`, `queueTimeout`). Off while
     `buildMachines` is empty.
  2. nixbuild.net as the first machine. On dc1 (the user): the account, the Secret or the saved secret, magrathea
     in `buildWorkspaces`, one full check of magrathea (time and CPU hours).
  3. After one month: questions 46 and 47, and again 48 (all builds out of gVisor).

- Built 2026-12-06 (questions 38, 69 and 80): the MCP tools of Happier (02, "MCP"). Tested in the unit tests and
  in the VM test `k3s`; not on dc1.
  - The proxy has a table of the tools of the pinned Happier, with a class and a check for each tool. It refuses a
    tool that is not in the table.
  - The proxy removes the environment variables of the caller from a call that starts a session or an agent, and
    permits only a backend on a list of the manifest (`mcpSpawnBackends`). No spawn into a project of the work
    funnel (question 80).
  - A session without a role gets all tools of the table (`mcpAllowTools = null`, the new default).
  - The check `mcp-tool-table` compares the table with the tools of the pinned Happier: a new tool of Happier fails
    the check.
- Built 2026-12-05 in the VM test `k3s`, not on dc1 (questions 77 to 79, ADR-0019): provisioning at the first portal
  login, for the instance `happiest-next` (02, "Provisioning at the first login"). The portal of `happiest-next`, the
  provisioner, the template from `mkK3sManifest`, the admission policy of the provisioner. VM test `k3s`: a forged or
  expired token makes nothing; a token without the group makes nothing; a valid token makes the parts of its user and
  nothing else; a second login makes nothing new; the policy refuses an object of another shape. On dc1 (the admin):
  the Keycloak client of the portal of `happiest-next`.
- Planned 2026-12-05 (question 39): a spike for the sandbox of Nix in the builder under gVisor (user namespaces).
  Then the user decides between option C and option D of question 39.

## Phase 3 – Work funnel (06, ADR-0016)

Planned 2026-12-05 with Magrathea (07) as the first project. Since 2026-12-20 the first project is Hotblack (08),
on the single-host instance (09). "M1" to "M7" are the milestones of the funnel specification (06).

The order of the open steps: F9 (the single-host instance), F10 (Hotblack), then F7 (Magrathea) and F8 (the publish
step). The numbers of the steps do not change.

- This plan does not take M0 (one ADR for each decision): ADR-0016 is the one ADR (06).
- This plan takes only a part of M7. The `.envrc` of the workspace and the saved secrets do the work of the
  environments (02). The plan does not take the runners, the images of users, the credential store and the grants
  (questions 59 and 60; IDEA-0012, IDEA-0014).
- The funnel specification moves its own roadmap into the funnel at M3; happiest does not (06).

Spikes:

| Step | Content | Status |
|------|---------|--------|
| F0-1 | Hooks under the adapter, on the host (as `smoke-host`; uses Claude turns): a SessionStart hook gives a word as context; a Stop hook blocks once, then always (count the continuations, read `stop_hook_active`); Claude asks a question in the text (no tool `AskUserQuestion`); a turn with sub-agents (the Agent tool) and the Stop hook | Done 2026-12-05 in the VM test `claude-hooks` with a fake model, no Claude turns (spikes, `claude-hooks.md`). Open: what a real model does with the reason of a block |
| F0-2 | The same hooks from the managed settings path in the session image (VM test `k3s` or dc1) | Done 2026-12-05 in the VM test `claude-hooks` (managed settings at `/etc/claude-code`; user and project settings cannot disable them) |
| F0-3 | In a container of the daemon pod: the ID of a backend entry; a backend entry with a fixed environment variable reaches the launcher; `happier session create --backend acpBackend:<ID> --path … --tag … --env … --permission-mode … --prompt …`, `send`, `wait`, `notify`; such a session gets the saved secrets, and runs a command without a permission request; a message to a stopped session starts a new pod with `session/load` | Done 2026-12-05 in the VM test `happier-dispatch` (`spikes/happier-dispatch.md`): all parts operate; open for the user: the ID of a backend entry, and `session stop` before `send` to a session whose backend ended |
| F0-4 | On dc1 (the user): how the app shows a turn that the Stop hook continues; the abort; a message during the turn; the files of a worktree | Open |
| F0-5 | One session, two worktrees of Magrathea in sequence: `happiest-env-load` in each worktree, then `go test` | Done 2026-12-06 (spikes, `worktree-env.md`): passes after a fix of `happiest-env-load`; the check `env-load` and the subtest `worktrees` of the VM test `k3s`. For F6: the length of the worktree path (a question for the user), the timeout of the first load |

Steps. F1 does not depend on the spikes. F2 (the role) and F3 need F0-3. F4 needs F0-1 and F0-2. F6 needs F0-5.
The exit needs F0-4. F0-3 passed in a VM (spikes, `happier-dispatch.md`); F3 checks the same commands on dc1.

- F1 (M1): the core of `happiest-funnel`.
  - The store: one commit for each operation, with the session in the trailer. The configuration of a project
    (`init`, `config set`).
  - The item types `task`, `question` and `release`. Each transition of the table of 06. The Definition of Ready.
  - Leases and review leases, the role `human`, the field `owner`, aliases, the ID formats of a project.
  - `next_item`: the order of the work and its limits (06, "Which task `next_item` gives").
  - Releases: the states, the Definition of Done, the release task, the template tasks, proposals.
  - The CLI: `init`, `config`, `create`, `list`, `mark-ready`, `inbox`, `answer`, `complete`, `cancel`, `roadmap`.
  - Accept: a test for each transition and for each refused transition.
  - Accept: one commit for each operation; a lease ends; each item has an owner.
  - Accept: `next_item` gives the tasks in the order release, priority, age; no task of a later release while a
    release is active on the same target branch.
  - Accept: a release becomes `complete` only when each point of the Definition of Done is true; the service then
    makes one release task; `complete` with a result sets `released`; a new integration sets `active` again.
  - Accept: a session with the role `spec` cannot change the order of the work; its change is a proposal.
- F2 (M2): the service in the cluster. Built 2026-12-05 and tested in the VM test `k3s` (with a stub agent), not on
  dc1. The table of the tools of Happier (phase 2, question 69) is built since 2026-12-06. With the default list
  `mcpRoleTools`, a session with a role cannot call the tools that start or control a session.
  - The MCP server; the routes `/funnel/mcp` and `/funnel/hook` of the proxy; the two sockets of the service.
  - The role from the launcher. The container `funnel` and its PVC in the manifest. The `may` lists.
  - The proxy tells the service about each registration; the service gets the list again after a restart.
  - The list of tools of Happier for a session with a role (02, "MCP").
  - The manifest option `instance` (02, "Delivery"): the funnel version runs on dc1 as `happiest-next`, beside the
    instance that people test.
  - Accept (VM test `k3s`, a stub agent): two roles claim, ask, submit with a commit ID, approve, integrate.
  - Accept: a blocking `ask` parks the first task and gives the second.
  - Accept: a session without a role gets no server; the service refuses a tool outside `may`.
  - Accept: a session that sends its own identity headers does not change its role; the route `/mcp` does not reach
    the service; no session pod can mount the state.
  - Accept: a session cannot start a session with a role backend, cannot give a role through an environment
    variable, and cannot send a message to a session with a role.
  - Accept: the proxy restarts, and each lease gets the grace time.
  - Accept: two instances in one VM test: no object name is the same, and the admission policies of one instance
    do not apply to the namespaces of the other.
- F2b: the credential kind `api-key` (ADR-0018). Not necessary for the exit of this phase.
  - The kind in the registration; `x-api-key` in the route `/model`; the saved secret; the environment of the pod.
  - Check: Claude Code operates with a placeholder for an API key.
  - Accept: two sessions with different credential kinds at the same time (`fake-anthropic`).
- F3: the dispatcher (questions 55 and 70). After F0-3. Built 2026-12-05 and tested in the VM test
  `funnel-dispatch` (a Happier server and daemon in the VM, a stub agent as the worker), not on dc1. The defaults
  are in 06, "The dispatcher in the daemon pod (defaults of step F3)". On dc1: the same commands in the container
  `dispatcher`, and the push of `happier notify` on the phone.
  - The container `dispatcher`; the events of the service; the start rule with `max_sessions`; the permission mode
    of a role; messages; `session stop`, then `send`, for a session whose backend ended; `happier notify`; failed
    starts.
  - Accept: a task that becomes ready starts a session without the user.
  - Accept: a parked task that gets its answer continues without the user.
  - Accept: after a restart of the daemon pod, the dispatcher starts a session without the user.
  - Accept: after 2 failed starts for a role, the dispatcher stops for this role and sends one notification.
  - Accept: a session pod ends; the dispatcher stops the Happier session, and a later task starts it again with
    `session/load`.
- F4 (M3): `happiest-funnel-hook` and the managed settings in the session image; the loop guard;
  `tasks_per_session`. After F0-1 and F0-2. Built 2026-12-06 and tested in the VM test `funnel-hooks` (the real
  adapter and Claude Code, a fake model, the proxy and the service), not on dc1. The defaults are in 06, "Hooks".
  - Accept: a session does two tasks in sequence without a message.
  - Accept: a session without a role stops as today; the session stops when the proxy does not answer.
- F5 (M4): the inbox: the role `inbox` and the terminal. Built 2026-12-06 and tested in Go tests (the service, the
  MCP server, the command line), not on dc1. The defaults are in 06, "The inbox".
  - A batch of answers; proposals for the order of the work; amendments; tasks of the role `human` with a result.
  - Accept: the answer to the last open blocking question puts its task to `ready` in one second.
  - Accept: an answer against a guess flags the task for the verifier, or makes a finding.
  - Accept: 35 answers need not more than 40 minutes.
- F6 (M5, without the second harness): the worktree and the environment of a task (07, gap 7; `.w` in the
  ignore list of Syncthing); the integration (question 53); the role `verifier`; `check` tasks. After F0-5. Built
  2026-12-06: the program `happiest-task` in the session image, the commands `setup`, `integrate` and `cleanup` and
  the checks of the level in the answer of `next_item`, the briefs; tested in Go tests (with git and the service) and
  in the subtest `worktrees` of the VM test `k3s`, not on dc1. The service part (review, approve, reject, the
  integration, `check` tasks) was built in F1.
  - Accept: the verifier rejects a task with findings, and the implementer takes it again.
  - Accept: a conflict at the integration sends the task back.
- F7: Magrathea (07), the second project, after F10: the gaps 1 to 3 and 8 to 10, the workspace, the configuration
  of the project, the changes in the Magrathea repository (question 63). Needs the build gate of phase 2, and
  values for the limits of the model requests (06).
  - Accept: the exit test of 07.
- F8 (M6): the publish step (question 58).
  - Accept: a branch `happiest/publish-<tag>` with the items, the IDs not changed, no configuration, no private
    item.

- F9: the single-host instance (09). Planned 2026-12-20. The steps a to g of 09:
  - happiest: a NixOS module for one host (gVisor, the RuntimeClass, the manifest, the images). Built 2026-12-20
    (`nixosModules.default`), tested in the VM tests `build-gate` and `build-gate-all`. To do: the VM test `k3s`
    uses it too.
  - happiest: the option `allBuilds` of a build machine (question 92). Built 2026-12-20, tested in the Go tests
    and in the VM test `build-gate-all`.
  - nixda: the host as a worker of a pool `local`, and an order of the pools (question 91; plan 12 of nixda).
    Done 2026-12-20 in the nixda repository.
  - The configuration of the host (not in this repository): k3s, happiest and nixda. The user: the machine, the
    AWS actions, the deploy.
  - Accept: a session from the phone operates on the host.
  - Accept: one VM test of Hotblack builds through the gate on the host; a forced overflow builds on EC2.
- F10: Hotblack (08), the first project: the gaps 1 and 2 of 08, the workspace, the configuration of the project,
  the changes in the Hotblack repository. Needs F9, and values for the limits of the model requests (06).
  - The decisions of 2026-12-20 for the funnel (06): the triggers of the `integration` check as a setting of the
    project (question 84); one second run of a failed check in a `check` task (question 85); the auto mode
    (question 86); the integration methods `rebase` (keeps the commits), `squash` and `merge` (question 87); a list
    of models for each role (question 88).
  - Accept: the exit test of 08. It includes spike F0-4.

Exit: the spikes F0-1 to F0-5 pass, and the exit test of 08 passes on the single-host instance. A run of two hours needs
no "continue" and no start of a session by the user. ADR-0016 can then become Accepted. The exit test of 07 is the
exit of step F7, not of this phase.

## Publication (question 89)

Planned 2026-12-20. happiest becomes open source. These steps do not block F9 and F10. The user does P4 and P5.

- P1: the names of the company, of its hosts and of its repositories go out of the tree: the plans, the ADRs, the
  comments in the code and in the Nix files, `AGENTS.md`. The same for the data of the user: the names and the
  addresses of hosts, the paths of a home directory, private git hosts, the hardware. The documents stay general
  (the user, 2026-12-20); the data of a real deployment are in the configuration of the operator. A general name
  replaces the name of the cluster. The
  parts for a cluster with many users stay (the portal, Keycloak, the provisioning, a second instance).
  Done 2026-12-21, together with P4: the cluster is `dc1`, its address is `dc1.example.org`.
- P2: the license files `LICENSE-MIT` and `LICENSE-APACHE` (question 93); a `README.md` for a reader who does not
  know the history. Done 2026-12-21.
- P3: a public source for Happier. Done 2026-12-21: the package of Happier is in the flake of happiest
  (`nix/happier/package.nix`; question 95). The flake has no private input.
- P4: the new history: the author address and the commit messages (question 89). Done 2026-12-21 in the local
  repository, on the instruction of the user: one author address for all commits; a general name replaces each name
  of P1 in all commits (the cluster is `dc1`); the PDF files of `research/` are new. A bundle of the old history is
  the backup of the user. The old history on a remote goes away with the push of the user (P5).
- P5: the remote and the push (ADR-0005 changes: a new ADR).
  - Accept: a search for the names and the data of P1 in the tree and in the history finds nothing.
  - Accept: a clone without access to the hosts of the user builds the packages and runs `check`.

## Phase 4 – kagent (when IDEA-0001 is promoted)

- The runtime `kagent` behind the launcher (ADR-0009), with the list "kagent fit" of 02.
