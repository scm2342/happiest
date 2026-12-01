# happiest

Sandboxed Claude Code sessions for [Happier](https://happier.dev) on the k3s cluster of dc1: the Happier daemon
runs in the cluster, and each session runs in its own gVisor pod with no credential; the model is reached only
through the agent gateway of the cluster. You control the sessions from more than one device. The agent continues
to work when you are offline. kagent can become the runtime later.

```
happier-daemon pod ──spawn──▶ happiest-launch ──k8s API──▶ session pod (runsc): acp-bridge ⇄ claude-agent-acp ⇄ claude
                                     └──── ACP over TCP ─────────┘                         └──▶ agent gateway ──▶ Anthropic
```

## Status

**Early. Not ready for use.** Phase 0 (spikes), refer to `plans/04-roadmap.md`. The design changed on 2026-12-01
from podman on one host (ADR-0007) to Kubernetes (ADR-0008). The Kubernetes parts do not exist yet.

| Part | Status |
|------|--------|
| Adapter `claude-agent-acp` 0.112.0 on the host: CLAUDE.md, skills, file writes, `session/load` in a new process, a loopback MCP server, subscription login | Tested 2026-11-25 (`plans/spikes/claude-agent-acp-host.md`) |
| Wrapper: arguments, mounts, secret handling, SIGTERM, reap | Tested offline with a fake podman (`check`) |
| Podman local backend: mounts, `keep-id`, loopback MCP, isolation, resume, cleanup under gVisor; with a stub agent | Tested in a NixOS VM (`check`, `plans/spikes/sandbox-vm.md`) |
| The Happier daemon in a pod; the launcher; session pods; the manifest | **Not built** (plan 04, K0-1 and K0-2) |
| Claude through the agent gateway of dc1 | **Not tested** (K0-3) |
| A real Happier session through the custom backend | **Not tested** |
| Claude Code with your subscription (setup token) through the launcher proxy | **Decided, not tested** (ADR-0011, K0-3) |

## Use

The design is in `plans/02-architecture.md`. The open decisions are in `plans/05-open-questions.md`.

```sh
nix develop            # or: direnv allow
check                  # all offline checks and VM tests
```

The deployment on dc1 (an addon in `~/nixos-config`) comes in Phase 1.

## Repository

Rules for agents and humans: `AGENTS.md`. Plans: `plans/`. Decisions: `adr/`. Ideas: `ideas/`.
