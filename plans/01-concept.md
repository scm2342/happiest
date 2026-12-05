# 01 – Concept

## Problem

The user wants coding agents (first: Claude Code) that run in one central place. The user wants to control them
from more than one device (laptop, phone). The agents must continue to work when the user is offline.

Happier (happier.dev, MIT, TypeScript) gives most of this: a relay, a daemon ("machine") that starts sessions,
clients for the web and for phones, and end-to-end encryption. But Happier starts each agent as a normal process
of the user. It has no sandbox. Until now the user puts the agent into nono (`HAPPIER_CLAUDE_PATH` points to a
nono wrapper, refer to `~/nixos/home/happier.nix`). nono uses Landlock on the kernel of the host.

## Goals

1. Each session runs in a sandbox with its own kernel boundary (gVisor) and its own view of the filesystem.
2. The session sees only its workspace and the configuration that it needs. It does not see the home directory
   of the user, the SSH keys or the Happier credentials.
3. Happier stays unchanged. happiest uses the public extension point of Happier: a custom ACP backend.
4. The real Claude Code runs (through the Claude Agent SDK), with CLAUDE.md, skills, MCP and session resume.
5. A session that stops, or a daemon that stops, leaves no container and no secret behind.
6. The sessions run on the k3s cluster of dc1, with the platform parts that are there: the gVisor RuntimeClass,
   the agent gateway, images from Nix (ADR-0008).
7. kagent can become the runtime later without a change to the Happier integration (ADR-0009).
8. Some agents with roles work on one project while the user writes specifications. An agent does not wait for an
   answer: a question parks one task, and the agent takes the next one (06, ADR-0016; proposed 2026-12-05).

## Non-goals

- A new frontend or a new relay. Happier gives them.
- A cluster of many nodes. dc1 has one node (02, "Storage").
- kagent now. The design keeps the way open (ADR-0009, IDEA-0001).
- Agents other than Claude Code, until the user changes this (ADR-0011). Later, other agents are possible.

## Requirements

| # | Requirement | Source |
|---|-------------|--------|
| R1 | One sandbox (pod) for each Happier session; no shared writable state between sessions, except the workspace | Goal 1, question 1 |
| R2 | The workspace is at the same path in the sandbox as on the host (Happier and Claude Code use absolute paths) | 02 |
| R3 | The Claude credentials are not on the command line, not in the image and not in the sandbox (R8) | Goal 2 |
| R4 | `session/load` restores a conversation in a new container | Goal 4 |
| R5 | The MCP server of Happier (on the loopback interface of the daemon) is reachable from the sandbox | Goal 4 |
| R6 | Happier stops a backend with SIGTERM, then SIGKILL after approximately 1 s. The container must go in both cases | Goal 5 |
| R7 | The tests run from an agent sandbox without a weaker sandbox | ADR-0004 |
| R8 | No long-lived secret in a session pod; the model only through the agent gateway | ADR-0008 |
| R9 | Only the launcher knows the runtime (`k8s-pod`, later `kagent`) | ADR-0009 |
| R10 | Claude Code with a credential of the user: the setup token of the subscription, or an API key, as a setting | ADR-0018 |
| R11 | More users later: every name and Secret contains the user from the start | Question 5 |
| R12 | Only the funnel service writes the coordination state; no session pod mounts it; a session reaches the service only through `happiest-proxy` | ADR-0016 (Proposed, 2026-12-05) |
| R13 | The role of a session comes from outside the sandbox; the service enforces what a role may do | ADR-0016 (Proposed) |
| R14 | The user can develop Magrathea in happiest. Exceptions: what needs KVM in the pod (the build gate), and what only the user can do | 07 (proposed 2026-12-05) |
