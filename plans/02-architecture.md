# 02 – Architecture

The decisions are in ADR-0008 (Kubernetes on dc1, Proposed), ADR-0009 (the way to kagent), ADR-0010 (Go) and
ADR-0018 (the model credential: the subscription by default; after ADR-0011 and ADR-0017). The answers of the user of
2026-12-01 are in 05.

## Overview

```
                                 namespace happiest-<user> (k3s on dc1), one daemon pod for each user
┌───────────────────────────────────────────────────────────────────────────────────────────────┐
│ happier-daemon-<user> pod (runc, trusted)       Secrets: Happier credential, setup token, git   │
│   happier daemon ──spawn (cwd, HAPPIER_SESSION_ID)──▶ happiest-launch (custom ACP backend)     │
│        ▲                                              │ k8s API: create/delete the session pod │
│        │ relay (Happier Cloud, question 14)           │ registers the session at the proxy     │
│        │                                              │ ACP over TCP :7000 ──────────────────┐ │
│   happiest-proxy :7001 (one for each user): /model, /git/<host>, /mcp/<session>/<port>      │ │
│        ▲                                                                                     │ │
│ session pod <id> (runsc, restricted, no long-lived secret)                                   │ │
│   acp-bridge :7000 ⇄ claude-agent-acp ⇄ claude ──▶ model, git and MCP through the proxy      │ │
│   /workspaces (PVC)   /claude (PVC, subPath <id>)  ◀────────────────────────────────────────┘ │
└───────────────────────────────────────────────────────────────────────────────────────────────┘
      egress of the session pod: open for now (question 13); the proxy holds all credentials
```
## Happier daemon

- A Deployment `happier-daemon-<user>` with one replica and the strategy `Recreate`: two daemons with the same
  machine identity must not run at the same time.
- Two containers, one image (`image-daemon`): `daemon` runs Happier, `proxy` runs `happiest-proxy`. They share the
  network namespace (the MCP servers of Happier on `127.0.0.1`) and an `emptyDir` at `/run/happiest` (the socket of
  the proxy).
- The image comes from Nix: Happier (the package `nix/happier/package.nix`), the binaries of happiest, git, bash.
- `HOME` is on the PVC `happier-home-<user>`: the credential and the machine identity of Happier stay across
  restarts. The login is interactive and happens once (no Secret): the container `daemon` waits until Happier is
  logged in and tells the user to run `happiest setup` (section "Onboarding"). Then the container starts
  `happier daemon start-sync`.
- Before the start, the container deletes `daemon.state.json` of an earlier container. A new container has a new PID
  namespace; the new daemon can get the PID that the file names, and Happier then refuses to start
  (`DaemonStopIncompleteError`, found on dc1 on 2026-12-01 after a restart).
- The daemon registers `happiest-launch` as a custom ACP backend, with "Supports session resume" on.
- The daemon sees all workspaces of its user below `/workspaces` (section "Workspaces"): Happier reads files, diffs
  and the git state of a session directory.
- Spike K0-1 must show that the daemon runs in the pod, starts after a restart, keeps its machine identity, and
  starts `happiest-launch` as a custom ACP backend (the backend is in the account settings of Happier: Settings →
  AI backends → Add ACP backend, command `/bin/happiest-launch`).

## Launcher (`happiest-launch`)

Go (ADR-0010), a static binary; the k8s API with the token of the service account (the model of the calls:
`packages/agent-runtime/src/k8s.ts` in agentbot). Happier starts it as the ACP subprocess. For each start:

1. Read `HAPPIER_SESSION_ID` and the working directory. A start without a session ID (a capability probe) gets a
   short-lived pod without a configuration volume.
2. Make the session pod `hl-<session ID>` (unsafe characters replaced), with the labels of the session and the UID
   of the daemon pod. Delete an old pod with the same name first.
3. Register the session at `happiest-proxy` (a Unix socket in the pod): the proxy makes a session token. The pod
   gets the token as an environment variable; it is valid only while the session is registered.
4. Wait until the pod is ready (timeout: a default of 120 s). Connect to `<pod IP>:7000`.
5. Copy stdin to the TCP stream and the TCP stream to stdout. Change `session/new` and `session/load`: each MCP URL
   on `127.0.0.1:<port>` of the daemon becomes `http://<daemon pod IP>:7001/mcp/<session>/<port>/…` (section
   "MCP").
6. On SIGTERM, SIGINT, SIGHUP, stdin EOF or the end of the TCP stream: remove the session from the proxy, delete
   the pod (grace 0), and stop.

The runtime interface of ADR-0009 sits between steps 1 and 5: `start(session) -> ACP stream`, `stop(session)`.
The first runtime is `k8s-pod`.

The reaper is in `happiest-proxy` (section "Monitoring"): it deletes session pods whose daemon pod UID is not the
current one, and pods that no launcher holds. A session pod has no maximum age.

## Session pod

| Property | Value | Reason |
|----------|-------|--------|
| Runtime | `runtimeClassName: gvisor` | Its own kernel boundary (01, goal 1) |
| Security | Pod Security `restricted`; non-root; read-only root; all capabilities dropped | Platform default |
| Service account | `happier-session`, `automountServiceAccountToken: false` | No token for the k8s API |
| Model credential | `CLAUDE_CODE_OAUTH_TOKEN` = the session token; the proxy puts in the setup token | ADR-0018 (R8) |
| Model | `ANTHROPIC_BASE_URL=http://<daemon pod IP>:7001/model` (`happiest-proxy`) | No key in the sandbox |
| Process | `acp-bridge` (Go, TCP :7000 to stdio) starts `claude-agent-acp` for one connection | The adapter speaks only stdio |
| Image | `image-session`: `acp-bridge`, `claude-agent-acp` 0.112.0 (`nix/adapter`, lock file), bash, coreutils, git, ripgrep, curl, jq | `nix/images.nix` |
| Claude Code | `claude-code` from nixpkgs with the manifest of the pinned Agent SDK (2.1.331), `CLAUDE_CODE_EXECUTABLE`; npm installs the SDK without its unpatched binary | As in agentbot (`nix/adapter.nix`) |
| Workspace | Only the workspace of the session directory, at `/workspaces/<name>` (section "Workspaces") | The same path as in the daemon (R2); ADR-0015 |
| Claude configuration of the user | ConfigMap `happiest-claude-config` at `/etc/happiest/claude-config`, copied into `/claude` | Section "Claude configuration" |
| Claude configuration | PVC `happiest-claude-<user>`, `subPath: <session key>`, at `/claude` (`CLAUDE_CONFIG_DIR`). The launcher makes the directory first (else the kubelet makes it as root) | Resume (R4) |
| Egress | open for now; the manifest option `sessionEgress` (section "Egress") | Question 13 |
| Ingress | NetworkPolicy: only the daemon pod of the user, port 7000 | Only the launcher talks ACP |
| Readiness | `acp-bridge` serves `GET /ready` on :7002; ready when `happiest-proxy` answered once | A TCP probe on :7000 would use the one connection; the NetworkPolicy admits a new pod only after some time (spike `k3s-vm`) |
| Limits | requests and limits for CPU and memory; no time limit (`activeDeadlineSeconds` is not set) | Values in the manifest builder; a session of the work funnel runs for hours (06) |

`acp-bridge` accepts one connection, starts the adapter, and stops when the connection closes. When the adapter
stops, the pod ends (`restartPolicy: Never`). A new connection for the same session is a new pod with
`session/load`.

### What a session knows about its sandbox

The fourth run of Hotblack (2026-12-23) showed that a session does not know its own sandbox. The session of the
user said that a push "most probably" works, because `git push --dry-run` passed (the proxy can refuse a push only
when git sends the refs). It searched for an SSH key and for a remote store to run the checks of the project
"remote", when each build of the workspace was a remote build already.

Built on 2026-12-23: the hook SessionStart gives each session a text "About this sandbox". `happiest-proxy` makes
it (`internal/proxy/about.go`) from the configuration that it enforces, for the session that asks:

- The pod has no secret, and the proxy is the only way out.
- The git hosts, and for each host if the user has a token. The push prefix, and that a dry run does not show the
  refusal.
- Where a Nix build of the workspace of the session runs: in the Nix builder of the user (no KVM), or on a build
  machine (all builds, or the builds that need `kvm`), with the features and the limit of parallel builds.
- `sessionNotes` of the manifest builder: a free text of the operator (default empty). It is the place for facts
  that only the operator knows, for example what the build machine is, or which command of a project it replaces.

