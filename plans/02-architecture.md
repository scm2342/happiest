# 02 – Architecture

The decisions are in ADR-0008 (Kubernetes on dc1, Proposed), ADR-0009 (the way to kagent), ADR-0010 (Go) and
ADR-0011 (the subscription). The answers of the user of 2026-12-01 are in 05.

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
- The image comes from Nix: Happier from `nixpackages` (flake input `mypackages`, the same input as
  `~/nixos`), the binaries of happiest, git, bash.
- `HOME` is on the PVC `happier-home-<user>`: the credential and the machine identity of Happier stay across
  restarts. The login is interactive and happens once (no Secret): the container `daemon` waits until Happier is
  logged in and tells the user to run `happiest setup` (section "Onboarding"). Then the container starts
  `happier daemon start-sync`.
- Before the start, the container deletes `daemon.state.json` of an earlier container. A new container has a new PID
  namespace; the new daemon can get the PID that the file names, and Happier then refuses to start
  (`DaemonStopIncompleteError`, found on dc1 on 2026-12-01 after a restart).
- The daemon registers `happiest-launch` as a custom ACP backend, with "Supports session resume" on.
- The daemon sees the workspaces at `/workspaces` (PVC `happiest-workspaces`): Happier reads files, diffs and the
  git state of a session directory.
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

A reaper in the launcher (`happiest-launch --reap`, a CronJob) deletes session pods whose daemon pod UID is not
the current one, and pods older than the maximum age.

## Session pod

| Property | Value | Reason |
|----------|-------|--------|
| Runtime | `runtimeClassName: gvisor` | Its own kernel boundary (01, goal 1) |
| Security | Pod Security `restricted`; non-root; read-only root; all capabilities dropped | Platform default |
| Service account | `happier-session`, `automountServiceAccountToken: false` | No token for the k8s API |
| Model credential | `CLAUDE_CODE_OAUTH_TOKEN` = the session token; the proxy puts in the setup token | ADR-0011 (R8) |
| Model | `ANTHROPIC_BASE_URL=http://<daemon pod IP>:7001/model` (`happiest-proxy`) | No key in the sandbox |
| Process | `acp-bridge` (Go, TCP :7000 to stdio) starts `claude-agent-acp` for one connection | The adapter speaks only stdio |
| Image | `image-session`: `acp-bridge`, `claude-agent-acp` 0.112.0 (`nix/adapter`, lock file), bash, coreutils, git, ripgrep, curl, jq | `nix/images.nix` |
| Claude Code | `claude-code` from nixpkgs with the manifest of the pinned Agent SDK (2.1.331), `CLAUDE_CODE_EXECUTABLE`; npm installs the SDK without its unpatched binary | As in agentbot (`nix/adapter.nix`) |
| Workspace | PVC `happiest-workspaces-<user>` at `/workspaces` | The same path as in the daemon (R2) |
| Claude configuration | PVC `happiest-claude-<user>`, `subPath: <session key>`, at `/claude` (`CLAUDE_CONFIG_DIR`). The launcher makes the directory first (else the kubelet makes it as root) | Resume (R4) |
| Egress | open for now; the manifest option `sessionEgress` (section "Egress") | Question 13 |
| Ingress | NetworkPolicy: only the daemon pod of the user, port 7000 | Only the launcher talks ACP |
| Readiness | `acp-bridge` serves `GET /ready` on :7002; ready when `happiest-proxy` answered once | A TCP probe on :7000 would use the one connection; the NetworkPolicy admits a new pod only after some time (spike `k3s-vm`) |
| Limits | requests and limits for CPU and memory; `activeDeadlineSeconds` | Values in the manifest builder |

`acp-bridge` accepts one connection, starts the adapter, and stops when the connection closes. When the adapter
stops, the pod ends (`restartPolicy: Never`). A new connection for the same session is a new pod with
`session/load`.

## happiest-proxy (ADR-0012)

One process for each user, in the daemon pod (Go, ADR-0010). It holds all credentials of the user except the
Happier credential. Each request of a session pod carries the session token (as the bearer token, or in the git
credential); the proxy refuses a token of a session that is not registered. Routes:

- `/model/…` (ADR-0011): to `https://api.anthropic.com`. Claude Code in the session pod has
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

## Storage

The cluster has one node. Thus, `local-path` volumes with `ReadWriteOnce` can be mounted by the daemon and by
the session pods at the same time. With more nodes, this needs `ReadWriteMany` or one node for the namespace.

- `happiest-workspaces`: one directory for each project, `/workspaces/<project>`. Clone and push: section "Git".
  ADR-0015 replaces it (section "Workspaces").
- `happiest-claude`: one directory for each session.
- `happier-home`: the state of the daemon.

## Workspaces (ADR-0015, not built yet)

Questions 25 to 29. A workspace is an object of its own: a name, one PVC, a size, a life cycle. Sessions, and later
kagent agents, use a workspace; it stays when they stop.

- One PVC for each workspace. The daemon pod mounts all workspaces of the user at `/workspaces/<name>` (Happier
  reads the files there). A session pod mounts only its workspace, at the same path.
- Only the user moves data from one workspace to another (the Happier app, the terminal of the daemon pod). An agent
  cannot.
- Files: the Happier app first (browse, edit, upload, download as zip). Git: section "Git".
- Sync with the laptop, an option for each workspace: Syncthing in the daemon pod, one workspace with one folder on
  the laptop, without `.git`. The pairing with the device ID of Syncthing (the portal shows it, ADR-0014).
- A new workspace (question 29): the user runs `happiest workspace new <name>` in the terminal of the daemon pod.
  The daemon makes the PVC (the admission policy limits the StorageClass and the size), then a rollout of its own
  pod. Running sessions continue with resume. To check: whether the MCP tools of Happier in a session can use
  file functions of the daemon (then an agent can reach other workspaces).
- Later: backup (IDEA-0007), large data (IDEA-0008).

## Environments (not built yet)

Questions 33 and 34 (phase 1). The user declares the tools of a workspace in the workspace, with the same file as on the
laptop: a `.envrc` of direnv. It can use `use flake` (a devShell), `use devenv`, `use mise`, `dotenv` or plain
`export` lines.

- The session image gets `nix`, `direnv` and `nix-direnv`. The launcher starts the adapter with
  `direnv exec <session folder> …`. direnv finds the `.envrc` in the session folder or above it, in the workspace.
  The commands of Claude Code start from the adapter, thus they get the environment.
- If `.happiest/envrc` exists, it replaces `.envrc` (for an `.envrc` that needs the laptop, for example a password
  manager).
- The sandbox does `direnv allow` itself. The check of direnv protects a laptop from a foreign repository; in the
  sandbox the agent can run all code already.
- A workspace without `.envrc` gets nothing: the session image only (question 34).
- If the environment fails, the session starts without it, and the session shows the error.
- One `/nix` PVC for each user (`happiest-nix-<user>`), for all workspaces of the user (question 33). It is never
  shared between users. The admission policy must permit it.
- The PVC hides the `/nix` of the session image (the adapter, Claude Code). An init container copies the closure of
  the image into the PVC (only the missing paths) and registers it in the database of Nix.
- After a change of `.envrc`, start a new session, or run `direnv exec . <command>`.
- Egress: Nix needs cache.nixos.org and, for flake inputs, the git hosts. With the restriction of egress, these
  go through the proxy.
- To check first: how long Happier waits for the ACP `initialize`. The first build of a devShell can take minutes.
  If Happier does not wait, the adapter starts at once and the environment loads in the background.
- Later: a binary cache on dc1 (IDEA-0009).

## Git

The user decided: a session may push from the start (question 12), to the hosts Gitea (the private instance of the
user), GitLab (company) and GitHub (question 17). happiest works on the level of the git protocol, not of a host:

- Git smart HTTP is the same on all hosts: `info/refs`, `git-upload-pack` (fetch), `git-receive-pack` (push).
- The only difference for git is the credential: HTTP Basic with a token, and a user name convention of each host
  (GitLab `oauth2`, GitHub `x-access-token`, Gitea the user name). This is configuration.
- The route `/git/<host>/` of `happiest-proxy` forwards to `https://<host>/`. For each host the manifest builder
  has: the base URL, the Secret with the credential (out of band), the permitted repositories (patterns), and the
  permitted push refs (default `refs/heads/happiest/`).
