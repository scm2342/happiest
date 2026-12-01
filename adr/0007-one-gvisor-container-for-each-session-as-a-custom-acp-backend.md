# ADR-0007: One gVisor container for each session, as a custom ACP backend

- Status: Superseded by ADR-0008
- Date: 2026-12-01

## Context

Happier starts each agent as a normal process of the user, without a sandbox (01). We examined these options
(research of 2026-11-24 and 2026-11-25):

- **kagent** (Solo.io, CNCF Sandbox, 1.0.1) on Kubernetes: a gVisor sandbox for each session. It needs a large
  bridge between Happier and kagent (approximately 6 to 7 weeks, IDEA-0001). There is no ACP front end (the
  proposals were closed "not planned"). Maturity: early. Fit for one user: partial.
- **Rivet Sandbox Agent** (Apache-2.0, 0.5.7): an HTTP server in a sandbox that you supply. It gives no isolation.
  It speaks ACP only through HTTP, so Happier cannot start it directly. It starts the same adapter
  `claude-agent-acp`. It has telemetry on by default and an open bug that leaves agent processes (#407). The
  company (Rivet Gaming, Inc.) sells a closed-source Enterprise Edition; Sandbox Agent is not gated (IDEA-0002).
- **Omnara**: its own agent harness, not Claude Code.
- **The Happier daemon in a VM or a container for each project**: simple, and Happier uses its built-in Claude
  integration. But the sessions of a project share one sandbox (question 1).
- **A custom ACP backend of Happier** that starts `claude-agent-acp` (Apache-2.0, ACP project, an active team)
  in a container for each session. No Happier change. The spike `claude-agent-acp-host` shows that the adapter
  gives CLAUDE.md, skills, resume and MCP.

## Decision

Register `bin/happier-claude-sandbox` in Happier as a custom ACP backend. For each session, it starts one
rootless podman container with the gVisor runtime `runsc`. The container runs a pinned `claude-agent-acp`.
stdin and stdout of the wrapper are the ACP channel. The details are in 02.

## Consequences

- Each session has its own kernel boundary and its own view of the filesystem.
- No change to Happier. The custom ACP integration of Happier is experimental and can change.
- Claude Code runs through the Agent SDK, not as the interactive CLI. Some functions differ (for example,
  claude.ai connectors with a setup token).
- The Happier daemon must be able to start podman (question 8).
- Open risks: rootless podman with `runsc` and `keep-id`; loopback MCP under gVisor; the Anthropic terms for a
  subscription (question 3). Plan 04, Phase 0 tests them. This ADR stays Proposed until then.

## Related ideas

- IDEA-0001 (kagent as the runtime): makes it less necessary. The idea stays Parked.
- IDEA-0002 (Rivet Sandbox Agent for hosts without stdio): no effect now. It is a possible transport if a session
  runs on an other host.
- IDEA-0003 (egress allowlist): makes it easier. Each session has its own network namespace.
- IDEA-0004 (image from Nix): makes it easier.