The rule: the code has no data of one instance. A fact comes from the configuration (then the text cannot become
old), or from `sessionNotes`. A session with a role gets the brief of the role first, then this text; when both do
not fit into the limit of the hook (10 000 characters), the text is left out. In an instance without the work
funnel the route of the hooks gives the text alone. The text has names of git hosts and no secret.

## happiest-proxy (ADR-0012)

One process for each user, in the daemon pod (Go, ADR-0010). It holds all credentials of the user except the
Happier credential. Each request of a session pod carries the session token (as the bearer token, or in the git
credential); the proxy refuses a token of a session that is not registered. Routes:

- `/model/…` (ADR-0018): to `https://api.anthropic.com`. Claude Code in the session pod has
  `ANTHROPIC_BASE_URL=http://<daemon pod IP>:7001/model` and its session token as `CLAUDE_CODE_OAUTH_TOKEN`. The proxy
  checks the session token, replaces it with the setup token, and removes `x-api-key`. It reads the setup token from
  the file of the Secret `claude-oauth-<user>` (mounted only into the container `proxy`, mode 0440 for the group
  1000) and reads the file again when it changes: a new token needs no restart. It permits only `POST /v1/messages`
  and `POST /v1/messages/count_tokens` (`--model-allow-path` adds more) and logs each refused path, so that the first
  real sessions show what else Claude Code needs. `GET /status` says whether a token is loaded and its source,
  without the token.
  Since ADR-0014 a second source: the custom backend binds the Happier saved secret of the user to
  `HAPPIEST_CLAUDE_TOKEN`; `happiest-launch` takes it out of its environment and gives it to the proxy with the
  registration of the session (never to the session pod). This token beats the file; it lives only in memory, and
  the first session after a restart gives it again (VM tests `happier-secrets` and `k3s`).
- `/git/<host>/…` (section "Git"): git smart HTTP to the host, with the credential of the host.
- `/mcp/<session>/<port>/…` (section "MCP"): to `127.0.0.1:<port>` of the daemon pod, only for the session of the
  token.
- The build gate (section "Build gate"): a TCP port (7006) for the Nix builder of the user, not an HTTP route.
- Planned: `/funnel/mcp` and `/funnel/hook/<event>` to the service `happiest-funnel` in the daemon pod (06,
  ADR-0016). The proxy adds the user, the session, the role and the project.

Before 2026-12-01 the plan had a listener in each launcher process. Two sessions at the same time would use the
same port; thus, one proxy for each user.

## The setup token: `happiest login claude`

The user runs it once on a laptop, in a normal shell (not in an agent sandbox):
`nix shell ~/temp/happiest#happiest -c happiest login claude --user <user>`. It:

1. runs the official `claude setup-token` in a pseudo-terminal: the browser login of Anthropic as usual; the tool
   masks the token in the output and keeps it (if it finds none, it asks for it without echo);
2. writes the Secret `claude-oauth-<user>` with `kubectl apply -f -` (the token only on stdin; the annotation
   `happiest.dev/created` for an expiry warning later);
3. waits until `happiest-proxy --status` (through `kubectl exec`) reports the token.

Run it again to renew the token (valid for one year). The evidence that this use is permitted: plan 05, question 10.

## Onboarding: `happiest setup` and `happiest status`

For more users, ADR-0014 replaces this section (section "Users"). It stays valid for the admin until then.

Before 2026-12-01 the onboarding of a user had many manual steps: `kubectl exec … happier auth request --json`,
`jq` for the links, the approval in the app, `kubectl exec … happier auth wait --public-key …`, then
`happiest login claude`, then the custom backend in the app. The tool on the laptop of the user does all steps
(questions 18 to 20):

```
happiest setup  --user <user>   # does each step that is missing; safe to run again
happiest status --user <user>   # shows each step: done or missing
```

`happiest setup` does these steps in sequence (step 3, "data protection", is below). It does a step only when `status` reports it as missing:

1. **Happier login of the daemon pod.** The tool runs `happier auth request --json` in the container `daemon`
   (`kubectl exec`) and reads the JSON itself. The approval:
   - If the Happier CLI on the laptop is logged in (`happier auth status`), the tool runs
     `happier auth approve --public-key <key> --json` on the laptop. The phone is not necessary.
   - Else the tool prints the web link (and the mobile link) of the request. The user approves in the app.

   Then the tool runs `happier auth wait --public-key <key> --json` in the pod, and waits until the daemon runs
   (the entry script of the container starts it after the login). The secrets of the request stay in memory. The
   tool does not print them and does not write them to a file.
2. **Claude login.** The steps of `happiest login claude` (section "The setup token").
3. **Custom backend.** Happier has no command for the ACP catalog (an account setting). The tool prints the values
   (ID and name `happiest`, a title, the command `/bin/happiest-launch`) and the path in the app. The user enters
   them once for each Happier account. `status` cannot see this setting; it shows a reminder.

`happiest status` shows: the daemon pod (running, restarts), the Happier login (`happier auth status` in the pod),
the daemon (`happier daemon status`), the Claude token (`happiest-proxy --status`, the age from the annotation
`happiest.dev/created`, a warning 30 days before one year), and the number of session pods.

`happiest setup` also sets the reclaim policy of the three volumes of the user to `Retain` (step "data protection";
`status` shows it). Reason: the auto-deploy of k3s deletes objects that go away from a manifest file, also PVCs
(VM test `k3s-prune`). Without `Retain`, the removal of a user from the Nix list deletes the workspaces without a
question. With `Retain`, the PV and the data stay; only `happiest remove` deletes them.

The reverse (questions 21 and 22):

```
happiest logout [happier|claude] --user <user>   # both without an argument; the data stays
happiest remove --user <user> [--yes]            # everything of the user, also the data
```

- `logout claude` deletes the Secret `claude-oauth-<user>` and waits until happiest-proxy has no token. The setup
  token stays valid at Anthropic until it expires, unless the user revokes it in the Claude account.
- `logout happier` runs `happier auth logout` in the pod. The daemon stops; the container restarts and waits for
  `happiest setup`. The launchers end, and the reaper deletes the session pods. The machine stays in the Happier
  account; the user removes it in the app.
- `remove` shows what it deletes and warns about work in `/workspaces` that is not pushed (changed files, commits
  that no remote has; only when the daemon pod runs). The user types the user name (or gives `--yes`). Then it
  deletes the Deployment, the pods, sets the reclaim policy of the volumes to `Delete`, deletes the PVCs, the other
  objects with the label `happiest.dev/user=<user>` and the Secrets. It finds the volumes by their `claimRef`, also
  when k3s deleted the PVCs before. Thus the order of `happiest remove` and the removal from the Nix list does not
  matter. It prints the reminders: the Nix list, the machine in the Happier app, the setup token.

All commands use `kubectl` with the current KUBECONFIG, as `happiest login claude`. The single steps stay
available: `happiest login happier --user <user>` and `happiest login claude --user <user>`. The tool must operate
outside an agent sandbox (it starts a browser login and needs the kubeconfig of the user).

## MCP

Happier gives each session an MCP server on `127.0.0.1:<port>` of the daemon pod. The session pod cannot reach the
loopback of an other pod. The launcher changes the MCP URLs to the route `/mcp/<session>/<port>` of the proxy. The
NetworkPolicy permits session pods to reach `:7001` of the daemon pod of their user.

Happier gives its own MCP server as a stdio command: `node …/happyMcpStdioBridge.mjs --url http://127.0.0.1:<port>`.
This command is in the daemon image only. Thus the launcher replaces this server with an HTTP server with the URL of
the proxy route. Other stdio MCP servers stay as they are and run in the session pod.

The proxy permits only the MCP tools of its table, with a check for each tool (questions 38 and 69; built on
2026-12-06, `internal/proxy/mcptools.go`; before: the list `change_title`, 2026-12-03):

