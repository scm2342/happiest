# 02 – Architecture

The decision is in ADR-0007 (Proposed).

## Overview

```
Happier daemon (host) ──spawn: cwd = session directory, HAPPIER_SESSION_ID──▶ bin/happier-claude-sandbox
                                                                            └─ podman run -i --runtime runsc …
                                                                                 └─ claude-agent-acp ─▶ Claude Code
```

Happier starts a custom ACP backend as a subprocess. It speaks ACP (JSON-RPC, one message on each line) through
stdin and stdout. The source (Happier at 5e60e15, `apps/cli/src/agent/acp/catalog/configured/`) shows:

- The working directory of the subprocess is the session directory.
- The environment has `HAPPIER_SESSION_ID`. A capability probe has no session ID.
- The MCP servers come in `session/new` and `session/load`. If the agent supports HTTP MCP, Happier sends a URL on
  `127.0.0.1`. Else it sends a stdio command (a path in `/nix/store` on NixOS).
- Happier sends SIGTERM to stop a backend, then SIGKILL after approximately 1 s.

The wrapper `bin/happier-claude-sandbox` replaces the subprocess with one container. stdin and stdout go to the
adapter in the container without a change.

## The container

| Property | Value | Reason |
|----------|-------|--------|
| Runtime | `runsc` (gVisor), flags `ignore-cgroups network=host` | R1. `network=host` makes gVisor use the network namespace of the container, so that the pasta forwarding works (R5). |
| User namespace | `--userns keep-id`, the UID and GID of the user | Files in the workspace belong to the user. |
| Network | `pasta:-T,auto` | Full egress. Connections to a loopback port in the container go to the same port on the loopback of the host (R5). |
| Root filesystem | read-only; `/tmp` and `/home/node` are tmpfs | Nothing stays in the container. |
| Capabilities | `--cap-drop=all`, `no-new-privileges` | |
| Limits | 4 GB memory, 2 CPUs, 2048 processes | Defaults; `HCS_MEMORY`, `HCS_CPUS`, `HCS_PIDS`. |
| Image | `image/Containerfile`: `node:22-bookworm-slim`, git, ripgrep, `claude-agent-acp` 0.112.0 | The adapter brings the Claude Code binary through `@anthropic-ai/claude-agent-sdk`. |

## Mounts

| Host | Container | Mode |
|------|-----------|------|
| The session directory; its git top level; for a worktree, the shared `.git` directory | the same paths | read-write (R2) |
| `$HCS_STATE_DIR/sessions/<session>/claude` | `/home/node/.claude` (`CLAUDE_CONFIG_DIR`) | read-write, mode 700 (R4) |
| Each entry of `~/.claude/{CLAUDE.md,skills,agents,commands}`, symlinks resolved | the same name in `/home/node/.claude` | read-only |
| `/nix/store` | `/nix/store` | read-only |

The wrapper resolves symlinks entry by entry. Many skills are links into `~/.agents` or into a home-manager store
path. A relative link would point to nothing in the container.

`~/.claude/settings.json` is not mounted by default. Its hooks and MCP servers refer to tools of the host.
`HCS_SEED` changes the list.

## Auth

The wrapper reads the first file that exists:

1. `$HCS_STATE_DIR/oauth-token` → `CLAUDE_CODE_OAUTH_TOKEN` (made with `claude setup-token`; a subscription).
2. `$HCS_STATE_DIR/api-key` → `ANTHROPIC_API_KEY`.

The wrapper gives podman only the name of the variable (`-e NAME`). The value goes through the environment, not
through the command line (R3). A setup token permits inference only: no claude.ai connectors, no Remote Control.
The use of a subscription through the Agent SDK is an open question (question 3).

## Session identity and resume

The container name is `hcs-<session ID>`. Unsafe characters become `_`. The Claude configuration of a session
stays in `$HCS_STATE_DIR/sessions/<session>/claude`. Thus, `session/load` in a new container finds the
conversation (spike `claude-agent-acp-host`: resume works when the configuration directory is the same).

A launch without a session ID (a capability probe) gets the name `hcs-probe-<PID>` and a temporary configuration
directory. The wrapper deletes it at the end.

## Cleanup (R6)

- At the start, the wrapper removes an old container with the same name.
- On SIGTERM, SIGINT or SIGHUP, the wrapper removes the container (`podman rm -f -t 0`) and exits with 143.
- If the wrapper gets SIGKILL, `podman run` continues. When Happier closes the pipe, the adapter gets EOF on stdin
  and stops at once (spike `claude-agent-acp-host`). Then `--rm` removes the container.
- `happier-claude-sandbox --reap` removes each container whose wrapper process does not exist. The label
  `io.happier.claude-sandbox.wrapper-pid` has the PID.

## NixOS configuration

The host needs rootless podman with gVisor as a runtime (tested in the VM test `sandbox`):

```nix
virtualisation.podman.enable = true;
virtualisation.podman.extraRuntimes = [ pkgs.runc pkgs.gvisor ];  # "--runtime runsc" by name
```

A normal user (`isNormalUser`) gets the subordinate UID and GID ranges for rootless podman.

## Settings

All settings are environment variables. The header of `bin/happier-claude-sandbox` lists them. The defaults:
image `localhost/happier-claude-acp:0.112.0`, state `~/.local/state/happier-claude-sandbox`, runtime `runsc`.

## Known limits

- Egress is open (IDEA-0003).
- Each capability probe starts a container (some seconds).
- The Happier daemon must be able to run podman. Thus, the daemon cannot run in nono with the current profile
  (question 8).
- Happier marks custom ACP backends as experimental. "Supports session resume" is only in development builds.
- The adapter has a new release almost each day. Change the pinned version on purpose.
- The `/nix/store` mount hides the `/nix/store` of the image (spike `sandbox-vm`).
- In the VM, SIGTERM took 256 to 377 ms. The grace of Happier is approximately 1 s.
