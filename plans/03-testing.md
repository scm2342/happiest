# 03 – Testing

## Test levels

| Level | Command | Where | Proves |
|-------|---------|-------|--------|
| Static | `check` (`shellcheck`, `node-syntax`, `wrapper-package`) | Nix sandbox | The scripts parse; shellcheck at the warning level |
| Unit | `check` (`wrapper-unit`, `test/wrapper-test.sh`) | Nix sandbox | The wrapper with a fake podman: arguments, mounts, secrets, SIGTERM, reap, probes |
| VM (local backend) | `check`, `vm-test sandbox` (`nix/tests/sandbox.nix`) | NixOS VM through the Nix daemon | Rootless podman with gVisor, mounts, loopback MCP, isolation, cleanup; with a stub agent, no Claude |
| VM (k3s) | `check`, `vm-test k3s` (`nix/tests/k3s.nix`, plan 04 K0-2) | NixOS VM with k3s and the gVisor RuntimeClass | The manifest applies; the launcher makes a session pod under gVisor; ACP over TCP; the MCP proxy; the NetworkPolicies; cleanup and reap; with a stub agent and a stub gateway |
| Manifest | `check` (`manifest`) | Nix sandbox | The kinds of the objects, no Secret, no token value, `imagePullPolicy: Never`, `runtimeClassName: gvisor` for session pods (as in agentbot) |
| dc1 | manual (plan 04, Phase 1) | dc1 | The real gateway, Claude, the Happier relay |
| Host smoke | `smoke-host` | Host, also in nono | The real adapter with the login of the user: CLAUDE.md, skills, writes, MCP, resume. Uses Claude turns |
| Container | `container-test` | Host, outside the agent sandbox | The real adapter and Claude in real containers (runc and runsc). Uses Claude turns |
| Happier | manual (plan 04, Phase 1) | Host with the Happier daemon | A real session: approvals, abort, resume after a daemon restart |

## Tests in a sandbox (AI agents)

An agent can run in a sandbox (for example, nono) that does not permit podman, user namespaces or `/dev/kvm`. Do
not weaken the sandbox for tests (ADR-0004). The Nix daemon runs outside the sandbox and runs the VM tests.

A VM test cannot reach the internet. Thus, it uses a stub ACP agent, not Claude. The real adapter is tested by
`smoke-host` (no container) and `container-test` (the user runs it).

## Test tools

- `test/acp-smoke.mjs`: a minimal ACP client. It sends `initialize`, `session/new` or `session/load`, and the
  prompts. It answers permission requests (`--allow`) and prints one JSON summary.
- `test/mcp-loopback-server.mjs`: an MCP server (HTTP, JSON responses) on `127.0.0.1` with one tool
  `get_host_word`. It is a stand-in for the MCP server of Happier.
- `test/wrapper-test.sh`: the unit test of the wrapper.
- `test/stub-agent.mjs`: a stub ACP agent for the VM test. Each prompt is a command (`read`, `write`, `ls`,
  `kernel`, `id`, `env`, `mcp`, `history`); the reply is the result. It keeps its sessions in
  `$CLAUDE_CONFIG_DIR`, as Claude Code does.
- `test/smoke-host.sh`, `test/container-test.sh`: the host smoke and the container tests.

## Commit messages

Write the tests that ran into the commit message, for example `Tested: check, smoke-host.`