- The table has each built-in MCP tool of the pinned Happier (0.2.28: 67 tools; which of them Happier shows
  depends on the action settings of the account). Each tool has a class, and the class gives the check:

  | Class | Tools (examples) | Check of the proxy |
  |-------|------------------|--------------------|
  | `none`: no other session | `change_title`, `session_list`, `memory_search`, `agents_backends_list`, `action_spec_get` | None |
  | `read`: reads a session | `session_transcript_get`, `session_status_get`, `session_events_get`, `execution_run_get` | The target (`sessionId`; empty is the own session) is not a session with a role of the work funnel |
  | `spawn`: starts a session or an agent | `session_spawn_new`, `execution_run_start`, `review_start`, `subagents_plan_start`, `subagents_delegate_start`, `voice_agent_start` | Each target backend is on the list `mcpSpawnBackends` (default `happiest`), as `acpBackend:<name>`, in exactly one target field: no built-in agent of Happier (it runs in the daemon pod). `session_spawn_new`: not on another machine (`machineId`, `host`), a `resume` target as for `control`. The session of a run: as for `control`. The proxy removes the fields of the caller that set the environment or the runtime: `environmentVariables`, `profileId` (a profile can have environment variables), `agentRuntimeDescriptorV1`, `terminal`, `experimentalCodexAcp`, `codexBackendMode`, the `windows…` fields. With the work funnel (question 80): no spawn into a project, no spawn without an absolute directory, and no spawn of a session that is in a project (its runs start there) |
  | `control`: changes or sends to a session | `session_message_send`, `session_stop`, `session_permission_mode_set`, `session_permission_respond`, `session_user_action_answer`, `execution_run_send` | The target is the own session, or a session that never had a role (the registry, and the service for the sessions that ended). `session_permission_respond` and `session_user_action_answer` not for the own session |
  | `refused` | `action_execute`, `execution_run_action` (they run any action without the check of its tool), `session_target_primary_set`, `session_target_tracked_set`, `supporter_ring_set`, `machines_localHistory_retention_set`, `…_keep`, `…_letGo` | Refused |

- One exception to the class `read` (question 97, 2026-12-22): a session of the role `inbox` (a session of the user
  in a project) can call `session_transcript_get`, `session_history_get`, `session_messages_recent_get`,
  `session_status_get`, `session_activity_get` and `session_events_get`. The target is then a session that has or
  had a role in the same project, or the own session, and no other session. The tool `sessions` of the work funnel
  gives the IDs. Thus the user can look at the work of the agents (a retrospective). The other roles keep the list
  `roleMcpTools`. Risk: the text of a worker session reaches the session that records the answers of the user; the
  brief of the role says that this text is data. The session of the user reads the questions and the notes of the
  workers also without this exception.
- A target that is a prefix of the ID of a session with a role is refused too. When the service does not answer,
  the proxy refuses the call (fail closed). The service answers on its session socket (`/sessions/role`,
  `/sessions/project`).
- A tool that is not in the table is refused. The check `mcp-tool-table` (`nix/checks.nix`) compares the table with
  the built-in tools of the pinned Happier: an update of Happier with a new tool fails the check until the tool has
  a class. Consequence: a tool of another MCP server on the loopback of the daemon is refused too.
- Reason for the removal of the environment variables: the launcher reads values that it trusts from its
  environment (the user, the ticket of the work funnel, the Claude token). A caller must not set them.
- A session without a role of the work funnel (06) gets all tools of the table by default (`mcpAllowTools = null`).
  The limit for the directory of a new session is then also the account setting `sessionAgentSpawnPolicyV1` of
  Happier. A list in `mcpAllowTools` permits only these tools of the table; the checks stay.
- A session with a role gets a short list by default (`mcpRoleTools`, default `change_title`), with the same checks.
- The proxy answers the call of another tool with a tool error (the reason in the text), and removes the other
  tools from the answer to `tools/list` (JSON and SSE). A batch with a refused call gets HTTP 403. The metric
  `happiest_mcp_requests_total{result="refused_tool"}` counts the refusals.

## Storage

The cluster has one node. Thus, `local-path` volumes with `ReadWriteOnce` can be mounted by the daemon and by
the session pods at the same time. With more nodes, this needs `ReadWriteMany` or one node for the namespace.

- `happiest-workspaces`: one directory for each project, `/workspaces/<project>` (before ADR-0015). It stays; new
  workspaces have their own PVC (section "Workspaces"). Clone and push: section "Git".
- `happiest-claude`: one directory for each session.
- `happier-home`: the state of the daemon.

## Workspaces (ADR-0015)

Questions 25 to 29. A workspace is an object of its own: a name, one PVC, a size, a life cycle. Sessions, and later
kagent agents, use a workspace; it stays when they stop. Built on 2026-12-03 (VM test `k3s`), not on dc1 yet.

- One PVC for each workspace: `happiest-ws-<user>-<name>` (labels `app.kubernetes.io/component=workspace`,
  `happiest.dev/workspace=<name>`). The daemon pod mounts each workspace at `/workspaces/<name>` (Happier reads the
  files there).
- A session pod mounts only the workspace of its directory, at the same path (`internal/workspace`, `Resolve`). The
  workspace is the first path element below `/workspaces`. A directory outside a workspace (also `/workspaces`
  itself) gives a session without a workspace, in `/tmp`.
- The PVC from before (`happiest-workspaces-<user>`) stays: the daemon pod mounts it at `/workspaces`, and a session
  pod mounts only the directory of its session from it (`subPath`). A workspace PVC has priority over a directory
  with the same name; `happiest-workspace new` refuses the name of an existing directory.
- A new workspace (question 29): `happiest-workspace new <name> [--size 10Gi]` in the terminal of the daemon pod (the
  Happier app). The command makes the PVC and adds its volume to the Deployments of the daemon and of the Nix builder
  (a strategic merge patch). Kubernetes then replaces both pods; the sessions continue with resume.
  `happiest-workspace list` shows the workspaces. A new apply of the manifest (k3s) keeps the added volumes: the
  three-way merge changes only the fields of the manifest (VM test; on dc1 to check, its deploy controller).
- Limits for the daemon (its user owns it, but the daemon must not weaken the sandbox of the agents):
  - Role: PVCs `create`, `get`, `list`; Deployments `get`, `patch` only for `happier-daemon-<user>` and
    `happiest-nix-<user>`. No `delete` of a PVC.
  - The policy `happiest-daemon-changes`: a PVC only with the name and labels of a workspace, the StorageClass of
    happiest, no data source, at most `workspaceMaxSize` (100Gi). A change of the two Deployments can only add the
    volume `ws-<name>` of the PVC `happiest-ws-<user>-<name>`, mounted at `/workspaces/<name>`. The runtime class,
    the service account, the security context, the images, the commands, the environment and the other volumes do
    not change.
  - The policy `happiest-session-pods`: at most one workspace in a session pod, and the old PVC only with `subPath`.
- Only the user moves data from one workspace to another (the Happier app, the terminal of the daemon pod). The session
  pod of an agent has only its workspace. From 2026-12-05 (question 38, not built yet) a session without a role of
  the work funnel can start a session in another workspace with the MCP tools of Happier (section "MCP").
- The Nix builder of the user sees all workspaces read-only (the GC roots of nix-direnv). A build runs the code of an
  agent. Thus a build of workspace A can read workspace B, and change the store that B uses (question 39).
- Files: the Happier app first (browse, edit, upload, download as zip). Git: section "Git".
- Sync with the laptop, an option for each workspace (built 2026-12-03, VM test `k3s`): Syncthing in the container
  `sync` of the daemon pod (manifest option `sync.enable`, default on). It has the workspaces, its state on the home
  PVC, its REST API only on `127.0.0.1:8384` with a new API key at each start (`/run/happiest/sync`). The user, in
  the terminal of the daemon pod:
  - `happiest-sync id`: the device ID of the daemon (the portal shows it too). The user adds it in Syncthing on the
    laptop.
  - `happiest-sync pair <laptop device ID> [--name laptop]`: the daemon accepts the laptop. The laptop cannot add a
    folder to the daemon (`autoAcceptFolders` off).
  - `happiest-sync share <workspace> laptop`: one workspace with one folder on the laptop (folder ID `ws-<name>`),
    without `.git` and `.direnv` (`.stignore`). The user accepts the folder on the laptop.
  - `happiest-sync unshare <workspace>`, `unpair`, `status`.
  - The connection: discovery and relays of Syncthing (the daemon pod has open egress; no ingress). Only the daemon
    pod has Syncthing: the session pods cannot reach its ports (NetworkPolicy). A new workspace also mounts in the
    container `sync`.
  - Risk: the user and the agent change the same file at the same time. Syncthing keeps a conflict copy.
- Deletion of a workspace: section "Deletion" (questions 40 and 42). Planned, not built.
- Later: backup (IDEA-0007), large data (IDEA-0008).

## Deletion

Questions 40 to 42 (user, 2026-12-03). Planned, not built. The user deletes data of the user without the admin and
without access to the cluster: commands in the terminal of the daemon pod. An agent cannot delete a workspace or the
data of a session: the session pod has no rights in Kubernetes, and only sees its workspace.

