# ADR-0008: Kubernetes on dc1, with the pattern of the agent platform

- Status: Proposed
- Date: 2026-12-01
- Supersedes: ADR-0007

## Context

ADR-0007 put each session into a podman container under gVisor on one host. The user wants the sessions on
Kubernetes instead (2026-12-01): on the k3s cluster of the host dc1 (`~/nixos-config`), in the same way as
agentbot (another project). Later, kagent can become the runtime (ADR-0009).

dc1 already has (`~/nixos-config`, `modules/nixos/`):

- k3s with gVisor as a containerd runtime and a RuntimeClass `gvisor` (`gvisor.nix`, addon `gvisor`).
- The agent gateway (agentgateway, addon `agent-gateway`). It is the only holder of the upstream credentials. Agent
  pods send a projected service-account token; `k3s-addons/agent-roles.nix` declares which role may use which
  route (`model`, `git` for one repository, `packages`).
- A package cache (addon `package-cache`), an OpenTelemetry collector, and monitoring.
- Addons from flake inputs: an application flake exports `lib.mkK3sManifest`; its images are built by Nix and
  preloaded into k3s (`k3s-addons.nix`, `images`). Nothing is pulled from a registry.

agentbot runs its agents as gVisor pods with no long-lived secret, NetworkPolicies that permit only DNS, the
gateway and the orchestrator, and Claude Code from Nix (`claude-code` with the pinned manifest of the Agent SDK,
`CLAUDE_CODE_EXECUTABLE`).

The spikes of ADR-0007 stay valid for the parts that do not depend on podman: the adapter `claude-agent-acp`
(spike `claude-agent-acp-host`) and the life cycle of a session (spike `sandbox-vm`).

## Decision

Run happiest as an addon of the k3s cluster on dc1, in the namespace `happiest`:

- **Happier daemon**: a Deployment (one replica, runc, trusted). It holds the Happier account credential (a
  Secret, made out of band). Its custom ACP backend is the launcher.
- **Launcher** (`happiest-launch`): for each Happier session, it makes one session pod with
  `runtimeClassName: gvisor`, and connects the ACP stream of the pod to its own stdin and stdout. It removes the
  pod when Happier stops the backend.
- **Session pod**: Claude Code and `claude-agent-acp` from a Nix image, no long-lived secret, Pod Security
  `restricted`. The model, git (fetch and push of `happiest/…` branches, any host) and the MCP server of Happier
  through `happiest-proxy`, one for each user in the daemon pod; it holds the credentials. Egress is open for now
  (question 13).
- **Users**: one Happier daemon for each user; Phase 1 has one user (question 5).
- **Storage**: the workspaces and the Claude configuration of each session on PersistentVolumeClaims, at the same
  paths in the daemon and in the session pods.
- **Delivery**: the flake exports `lib.mkK3sManifest` and the images. `~/nixos-config` gets the addon
  `happiest.nix` (requires `gvisor`).
- **Not the agent gateway of dc1**: the credentials are personal (ADR-0011, question 17), and the gateway cannot
  filter the refs of a push. The gateway stays an option for company credentials.

The details are in 02.

## Consequences

- The isolation and the credential handling are the same as for the other agents on dc1. The sandbox holds no
  model credential.
- No podman on a host, no Happier daemon outside the cluster.
- The model credential: ADR-0011 (the subscription of the user through `happiest-proxy`, ADR-0012).
- happiest has its own proxy (model, git, MCP) instead of the agent gateway: more code of ours, but no change to
  the shared gateway and no personal credential in it.
- With open egress (question 13), a session can send its workspace to any host. The manifest option
  `sessionEgress` prepares the restriction.
- The MCP server of Happier listens on the loopback of the daemon pod. The launcher must make it reachable for
  the session pod (02, "MCP").
- New unknowns: the Happier daemon in a pod (spike K0-1), ACP over the network into a gVisor pod (K0-2).
- The podman wrapper (`bin/happier-claude-sandbox`) is deleted (question 15; last state in commit `e684daa`).

## Related ideas

- IDEA-0001 (kagent as the runtime): makes it easier. The sessions already run on Kubernetes, behind the launcher
  (ADR-0009).
- IDEA-0002 (Rivet Sandbox Agent): makes it less necessary. The launcher gives the network transport.
- IDEA-0003 (egress allowlist): makes it easier (the gateway-only NetworkPolicy of the platform exists). Parked:
  egress is open for now (question 13).
- IDEA-0005 (web fetch through MCP): makes it easier. The option `sessionEgress = "restricted"` needs it.
- IDEA-0004 (image from Nix): promoted. k3s on dc1 preloads images from Nix.
