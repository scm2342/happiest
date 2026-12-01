# 04 – Roadmap

## Phase 0 – Spikes

| Step | Content | Status |
|------|---------|--------|
| S0-1 | The adapter `claude-agent-acp` on the host: CLAUDE.md, skills, writes, resume, loopback MCP, stdin EOF | Done 2026-11-25 (`spikes/claude-agent-acp-host.md`) |
| S0-2 | VM test: rootless podman with `runsc`, `--userns keep-id`, the mounts, loopback MCP through pasta, isolation, cleanup after SIGTERM and SIGKILL; with a stub agent | Done 2026-12-01 (`spikes/sandbox-vm.md`) |
| S0-3 | `container-test` with the real adapter and Claude, runc and runsc | Next. Needs the user (outside the sandbox) |

Exit: S0-2 and S0-3 pass, or the spike results change ADR-0007.

## Phase 1 – Happier on this machine

- Register the wrapper as a custom ACP backend.
- Do a real session: a prompt, a permission request, an abort, a resume after `happier daemon stop` and start.
- Make sure that the MCP tools of Happier operate in the container.
- A systemd user timer for `happier-claude-sandbox --reap`.

## Phase 2 – The central host

- A NixOS module: podman, gVisor, the image, the wrapper, the Happier daemon as a systemd user service with
  lingering.
- Install it on an always-on host (question 6).

## Phase 3 – Hardening

- An egress allowlist (IDEA-0003).
- The image from Nix instead of a `Containerfile` (IDEA-0004).
- A procedure for adapter updates (a new pinned version, `smoke-host`, `container-test`).