What exists, and what this section adds:

| Data | Where | Deletion |
|------|-------|----------|
| A workspace | PVC `happiest-ws-<user>-<name>` | New: `happiest-workspace delete`, with a trash of 7 days |
| A directory of the PVC from before | `happiest-workspaces-<user>`, `/workspaces/<name>` | New: the same command, the same trash |
| The Claude data of a session | PVC `happiest-claude-<user>`, one directory for each session | New: `happiest-session` |
| The Syncthing share of a workspace | home PVC of the daemon | Exists: `happiest-sync unshare`, `unpair` |
| The Nix store | PVC `happiest-nix-<user>` | Exists: garbage collection of Nix (`min-free`) |
| All data of a user | all PVCs and PVs of the user | Exists: `happiest remove` (the admin) |
| Sessions, saved secrets, machines in Happier | the Happier server | Exists: the Happier app |

### A workspace (questions 40 and 42)

`happiest-workspace delete NAME` in the terminal of the daemon pod:

1. The user types the name again to confirm (`--yes NAME` for scripts).
2. The command refuses when a session pod of the user mounts the workspace (the claim of the PVC, or the `subPath`
   of the old PVC). It shows the Happier session ID of each pod (annotation of the pod). The user stops or archives
   these sessions in the app, then runs the command again (question 42).
3. If the container `sync` is there and the workspace is shared: `happiest-sync unshare` (the folder ID
   `ws-<name>`).
4. The command deletes the PVC. Kubernetes keeps it in the state `Terminating` while the daemon pod and the builder
   mount it (the finalizer `kubernetes.io/pvc-protection`). A new session pod cannot use a PVC in this state.
5. A strategic merge patch removes the volume `ws-<name>` and its mounts from the Deployment of the Nix builder,
   then from the Deployment of the daemon (`$patch: delete`; the merge key of `volumeMounts` is `mountPath`).
   Kubernetes replaces the two pods (as for `new`); the terminal ends. Then the PVC goes away, and its PV goes into the
   state `Released`. The data stays on the disk: the StorageClass has `Retain`.
6. The command can run again when it stopped: a missing or `Terminating` PVC is not an error, and the patch removes
   only what is there. `happiest-workspace list` shows a workspace in the state `Terminating`.

The trash (question 40): a released workspace volume stays for `workspaceTrashDays` days (Nix, default 7), then the
job `happiest-trash` deletes it:

- A CronJob in the namespace `happiest-portal` (hourly), with the daemon image and a new command `happiest-trash`.
  Its ClusterRole: `persistentvolumes` `get`, `list`, `patch`. It selects the PVs with the StorageClass of happiest,
  the state `Released`, a `claimRef` in a namespace `happiest-<user>` and with a name `happiest-ws-…`. The time of
  the release: `status.lastPhaseTransitionTime`; if the field is not there, the job writes the annotation
  `happiest.dev/released-at` the first time it sees the PV.
- After the trash time, the job sets `persistentVolumeReclaimPolicy` to `Delete`. Then the provisioner (local-path)
  deletes the directory and the PV (the same step as `happiest remove`).
- An admission policy `happiest-trash` limits the ServiceAccount of the job: only these PVs, only the reclaim policy
  and this annotation change.
- Restore during the trash time: the admin runs `happiest restore-workspace USER NAME` (the CLI of the admin,
  kubectl). It removes the `claimRef` of the PV, makes the PVC with `volumeName`, and adds the volume to the two
  Deployments (as `happiest-workspace new`). The daemon cannot do this: the policy `happiest-daemon-changes` refuses
  `volumeName` (a daemon must not take a volume of another user).
- `happiest remove` deletes the released volumes of the user at once (it does this now).

A directory of the old PVC: the command moves it to `/workspaces/.happiest-trash/<name>.<time>` (the same PVC, thus
fast). `happiest-workspace` deletes the entries older than the trash time each time it runs, and the daemon pod at
the start. `happiest-workspace restore NAME` moves it back. `workspace.Resolve` refuses names that start with `.`:
thus no session can start in the trash.

Changes to the rights of the daemon:

- Role: `persistentvolumeclaims` also `delete`.
- Policy `happiest-daemon-changes`: the operation `DELETE` for PVCs, only for the workspace PVCs of the user (the
  name and the labels of `oldObject`). A change of a Deployment can remove only the volumes `ws-…` and their mounts.
  Now a removal of any volume passes (the check covers only new volumes): this change closes it.

### The data of a session (question 41)

Each session has a directory on the PVC `happiest-claude-<user>` (the `CLAUDE_CONFIG_DIR` of the session): the
transcript and the context for resume. Nothing deletes it now. Happier does not tell the daemon when the user deletes a
session in the app.

- The launcher writes `.happiest-session.json` into the directory at each start: the Happier session ID, the
  folder, the first and the last start.
- `happiest-session list`: ID, folder, last use (the newest file), size, running or not.
- `happiest-session delete ID…`: refuses a running session. A deletion is final (no trash: the user deletes the
  data on purpose).
- `happiest-session prune --older-than 30d [--dry-run]`: the sessions without use for this time, not running.
- Nix option `sessionRetention` (default `null`: off). With a value (for example `"30d"`), the daemon container runs
  the prune once a day.
- After the deletion, a resume of the session in Happier starts Claude without the old context. The app still shows
  the old messages (they are on the Happier server).

### Tests

- Unit tests: the patch with `$patch: delete`, the in-use check, the selection of the trash, the age of a session.
- VM test `k3s`: delete a workspace that a session uses (refused), then after the end of the session (the PVC goes
  away, the PV is `Released`, the pods restart without the volume); the policy refuses the deletion of another PVC
  and the removal of another volume; `happiest-trash` with a trash time of 0 deletes the PV, and leaves the PVs of
  other StorageClasses and other claims; restore of a directory of the old PVC; `happiest-session prune`.

## Environments

Questions 33 and 34 (phase 1). Built and tested in the VM test `k3s`. The user declares the tools of a workspace in
the workspace, with the same file as on the laptop: a `.envrc` of direnv. It can use `use flake` (a devShell),
`use devenv`, `use mise`, `dotenv` or plain `export` lines.

- The session image has `nix`, `direnv` and `nix-direnv`. The first process of the session pod
  (`happiest-session-entry`) starts `happiest-env-load` in the background and then `acp-bridge` at once: Happier
  waits only 60 s for the ACP `initialize` of a custom backend (Happier 0.2.24, three attempts), and a cold build of
  a devShell takes longer.
- `happiest-env-load` finds the `.envrc` in the session folder or above it (only in `/workspaces`), runs
  `direnv export bash` and writes the result to `/tmp/happiest-env/env.sh`. The state is a file in the same folder:
  `building`, `ready`, `failed` or `none`; the log is `/tmp/happiest-env/log`.
- Claude Code runs the file of `CLAUDE_ENV_FILE` (`/etc/happiest/claude-env.sh`) before each Bash command. The file
  loads `env.sh` when it is there. While the environment builds or when it failed, the file writes one line to
  stderr; thus Claude sees the reason. After a change of `.envrc`, Claude (or the user) runs `happiest-env-load`.
- A session has `HAPPIEST=1`. An `.envrc` that needs the laptop (for example a password manager) tests it and
  leaves out these parts. This replaces the file `.happiest/envrc` of the first design.
- The sandbox does not ask for `direnv allow`: the configuration of direnv permits all of `/workspaces`. The check of
  direnv protects a laptop from a foreign repository; in the sandbox the agent can run all code already.
- A workspace without `.envrc` gets nothing: the session image only (question 34). If the environment fails, the
  session works without it.

The Nix store (question 33: one for each user, never shared between users):

- gVisor keeps file locks inside one sandbox. Thus only one sandbox writes the store and its SQLite database: the Nix
  builder of the user, the Deployment `happiest-nix-<user>` (gVisor, the ServiceAccount `happier-session` without
  token, no credential). It owns the PVC `happiest-nix-<user>`.
- Its init container `happiest-nix-seed` copies the closure of the session image into the store (only the missing
  paths), registers it, makes GC roots for it, and writes a marker with the ID of the closure.
- The builder runs `happiest-nix serve`: for each TCP connection on port 7004 one `nix-daemon --stdio
  --force-untrusted`. The sessions are untrusted users of Nix: a repository cannot add caches or keys
  (`accept-flake-config = false` too).
