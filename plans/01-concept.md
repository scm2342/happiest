# 01 – Concept

## Problem

The user wants coding agents (first: Claude Code) that run in one central place. The user wants to control them
from more than one device (laptop, phone). The agents must continue to work when the user is offline.

Happier (happier.dev, MIT, TypeScript) gives most of this: a relay, a daemon ("machine") that starts sessions,
clients for the web and for phones, and end-to-end encryption. But Happier starts each agent as a normal process
of the user. It has no sandbox. Today the user puts the agent into nono (`HAPPIER_CLAUDE_PATH` points to a
nono wrapper, refer to `~/nixos/home/happier.nix`). nono uses Landlock on the kernel of the host.

## Goals

1. Each session runs in a sandbox with its own kernel boundary (gVisor) and its own view of the filesystem.
2. The session sees only its workspace and the configuration that it needs. It does not see the home directory
   of the user, the SSH keys or the Happier credentials.
3. Happier stays unchanged. happiest uses the public extension point of Happier: a custom ACP backend.
4. The real Claude Code runs (through the Claude Agent SDK), with CLAUDE.md, skills, MCP and session resume.
5. A session that stops, or a daemon that stops, leaves no container and no secret behind.

## Non-goals

- A new frontend or a new relay. Happier gives them.
- A cluster or Kubernetes. One host is sufficient (refer to IDEA-0001 for kagent).
- Agents other than Claude Code in the first phases (question 4).

## Requirements

| # | Requirement | Source |
|---|-------------|--------|
| R1 | One sandbox for each Happier session; no shared writable state between sessions, except the workspace | Goal 1, question 1 |
| R2 | The workspace is at the same path in the sandbox as on the host (Happier and Claude Code use absolute paths) | 02 |
| R3 | The Claude credentials are not on the command line and not in the image | Goal 2 |
| R4 | `session/load` restores a conversation in a new container | Goal 4 |
| R5 | The MCP server of Happier (on the loopback interface of the host) is reachable from the sandbox | Goal 4 |
| R6 | Happier stops a backend with SIGTERM, then SIGKILL after approximately 1 s. The container must go in both cases | Goal 5 |
| R7 | The tests run from an agent sandbox without a weaker sandbox | ADR-0004 |