- Push filter: a push starts with a list of commands (pkt-lines: old ID, new ID, ref name) before the pack. The
  proxy reads the list and refuses the push if a ref is not permitted. It does not need to read the pack.
- The session pod gets git configuration only: `url."http://<proxy>/git/<host>/".insteadOf` for
  `https://<host>/` and `git@<host>:`, and a credential helper that gives the session token. No credential of a host
  is in the pod.
- Commits have the name and e-mail of the user (manifest builder).
- Not part of git: merge requests and pull requests, CI, branch protection. They use the API of each host. The user
  opens them in the web interface. An API route can come later (IDEA-0006).

## Egress

The user decided: the open internet for now (question 13). Thus, Claude Code can use web search and web fetch, and
the model proxy is not the only way out. The manifest builder has an option for the later restriction:

- `sessionEgress = "open"` (default now): the NetworkPolicy permits all egress, except the k8s API and the node.
- `sessionEgress = "restricted"`: DNS and `happiest-proxy` of the user only. A fetch through MCP can replace the web
  access (IDEA-0005).

The rest of the sandbox stays: gVisor, no credential in the pod, no k8s API token, `restricted` Pod Security.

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
  image, only `emptyDir` volumes and the PVCs `happiest-workspaces-<user>` and `happiest-claude-<user>`.
- The Role of the daemon: pods (create, get, list, delete) only in its namespace. No Secrets, no PVCs.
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

A session pod sees no home directory. Its Claude configuration (question 16):

- A list in the manifest builder: skills, agents, commands and a `CLAUDE.md` as Nix paths. Nix makes a ConfigMap
  of them; the session pod mounts it read-only into `/claude` (beside the session directory on the PVC).
- Optional: a devshell command `mirror-claude-config` makes the same ConfigMap from `~/.claude` of the laptop
  (skills, agents, commands, `CLAUDE.md`; symlinks resolved). `settings.json` is not mirrored: its hooks and MCP
  servers refer to the laptop.
- The `.claude/` directory and `CLAUDE.md` of the repository come with the workspace.

## Delivery

As agentbot:

- The flake exports `lib.mkK3sManifest { pkgs; … } -> YAML` with the attribute `images` (the daemon image and the
  session image). All documents are JSON. No Secret objects, `imagePullPolicy: Never`.
- `~/nixos-config`: `modules/nixos/k3s-addons/files/happiest.nix` (the input `happiest`) and the `requires`
  entry `happiest = [ "gvisor" ]`. happiest does not use the agent gateway of dc1: the credentials are personal
  (ADR-0011, question 17), and the gateway cannot filter push refs.
- Secrets out of band, for each user, in the namespace `happiest-<user>`: the Happier credential, the setup token, the
  git credentials.

## kagent fit (ADR-0009)

| Dependency of the `k8s-pod` runtime | With kagent 1.0.1 |
|-------------------------------------|-------------------|
| ACP to the sandbox | No. A2A only; an ACP to A2A adapter in the `kagent` runtime |
| The model through `happiest-proxy`, no key in the sandbox | Probably (a base URL in the model configuration); to check |
| The subscription (setup token, bearer) instead of an API key | No: the harness takes an API key; a proxy must turn it into the bearer token (ADR-0011) |
| Workspace on a volume | Yes, `/data/workspace` |
| Claude configuration of a session on a volume (resume) | Its own session store; to check |
| The MCP server of Happier through `happiest-proxy` | Unknown |
| The approval of each tool call (ACP `session/request_permission`) | No: only MCP tools with `requireApproval` |
| Replay of a session after a reconnect | No |
| Git through `happiest-proxy` (insteadOf rules in the sandbox) | Probably (git configuration in the image); to check |
| The environment of the workspace (`direnv exec`, a `/nix` PVC for each user) | Unknown: a start command and a second volume in the pod of the agent; to check |

## Local backend (ADR-0007, superseded, deleted)

The podman backend `bin/happier-claude-sandbox`, its image and its VM test `sandbox` were deleted on 2026-12-01
(question 15). The last state is in git history, commit `e684daa`. The spike `sandbox-vm` keeps its results.