- A session pod mounts the store read-only at `/nix` (the admission policy permits this PVC only read-only). The
  store hides the `/nix` of the image; the closure of the image is in the store. `happiest-nix connect` gives the Nix
  client a Unix socket (`NIX_REMOTE`) and forwards it to the builder.
- The launcher mounts the store only when the marker of its session image is there (the daemon pod mounts the PVC
  read-only to see it). Else the session starts without the store, for example during an update.
- The builder mounts the workspaces read-only: the GC roots of nix-direnv (`.direnv/`) point there. Nix collects
  garbage only when the disk is almost full (`min-free` 5 GiB, `max-free` 20 GiB).
- Nix under gVisor needs a patch (`nix/nix-gvisor-pty.patch`, 2026-12-03): Nix reads the pseudoterminal master of a
  build before the build process opens the slave. Linux waits; gVisor gives `EIO`, and each build fails with
  "unexpected EOF reading a line". The patch keeps a slave open in the parent during the start of the build. Risk:
  if the build process dies before its first message, the build waits (the timeout of `happiest-env-load` stops
  it). To do: report it to gVisor or Nix, then remove the patch. `filter-syscalls = false` (not tested with the
  filter on): the seccomp filter of Nix only blocks setuid bits and extended attributes in builds.
- Egress: the builder needs cache.nixos.org, the session the hosts of flake inputs. Both are open now (question 13).
- NetworkPolicy: only the session pods of the user reach the builder.
- Later: a binary cache on dc1 (IDEA-0009).

## Build gate (step 1 built, IDEA-0010)

The user decided (2026-12-03, questions 43 to 45, 48 and 49): builds that need KVM go through a build gate in
`happiest-proxy` to build machines outside the k3s cluster. The gate holds the credentials of the machines. The
details and the options for the machines are in IDEA-0010. Open: questions 46 and 47 (after the measurements).

Status (2026-12-06): step 1 of 04 is built and tested in the VM test `build-gate` (k3s, and a second VM as the build
machine). It is off while `buildMachines` is empty, thus the instances on dc1 do not change. Not on dc1 yet.

The path of a build:

1. A session runs a Nix command. `happiest-nix connect` forwards it to the Nix builder of the user (port 7004).
2. `happiest-nix serve --gate` asks the gate for the workspace of the source IP of the connection. The gate finds
   the session pod with this IP through the k8s API (the reaper reads the same pods) and the workspace of its
   registration. A pod that no launcher holds has no workspace. Thus the builder needs no token, and the launcher
   does not send an IP. A connection without data (the readiness probe) does not ask.
3. If the workspace is on the list `buildWorkspaces` of the user, the gate gives the entry, and `happiest-nix serve`
   starts `nix-daemon --stdio --force-untrusted --option builders '<the entry>' --option builders-use-substitutes
   true` (07, gap 5). Else it starts the daemon without `builders`. Then a derivation that needs `kvm` fails with
   the message of Nix about the missing feature. If the gate does not answer, the daemon starts without `builders`.
4. The entries of the gate, one for each machine:
   `ssh-ng://happiest-gate-<workspace>-m<index> x86_64-linux - <maxJobs> 1 <features of the machine> kvm`.
   `kvm` is mandatory: only derivations that need `kvm` go there (question 48). A derivation with
   `requiredSystemFeatures` `kvm` (for example `runNixOSTest`) goes there, because the builder has no `/dev/kvm`.
   The projects need no change. One build of Nix can open more than one connection to its entry (the store
   connections; `ssh -O check` for a control master); one entry for each machine keeps all connections of a build
   on one machine. `maxJobs` is the
   smaller of `buildLimits.maxParallel` and the `maxJobs` of the machine. Nix counts the load of each entry in the
   store of the builder, which all sessions of the user share: this is the limit of builds of the user (07, gap 4).
5. Nix starts `ssh` for the host of the gate. In the builder, `ssh` is `happiest-nix ssh` (a link in
   `/lib/happiest-gate/bin`, only in the `PATH` of the builder, not of the session pods): it connects over TCP to
   port 7006 of the proxy, sends the host name without the prefix, prints the output of the `LocalCommand` of Nix
   ("started") when the connection starts, and copies stdin and stdout. It ignores the remote command: the gate
   always runs `nix-daemon --stdio`. Nix gives the host first, then the options. A control command (`-O check`)
   ends with 255, as OpenSSH without a master: then Nix waits for "started". A control master (`-M`) stays local
   (VM test `build-gate`). No key in the builder pod: a build there runs without the sandbox of Nix and as the
   same user.
6. The gate checks the workspace against the list again and takes a connection slot of the user
   (`buildLimits.maxConnections`, default 4 × `maxParallel`: a guard above the limit of Nix), or keeps the
   connection in a queue for `buildLimits.queueTimeout` at most. Then it runs OpenSSH (in the daemon image) to the
   machine of the entry with the credential: `nix-daemon --stdio` there, the host key from `buildMachines` (strict
   check). It copies the bytes in both directions.
7. The builder copies the result into the store of the user.

Credentials (question 49):

- First: the token of the user from the Happier saved secret `HAPPIEST_NIXBUILD_TOKEN`. The launcher takes it out
  of its environment and gives it to the proxy with the registration of the session, as the Claude token. It lives
  only in the memory of the proxy. The gate uses it over SSH as nixbuild.net describes it (the user `tokenUser`,
  default `authtoken`; the variable `NIXBUILDNET_TOKEN` through `SendEnv`, not on the command line; a key that the
  gate makes, which the machine does not need to know).
- Else: the account of the admin. The SSH key is in the Secret `happiest-build-<user>` (key `ssh-key`, out of band),
  mounted only into the container `proxy` (the user `user` of the machine). The gate copies it into a memory volume
  of the container with the mode 0600.
- No credential: the gate refuses the build with a clear message.

Manifest options (all off by default): `buildMachines` (the machines: `host`, `hostKey`, `port`, `user`,
`tokenUser`, `maxJobs`, `features`; `kvm` is necessary), `buildWorkspaces` (user to a list of workspace names, `"*"`
for all other users, also the users of the provisioner; the workspace name `"*"` for all workspaces of the user,
question 112; empty by default), `buildLimits` (`maxParallel`, default 2; `maxConnections`, default 4 ×
`maxParallel`; `queueTimeout`, default `30m`).

A machine with `allBuilds` (question 92; 09; built 2026-12-20, the VM test `build-gate-all`): its entry has no
mandatory feature, and the daemon of the builder cannot build for a workspace on the list. Thus each build of the
workspace goes to the machine. This is for a machine of the admin that builds with the sandbox of Nix, for example
the host of a single-host instance (09). The user of the machine needs no trust at its Nix daemon; the machine must sign its
builds and trust its own key.

- The gate does not write to a cache. The results go only into the store of the user. Thus this step does not
  decide question 46. The list of machines is an option; nixbuild.net is one entry. Thus it does not decide
  question 47.

- The list `buildWorkspaces` prevents a mistake, not an attack: a build in the builder can read all workspaces of
  the user (question 39) and can connect to the gate with another workspace name.
- NetworkPolicy: only the Nix builder of the user reaches port 7006.
- Metrics: `happiest_build_running`, `happiest_build_waiting`, `happiest_builds_total` (by machine, result and
  credential source), `happiest_build_seconds_total`.
- The build machines are outside the cluster (question 45): no secrets on them; egress only to the gate, the cache
  and cache.nixos.org. First nixbuild.net (`eu.nixbuild.net`).
- To check in the VM test: the build hook of the daemon for one connection uses `builders` of `--option`.

## Work funnel (planned, 06, ADR-0016)

Planned 2026-12-05. The design is in 06; the user answered questions 38, 39 and 50 to 72 (05). Step F2 (04) is
built and tested in the VM test `k3s`, not on dc1: the container `funnel`, its PVC, the launcher, the proxy and the
option `instance`. The other parts are planned. The parts that change this document:

- **Daemon pod:** two new containers. `funnel` runs `happiest-funnel serve`, with two Unix sockets in
  `/run/happiest` and the PVC `happiest-funnel-<user>` (a fifth volume of the user). Built. It mounts no workspace:
  `happiest-workspace new` does not change for it. `dispatcher` runs `happiest-funnel dispatch`, with the image of
  the daemon and the home volume of Happier (planned, step F3). The containers and the PVC count for the
  ResourceQuota.
- **Dispatcher:** it uses the Happier CLI and the Happier credential to start sessions and to send messages; a
  limit of sessions for each role; the permission mode of a role (06, "The dispatcher"; questions 55 and 70).
