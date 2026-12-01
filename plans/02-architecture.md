# 02 – Architecture

The decisions are in ADR-0008 (Kubernetes on dc1, Proposed) and ADR-0009 (the way to kagent, Accepted). The
podman design of ADR-0007 is at the end ("Local backend").

## Overview

```
                                 namespace happiest (k3s on dc1)
┌──────────────────────────────────────────────────────────────────────────────────────────────┐
│ happier-daemon (Deployment, runc, trusted)              Secret: Happier account credential     │
│   happier daemon ──spawn (cwd, HAPPIER_SESSION_ID)──▶ happiest-launch (custom ACP backend)    │
│        ▲                                                │ k8s API: create/delete session pod  │
│        │ relay (Happier Cloud or self-hosted, Q2)       │ ACP over TCP :7000 ───────────────┐ │
│        │                                                │ MCP proxy :7001 ◀──────────────┐  │ │
│ session pod <id> (runsc, restricted, no secret)         │                                │  │ │
│   acp-bridge :7000 ⇄ claude-agent-acp ⇄ claude ─────────┼── MCP of Happier ──────────────┘  │ │
│   /workspaces (PVC)   /claude (PVC, subPath <id>)  ◀────┼───────────────────────────────────┘ │
└───────────────────────────────┬──────────────────────────────────────────────────────────────┘
                                │ only egress (NetworkPolicy): DNS, daemon :7001 (MCP and model proxy)
┌───────────────────────────────▼──────────────────────────────────────────────────────────────┐
│ agent gateway (namespace agent-gateway): /anthropic (key injected), git, /packages           │
│ identity: projected token of the service account happier-session (agent-roles.nix)          │
└──────────────────────────────────────────────────────────────────────────────────────────────┘
```

## Happier daemon

- A Deployment with one replica and the strategy `Recreate`: two daemons with the same machine identity must not
  run at the same time.
- The image comes from Nix: the Happier CLI (pinned), Node, git, and `happiest-launch`.
- `HOME` is on a PVC (`happier-home`): the machine identity and the daemon state stay across restarts. The account
  credential (`access.key`) comes from a Secret, made out of band. The manifest never contains a secret.
- The daemon registers `happiest-launch` as a custom ACP backend, with "Supports session resume" on.
- The daemon sees the workspaces at `/workspaces` (PVC `happiest-workspaces`): Happier reads files, diffs and the
  git state of a session directory.
- Spike K0-1 must show that the daemon runs in a pod without a terminal, starts after a restart, and keeps its
  machine identity.

## Launcher (`happiest-launch`)

Go (ADR-0010), a static binary; the k8s API with the token of the service account (the model of the calls:
`packages/agent-runtime/src/k8s.ts` in agentbot). Happier starts it as the ACP subprocess. For each start:

1. Read `HAPPIER_SESSION_ID` and the working directory. A start without a session ID (a capability probe) gets a
   short-lived pod without a configuration volume.
2. Make the session pod `hl-<session ID>` (unsafe characters replaced), with the labels of the session and the UID
   of the daemon pod. Delete an old pod with the same name first.
3. Wait until the pod is ready (timeout: a default of 120 s). Connect to `<pod IP>:7000`.
4. Copy stdin to the TCP stream and the TCP stream to stdout. Change `session/new` and `session/load`: each MCP URL
   on `127.0.0.1:<port>` of the daemon becomes `http://<daemon pod IP>:7001/<token>/<port>/…` (section "MCP").
5. On SIGTERM, SIGINT, SIGHUP, stdin EOF or the end of the TCP stream: delete the pod (grace 0) and stop.

The runtime interface of ADR-0009 sits between steps 1 and 4: `start(session) -> ACP stream`, `stop(session)`.
The first runtime is `k8s-pod`.

A reaper in the launcher (`happiest-launch --reap`, a CronJob) deletes session pods whose daemon pod UID is not
the current one, and pods older than the maximum age.

## Session pod

