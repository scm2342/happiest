# happiest

Sandboxed Claude Code sessions for [Happier](https://happier.dev): one gVisor container for each session, started
by Happier as a custom ACP backend. You control the sessions from more than one device. The agent continues to
work when you are offline.

```
Happier daemon (host) ──spawn: cwd = session directory, HAPPIER_SESSION_ID──▶ bin/happier-claude-sandbox
                                                                            └─ podman run -i --runtime runsc …
                                                                                 └─ claude-agent-acp ─▶ Claude Code
```

## Status

**Early. Not ready for use.** Phase 0 (spikes), refer to `plans/04-roadmap.md`.

| Part | Status |
|------|--------|
| Adapter `claude-agent-acp` 0.112.0 on the host: CLAUDE.md, skills, file writes, `session/load` in a new process, a loopback MCP server, subscription login | Tested 2026-11-25 (`plans/spikes/claude-agent-acp-host.md`) |
| Wrapper: arguments, mounts, secret handling, SIGTERM, reap | Tested offline with a fake podman (`check`) |
| Wrapper with rootless podman and gVisor: mounts, `keep-id`, loopback MCP, isolation, resume, cleanup; with a stub agent | Tested in a NixOS VM (`check`, `plans/spikes/sandbox-vm.md`) |
| The real adapter and Claude in a gVisor container | **Not tested** (`container-test`, outside the sandbox) |
| A real Happier session through the custom backend | **Not tested** |
| Use of a Claude subscription through the Agent SDK | **Unclear** under the Anthropic terms (question 3) |

## Use

The design is in `plans/02-architecture.md`. The open decisions are in `plans/05-open-questions.md`.

```sh
nix develop            # or: direnv allow
check                  # all offline checks and VM tests
container-test         # outside any agent sandbox: builds the image, real Claude turns
```

To try it in Happier: Settings → AI & Agents → AI backends → Custom backends → **Add ACP backend**. Command: the
path of `bin/happier-claude-sandbox`, no arguments. Turn on **Supports session resume** (development builds). The
Happier daemon must be able to run podman.

## Repository

Rules for agents and humans: `AGENTS.md`. Plans: `plans/`. Decisions: `adr/`. Ideas: `ideas/`.