- **Launcher:** it gives the project (the workspace) to the proxy with the registration, and adds the MCP server
  `funnel` to `session/new`, `session/load` and `session/resume` for a session with a role. Built. Since question 80 (built 2026-12-06): the launcher sends
  `HAPPIEST_FUNNEL_TICKET` and the project; the proxy asks the service for the role (`/sessions/bind`) and gives it
  to the launcher in the answer of the registration; `HAPPIEST_FUNNEL_ROLE` is ignored (06, "One backend entry and
  the role from the service"). Planned: the model of a role, and later the environment for the credential kind.
- **Daemon:** after its Happier login, and each 5 minutes, it makes the backend entry `happiest` in the account
  settings and binds the saved secrets `HAPPIEST_*` (question 81; `happiest-ensure-backend`). Built 2026-12-06.
- **Proxy:** the routes `/funnel/mcp` and `/funnel/hook/<event>` (option `--funnel-socket`); it sets the identity
  headers from the registry; it tells the service about each registration and each removal, and sends the full
  list; the list of Happier tools for a session with a role (option `--mcp-role-tool`, manifest `mcpRoleTools`).
  Built. Planned: the credential kind `api-key` in the route `/model` (ADR-0018, step F2b).
- **Session image:** the program `happiest-funnel-hook` and `/etc/claude-code/managed-settings.json` with the hooks
  SessionStart and Stop. The `settings.json` of the user is still not copied (section "Claude configuration").
- **Admission policy** `happiest-session-pods`: no change; the PVC of the funnel stays off its list.
- **Deletion:** `happiest-workspace delete` asks the service first (a claimed task refuses the deletion); the state
  repository of the project goes to a trash directory on the PVC of the funnel for `workspaceTrashDays`; `happiest
  remove` deletes the PVC of the funnel too.
- **Monitoring:** the proxy counts `happiest_funnel_requests_total` (by route and result). Planned: the metrics of
  06, "Interaction with the other parts of happiest".
- **Tests:** the VM test `k3s` has the cases of step F2 (subtests "a second instance" and "work funnel"). The cases
  of the steps F3 to F6 follow.

## Git

The user decided: a session may push from the start (question 12), to the hosts Gitea (the private instance of the
user), GitLab (company) and GitHub (question 17). happiest works on the level of the git protocol, not of a host.
Built and tested in the VM test `k3s` (with `git http-backend` as the host); questions 35 to 37.

- The hosts are a list in Nix, for all users (`gitHosts` of the manifest builder, question 36): a name, the host
  name, the upstream URL (default `https://<host>`), and the HTTP Basic user for a token (GitLab `oauth2`, GitHub
  `x-access-token`). The default list has github.com and gitlab.com; the addon on dc1 sets the real list.
- The credential: the user saves a token as a Happier saved secret and binds it to `HAPPIEST_GIT_TOKEN_<NAME>` in the
  backend `happiest` (as the Claude token). The value is a token, or `user:token` (Gitea needs the user name). The
  launcher gives it to the proxy with the registration; the session pod does not get it. Without a token
  (question 103) a fetch goes to the host with no credential: the host gives a public repository. When the host
  wants a credential (401, 403 or 404), and for each push, the proxy answers with a message that names the
  variable. The session token never goes to the host.
- No list of repositories (question 35): the scope of the token at the host is the limit (a fine-grained token of
  GitHub, a project or group token of GitLab).
- The route `/git/<name>/` of `happiest-proxy` permits git smart HTTP only: `GET …/info/refs?service=…`,
  `POST …/git-upload-pack` (fetch) and `POST …/git-receive-pack` (push). The session authenticates with its session
  token (HTTP Basic password); the proxy puts in the token of the user.
- Push filter (question 37): a push starts with a list of commands (pkt-lines: old ID, new ID, ref name) before the
  pack. The proxy reads the list and refuses the push if a ref does not start with `refs/heads/happiest/` (also
  tags). git shows the reason (`remote: happiest: push refused for …`). One exception: a release that the user
  approved (ADR-0020). The proxy then asks `happiest-funnel` (`POST /sessions/push`) with the session, the repository,
  the ref and the new commit ID.
- The session pod gets git configuration only, as `GIT_CONFIG_*` variables of the launcher:
  `url."<proxy>/git/<name>/".insteadOf` for `https://<host>/`, `git@<host>:` and `ssh://git@<host>/` (also with the user
  `sshUser` of the host, for example `gitea`; question 106), a credential helper that gives the session token, and the
  author.
- The author: `HAPPIEST_GIT_NAME` and `HAPPIEST_GIT_EMAIL` in the backend; default `<user>` and `<user>@happiest`.
- Not part of git: merge requests and pull requests, CI, branch protection. They use the API of each host. The user
  opens them in the web interface. An API route can come later (IDEA-0006).

## Egress

The user decided: the open internet for now (question 13). Thus, Claude Code can use web search and web fetch, and
the model proxy is not the only way out. The manifest builder has an option for the later restriction:

- `sessionEgress = "open"` (default now): the NetworkPolicy permits all egress, except the k8s API and the node.
- `sessionEgress = "restricted"`: DNS and `happiest-proxy` of the user only. A fetch through MCP can replace the web
  access (IDEA-0005).

The rest of the sandbox stays: gVisor, no credential in the pod, no k8s API token, `restricted` Pod Security.

## Monitoring

- `happiest-proxy` serves `GET /metrics` (Prometheus text) on port 7005 of the Service `happier-daemon` in the
  namespace of each user. The NetworkPolicy admits only the namespace `monitoring` (the VictoriaMetrics of dc1).
  The manifest gives the targets (`metricsTargets`) for the scrape configuration of the monitoring addon.
- Metrics (label `user`): `happiest_model_requests_total` (by the status of the upstream or the reason of a
  refusal), `happiest_git_requests_total` (by host and result, also `refused_push` and `no_token`),
  `happiest_mcp_requests_total`, `happiest_registrations_total`, `happiest_reaped_pods_total`, `happiest_sessions`,
  `happiest_claude_token`.
- Logs: dc1 has no log store yet. The components log structured text (`log/slog`); read them with `kubectl logs`.
- No reaper CronJob: the reaper in the proxy also removes the pods of an earlier daemon pod (VM test `k3s`), and
  `happiest remove` removes the pods of a user that goes away. A CronJob would only help when the Deployment of a
  daemon stays at zero pods.

## Limits

Built on 2026-12-03 (VM test `k3s`). The proxy can limit the model requests (`POST /v1/messages`; `count_tokens`
does not count), as a protection of the subscription from an agent in a loop. Manifest option `modelLimits`:

- `perSession`: the requests of one session, since the start of the proxy (a resume counts on).
- `perDay`: the requests of the user from 00:00 UTC.
- Default: 0 (no limit) for both. The subscription has its own limits; a value comes from the first weeks of use.
- A refusal is HTTP 403 in the error format of the Anthropic API (`permission_error`), with the reason. Not 429:
  Claude Code would try again. The metrics: `happiest_model_requests_total{result="limit_session"|"limit_day"}`,
  `happiest_model_requests_today`.
- The other limits stay: CPU and memory of each session pod (`sessionResources`), the ResourceQuota of the namespace.

## Users

One user first, more users later (question 5). The design for more users is ADR-0014 (questions 23 and 24). Built:
the namespace for each user, the admission policy, the StorageClass, the quota. Not built yet: the tokens from the
saved secrets, Keycloak and the portal; the sections above describe the onboarding for the admin.

The owner of a Happier account can run commands in the daemon pod (the machine terminal, the bash RPC). Thus the
daemon pod belongs to its user, and the boundary between users is the namespace:

- Each user gets the namespace `happiest-<user>`: the Deployment `happier-daemon`, the PVCs (StorageClass with the
  reclaim policy `Retain`), a Role only for this namespace, a ResourceQuota and the NetworkPolicies.
- An admission policy (`ValidatingAdmissionPolicy` `happiest-session-pods`, for the service accounts
  `happier-daemon-*`) permits the daemon to create only session pods: the labels of its user and `component=session`,
  `runtimeClassName: gvisor`, the ServiceAccount `happier-session` without token, one container with the session
  image, only `emptyDir` volumes, the ConfigMap `happiest-claude-config`, the PVCs `happiest-claude-<user>`, one
  workspace (`happiest-ws-<user>-<name>`, or `happiest-workspaces-<user>` with `subPath`), and `happiest-nix-<user>`
  read-only.
- The Role of the daemon: pods (create, get, list, delete) only in its namespace; PVCs (create, get, list) and the
  patch of its own Deployment and of its Nix builder for the workspaces (section "Workspaces"). No Secrets.
- The ResourceQuota counts requests (pods, CPU, memory, PVCs, storage); the daemon containers have requests too.
- The StorageClass `happiest-retain` (local-path, reclaim policy `Retain`): the deletion of a PVC does not delete
  the data. `happiest setup` does not need to patch the volumes any more (it still checks them).
- Identity: the Keycloak of dc1, realm `happiest`, groups `happiest-users` and `happiest-admins`. The Keycloak user
  name is the happiest user name.

The onboarding without access to the cluster:

1. The admin adds the user in Keycloak and in the Nix list (`users`), and deploys.
2. The user logs in to the portal (behind Keycloak). The portal shows only the pairing link and a QR code of the
   daemon of this user, and the status. The user approves the link in the Happier app. The portal is read-only:
   it stores no token, and it reads the link from the daemon over the network of the cluster.
3. In the Happier app, the user saves the Claude setup token and the git credentials as saved secrets, and adds the
   custom backend `happiest` with these secrets as environment variables. The daemon decrypts the secrets and gives
   them to `happiest-launch` when a session starts. The launcher gives them to `happiest-proxy` when it registers
   the session. The session pod does not get them.

Logout: the user removes the machine and the saved secrets in the app. Removal of a user: the admin
(`happiest remove`, then the Nix list). The `happiest` CLI is then a tool of the admin.

## Provisioning at the first login (instance happiest-next; ADR-0019, questions 77 to 79)

Built 2026-12-05 and tested in the VM test `k3s` (the second instance, with a test issuer in place of Keycloak);
not on dc1 yet. For the instance `happiest-next` the Keycloak group `happiest-users` is the list of users (one group
for both instances, question 79). The instance `happiest` keeps its Nix list.

- **The portal** of `happiest-next` (`/happiest-next`, its own Keycloak client in the realm `happiest`, made once by
  the admin). After the login of a member of `happiest-users` whose namespace does not exist, the portal shows
  "Your daemon is being made" and asks the provisioner. When the daemon waits for its Happier login, the portal shows
  the pairing links, as today.
- **The provisioner** (`happiest-provision`, Go, in the namespace of the portal, its own ServiceAccount):
  - It takes the access token of the user from the portal, and checks it itself: the signature (JWKS of the realm),
    the issuer, the expiry, the group `happiest-users`. The user name is `preferred_username`; the provisioner
    refuses a name that is not a valid part of a Kubernetes name (lowercase letters, digits, `-`, a maximum
    length).
  - It makes the parts of this user, and only these: the objects of the user in the manifest, from a template.
  - It is idempotent: a second login makes nothing new. It never deletes (no deprovisioning, question 77).
- **The template.** `lib.mkK3sManifest` renders the objects of one user for a placeholder name into a ConfigMap of
  the provisioner. The provisioner puts in the user name and applies the objects (server-side apply, a field
  manager of its own). Thus `mkK3sManifest` stays the one definition of the parts of a user. The objects of the
  cluster (the StorageClass, the admission policies) stay in the manifest of the addon.
- **The limits of the provisioner.** A ClusterRole: namespaces (create, get), and in the namespaces of the instance:
  the kinds of the objects of a user (create, get, patch). It needs `bind` for the one Role of the daemon. An
  admission policy `<instance>-provisioner` permits the ServiceAccount only objects with the labels of the instance
  and of the user, a namespace `<instance>-<user>`, the Role of the daemon with exactly its rules, and the images of
  the instance.
- **The auto-deploy of k3s** does not delete these objects: they are not in the manifest file of the addon.
- **The update of these users** (found on dc1 on 2026-12-06; a default of the agent): a deploy does not update
  objects that are not in the manifest. Thus, at each start, the provisioner applies the current template again to
  each namespace that it made (the annotation `happiest.dev/provisioned`; `started` is completed). The same
  server-side apply and field manager: it changes only what the template changed, it never deletes an object, and
  it does not touch the data. It does not ask Keycloak: a user that left the group is updated too (the admin removes
  users, question 78). A namespace without the annotation (a user of a Nix list) stays with k3s. It logs one line
  for each user (`updated`).
  - The Deployment of the provisioner has the annotation `happiest.dev/template` with a hash of the template: a
    deploy with a new template restarts the provisioner, and thus updates the users.
  - The ClusterRole of the provisioner also has `list` for namespaces. The admission policy checks `CREATE` and
    `UPDATE` with the same rules, with one addition: an update of a PVC keeps the volume that the binder set
    (`volumeName` equal to the old value). A new PVC with a volume stays refused.
  - A changed Deployment restarts the daemon pod of the user (strategy `Recreate`), as for a user of a Nix list;
    the sessions continue with resume.
- **Not here:** the deprovisioning (IDEA-0015, SCIM; question 78), the scrape targets of these users for the
  monitoring, the provisioning for the instance `happiest`.

Defaults of the build (2026-12-05):

- The manifest option `provision.enable` (default off; it needs the portal). `provision.group` (default
  `happiest-users`). `portal.jwksUrl` (default: the JWKS of the issuer) for a test issuer.
- The placeholder user of the template is `zzuserzz`. The letters `u` and `e` are not in the base32 of Nix, thus the
  placeholder cannot be a part of a store path. The check `provision-template` shows at the evaluation that the
  template with a user name is the same text as the objects of this user from `mkK3sManifest`.
- The template is the ConfigMap `happiest-provision-template` (key `template.json`) in the namespace of the portal.
  Its first object is the namespace; each other object must be in the namespace of the user, else the provisioner
  does not start.
- The provisioner listens on port 8080 (`POST /provision`, `GET /healthz`). The portal calls it with the token of
  the login (`--provision-url`). Only the pods of the portal reach it (a NetworkPolicy).
- The server-side apply has no force: a field of another manager is a conflict, and the provisioner stops.
- The provisioner marks its namespaces: the annotation `happiest.dev/provisioned` is `started` before the first
  object and `complete` after the last one. A namespace with `complete` or without the annotation (a user of the Nix
  list) gets nothing. A namespace with `started` (a run that failed) gets all objects again at the next login.
- The ClusterRole `<instance>-provisioner`: `get`, `create`, `patch` on the kinds of the template; `escalate` and
  `bind` only on the Role `happier-daemon` (the server-side apply names the Role in the path). The admission policy
  `<instance>-provisioner` applies only to its ServiceAccount: each object has the label `happiest.dev/user` with a
  valid name and is in the namespace `<prefix>-<user>` of the instance; the Role and the RoleBinding of the daemon
  are exactly those of the template (a CEL value that Nix makes from the template); a Deployment has only the
  images of the instance, no host access and the ServiceAccounts of its user; a Service is a ClusterIP; a PVC has
  the StorageClass of the instance; the only ConfigMap is `happiest-claude-config`.
- The VM test uses the test tool `jwt-test-issuer` (keys, the JWKS, tokens).

## Portal (ADR-0014, questions 30 to 32)

A small read-only web page for the first Happier login of a daemon, for users without access to the cluster.

- URL: `https://dc1.example.org/happiest`, an HTTPRoute on the listener `https` of the Gateway `eg`.
- Login: a `SecurityPolicy` of Envoy Gateway with OIDC against the Keycloak realm `happiest` (client
  `happiest-portal`; the client secret is a Secret out of band). Envoy forwards the access token; the portal checks
  its signature again (JWKS of the realm), the issuer and the expiry, and takes the user from
  `preferred_username` and the groups from `groups`. Only members of `happiest-users` or `happiest-admins` get in.
- A user sees only the own daemon: the pairing links (web and mobile) while the daemon is not logged in, else the
  status. A member of `happiest-admins` sees the status of all users, never their links.
- The daemon publishes the links: while it is not logged in, the start script of the container `daemon` runs
  `happier auth request --json`, writes only the links and the expiry to `/run/happiest/pairing.json` (never the
  claim secret), and runs `happier auth wait`. After the expiry it makes a new request. `happiest-proxy` serves the
  file on the port 7003 (`GET /pairing`), and the state of the login.
- The network: the NetworkPolicy of the daemon permits the port 7003 only from the namespace `happiest-portal`;
  session pods reach only 7001. Each user namespace has the Service `happier-daemon` (port 7003). The portal needs
  no rights in Kubernetes; its NetworkPolicy permits ingress only from the namespace of Envoy.
- The realm: a `KeycloakRealmImport` (realm `happiest`, the groups, the client) in the manifest. The admin makes the
  users (question 32).
- No QR code (question 19: no Go dependency); the page shows the web link and the link for the mobile app.
- Built: `cmd/happiest-portal` (standard library only; the daemon image), the option `portal` of
  `lib.mkK3sManifest` (namespace `happiest-portal`, Deployment, Service, NetworkPolicy, HTTPRoute, SecurityPolicy,
  KeycloakRealmImport). Tested: unit tests (forged tokens, the own links only), VM test `k3s` (without Envoy and
  Keycloak: the network rules, 401 without token), VM test `happier-secrets` (the pairing with a real server).
- Once on dc1, by the admin: in Keycloak, copy the client secret of `happiest-portal` (realm `happiest`) into
  `kubectl -n happiest-portal create secret generic happiest-portal-oidc --from-literal=client-secret=…`; add each
  user (user name = happiest user name) to the group `happiest-users`, the admin also to `happiest-admins`.

## Claude configuration

A session pod sees no home directory. Its Claude configuration (question 16), built on 2026-12-03 (VM test `k3s`):

- The ConfigMap `happiest-claude-config` in the namespace of the user has skills, agents, commands, output styles and
  `CLAUDE.md` (`internal/claudeconfig`). ConfigMap keys cannot hold a path: the keys are `f0`, `f1`, …, and
  `index.json` maps each key to its path.
- From Nix: the manifest option `claudeConfig` (user, or `"*"` for all users, to a directory like `~/.claude`).
- From a laptop: `happiest mirror-claude-config --user <name> [--from ~/.claude]` (devshell: `mirror-claude-config`)
  makes the same ConfigMap with kubectl (the admin). Symlinks are resolved; files that are not text are left out;
  at most 900 KiB. A ConfigMap from Nix replaces it at the next deploy: use one of the two for a user.
- `settings.json` is not copied: its hooks and MCP servers refer to the laptop.
- The session pod mounts the ConfigMap read-only (optional) at `/etc/happiest/claude-config`. Before the agent
  starts, `acp-bridge` copies the files into `CLAUDE_CONFIG_DIR`, and removes the files of an earlier copy that the
  ConfigMap no longer has (`.happiest-managed.json`). Other files of the session directory stay.
- The `.claude/` directory and `CLAUDE.md` of the repository come with the workspace.

## Delivery

As agentbot:

- The flake exports `lib.mkK3sManifest { pkgs; … } -> YAML` with the attribute `images` (the daemon image and the
  session image). All documents are JSON. No Secret objects, `imagePullPolicy: Never`.
- `~/nixos-config`: `modules/nixos/k3s-addons/files/happiest.nix` (the input `happiest`) and the `requires`
  entry `happiest = [ "gvisor" ]`. happiest does not use the agent gateway of dc1: the credentials are personal
  (ADR-0018, question 17), and the gateway cannot filter push refs.
- Secrets out of band, for each user, in the namespace `happiest-<user>`: the Happier credential, the setup token, the
  git credentials.
- **A second instance on the same cluster** (the user, 2026-12-05): the version with the work funnel (06) runs on
  dc1 beside the instance that people test now, never in its namespaces. Built 2026-12-05 (step F2) and tested in the
  VM test `k3s` (two instances in one cluster). The addon `files/happiest-next.nix` of `~/nixos-config` (commit
  `9d0d9d1` there); not deployed yet:
  - A manifest option `instance` (default `happiest`) is the prefix of each name that the cluster shares: the
    namespaces (`<instance>-<user>`, `<instance>-portal`), the StorageClass, the admission policies and their
    bindings, the ClusterRole of the trash job, the HTTPRoute path of the portal.
  - The namespace of a user has the labels `app.kubernetes.io/name=<instance>` and `happiest.dev/instance`. The
    bindings of the admission policies select these labels. Reason: the bindings of an older revision select
    `app.kubernetes.io/name=happiest`; they must not match the namespaces of a second instance. `happiest status`
    lists only the users of the instance of `--namespace-prefix`.
  - The work funnel is off by default (`funnel.enable`), thus an instance without it does not change. The instance
    `happiest-next` sets it.
  - `~/nixos-config` has its own input `happiest-next` (the same repository at a newer revision). The input
    `happiest` of the instance that people test stays at its revision.
  - The funnel version on dc1: `instance = "happiest-next"`, only the user `sven`, no portal (`portal.enable =
    false`). The onboarding: `happiest setup --namespace-prefix happiest-next --user sven` from the laptop. A portal
    later needs one more client in the Keycloak realm `happiest`.
  - Each user gets a second daemon, thus a second machine in the Happier account, and backend entries for the roles
    (06).

## Updates

The versions come from the flake of happiest; a deploy of `~/nixos-config` brings them to dc1.

| Part | Where it is pinned | How to update |
|------|--------------------|---------------|
| Happier (daemon image) | `nix/happier/package.nix` (the version, the hashes) and its `package-lock.json` | the `passthru.updateScript` of the package, from the root of the repository |
| claude-agent-acp and Claude Code (session image) | `nix/adapter/` (lock file, the manifest of the Agent SDK), `npmDepsHash` | devshell: `update-adapter VERSION` (or `latest`); Claude Code is the version that the Agent SDK expects |
| nixpkgs (Nix, git, the tools) | `flake.lock` | `nix flake update nixpkgs` |
| happiest itself | the input `happiest` in `~/nixos-config` | `nix flake update happiest` there |

The procedure:

1. Change the pin in happiest. Then `check` (all checks, also the VM tests).
2. When the adapter or the ACP client changes: `smoke-host` (uses Claude turns of the user).
3. Commit. Update the input `happiest` in `~/nixos-config`, and deploy (the user).
4. On dc1, k3s applies the new manifest. The Deployments get the new images: the daemon pod restarts (strategy
   `Recreate`), and the running sessions continue with resume. The Nix builder copies the closure of the new session
   image into the store; until its marker exists, new sessions start without the store of the user (section
   "Environments"). The old store paths stay until the GC of the builder (`min-free`).
5. Check: `happiest status --user <name>` (the admin), a session from the app.

## kagent fit (ADR-0009)

| Dependency of the `k8s-pod` runtime | With kagent 1.0.1 |
|-------------------------------------|-------------------|
| ACP to the sandbox | No. A2A only; an ACP to A2A adapter in the `kagent` runtime |
| The model through `happiest-proxy`, no key in the sandbox | Probably (a base URL in the model configuration); to check |
| The subscription (setup token, bearer) instead of an API key | No for the kind `subscription`: the harness takes an API key; a proxy must turn it into the bearer token. Yes for the kind `api-key` (ADR-0018, planned) |
| Workspace on a volume | Yes, `/data/workspace` |
| Claude configuration of a session on a volume (resume) | Its own session store; to check |
| The MCP server of Happier through `happiest-proxy` | Unknown |
| The approval of each tool call (ACP `session/request_permission`) | No: only MCP tools with `requireApproval` |
| Replay of a session after a reconnect | No |
| Git through `happiest-proxy` (insteadOf rules in the sandbox) | Probably (git configuration in the image); to check |
| The environment of the workspace (`CLAUDE_ENV_FILE`, the store of the user read-only, the Nix builder) | Unknown: a start command, a second volume and a network path in the pod of the agent; to check |
| Only the workspace of the session (one PVC, or a `subPath` of the old PVC) | Probably (the PVC of the agent); `subPath`: to check |
| The Claude configuration of the user (a ConfigMap, copied into the configuration directory by `acp-bridge`) | Unknown: a ConfigMap volume and a step before the start of the agent; to check |
| Builds with KVM through the build gate (IDEA-0010) | Yes: the gate is in `happiest-proxy` and the Nix builder, not in the runtime |
| The MCP server `funnel` through `happiest-proxy` (06) | Unknown, as the MCP server of Happier |
| The hooks of Claude Code for the funnel: managed settings and the hook program in the sandbox (06) | Unknown: files in the image of the agent; to check |
| The worktrees of a workspace, each with its own environment (06, "Code") | Probably (paths on the volume of the workspace); to check |

## Local backend (ADR-0007, superseded, deleted)

The podman backend `bin/happier-claude-sandbox`, its image and its VM test `sandbox` were deleted on 2026-12-01
(question 15). The last state is in git history, commit `e684daa`. The spike `sandbox-vm` keeps its results.