| Property | Value | Reason |
|----------|-------|--------|
| Runtime | `runtimeClassName: gvisor` | Its own kernel boundary (01, goal 1) |
| Security | Pod Security `restricted`; non-root; read-only root; all capabilities dropped | Platform default |
| Service account | `happier-session`, `automountServiceAccountToken: false` | No token for the k8s API |
| Model credential | a placeholder `CLAUDE_CODE_OAUTH_TOKEN`; the launcher proxy puts in the setup token | ADR-0011 (R8) |
| Model | `ANTHROPIC_BASE_URL=http://<daemon pod IP>:7001/<token>/anthropic` (the launcher proxy) | No key in the sandbox |
| Process | `acp-bridge` (Go, TCP :7000 to stdio) starts `claude-agent-acp` for one connection | The adapter speaks only stdio |
| Claude Code | `claude-code` from nixpkgs with the manifest of the pinned Agent SDK, `CLAUDE_CODE_EXECUTABLE` | As in agentbot |
| Workspace | PVC `happiest-workspaces` at `/workspaces` | The same path as in the daemon (R2) |
| Claude configuration | PVC `happiest-claude`, `subPath: <session ID>`, at `/claude` (`CLAUDE_CONFIG_DIR`) | Resume (R4) |
| Egress | NetworkPolicy: DNS, the gateway, the daemon :7001 | No other way out (question 13) |
| Ingress | NetworkPolicy: only the daemon pod, port 7000 | Only the launcher talks ACP |
| Limits | requests and limits for CPU and memory; `activeDeadlineSeconds` | Values in the manifest builder |

`acp-bridge` accepts one connection, starts the adapter, and stops when the connection closes. When the adapter
stops, the pod ends (`restartPolicy: Never`). A new connection for the same session is a new pod with
`session/load`.

## Model proxy (ADR-0011)

The launcher proxy also forwards the model requests of its session to `https://api.anthropic.com`. It replaces the
placeholder bearer token with the setup token from the Secret `claude-oauth` (namespace `happiest`, out of band). It
permits only the paths that spike K0-3 finds necessary (at least `POST /v1/messages`). The daemon pod has egress to
`api.anthropic.com`; the session pod has none. The agent gateway of dc1 is the second option (ADR-0011).

## MCP

Happier gives each session an MCP server on `127.0.0.1:<port>` of the daemon pod. The session pod cannot reach the
loopback of an other pod. The launcher opens a proxy on `:7001` of the daemon pod. It forwards only paths with the
token and the port of its own session, to `127.0.0.1:<port>`. The NetworkPolicy permits session pods to reach
`:7001` of the daemon pod only.

## Storage

The cluster has one node. Thus, `local-path` volumes with `ReadWriteOnce` can be mounted by the daemon and by
the session pods at the same time. With more nodes, this needs `ReadWriteMany` or one node for the namespace.

- `happiest-workspaces`: one directory for each project, `/workspaces/<project>`. How a project gets there (clone,
  credentials, push) is question 12.
- `happiest-claude`: one directory for each session.
- `happier-home`: the state of the daemon.

## Delivery

As agentbot:

- The flake exports `lib.mkK3sManifest { pkgs; … } -> YAML` with the attribute `images` (the daemon image and the
  session image). All documents are JSON. No Secret objects, `imagePullPolicy: Never`.
- `~/nixos-config`: `modules/nixos/k3s-addons/files/happiest.nix` (the input `happiest`), the `requires` entry
  `happiest = [ "gvisor" "agent-gateway" ]`, and the role `happier-session` in `k3s-addons/agent-roles.nix`.
- Secrets out of band: the Happier credential in the namespace `happiest`.

## kagent fit (ADR-0009)

| Dependency of the `k8s-pod` runtime | With kagent 1.0.1 |
|-------------------------------------|-------------------|
| ACP to the sandbox | No. A2A only; an ACP to A2A adapter in the `kagent` runtime |
| The model through a proxy, no key in the sandbox | Probably (a base URL in the model configuration); to check |
| The subscription (setup token, bearer) instead of an API key | No: the harness takes an API key; a proxy must turn it into the bearer token (ADR-0011) |
| Workspace on a volume | Yes, `/data/workspace` |
| Claude configuration of a session on a volume (resume) | Its own session store; to check |
| The MCP server of Happier through the launcher proxy | Unknown |
| The approval of each tool call (ACP `session/request_permission`) | No: only MCP tools with `requireApproval` |
| Replay of a session after a reconnect | No |

## Local backend (ADR-0007, superseded)

`bin/happier-claude-sandbox` starts one rootless podman container with `runsc` for each session on the host of the
Happier daemon. The VM test `sandbox` tests it (spike `sandbox-vm`). It stays as a local backend until question 15
is answered. Its design: mounts at the same paths, a configuration directory for each session, auth from
`$HCS_STATE_DIR`, cleanup on SIGTERM and `--reap`; the header of the script lists the settings. For NixOS:
`virtualisation.podman.extraRuntimes = [ pkgs.runc pkgs.gvisor ];`.
