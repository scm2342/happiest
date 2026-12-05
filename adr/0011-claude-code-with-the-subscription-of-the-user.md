# ADR-0011: Claude Code with the subscription of the user

- Status: Accepted
- Date: 2026-12-01

## Context

The user wants to use happiest with the Claude subscription of the user, and only Claude Code until further notice
(2026-12-01). Other agents can come later.

Facts (code.claude.com, "Authentication" and "Agent SDK overview", read 2026-12-01):

- `claude setup-token` makes a one-year OAuth token for the subscription "for CI pipelines, scripts, or other
  environments where interactive browser login isn't available". Claude Code reads it from
  `CLAUDE_CODE_OAUTH_TOKEN`. It cannot start Remote Control and cannot fetch claude.ai connectors; local MCP
  servers operate. `--bare` does not read it.
- With the token, Claude Code sends `Authorization: Bearer`. The agent gateway of dc1 injects an API key.
- The Agent SDK overview says: "Unless previously approved, Anthropic does not allow third party developers to
  offer claude.ai login or rate limits for their products, including agents built on the Claude Agent SDK."
  `claude-agent-acp` uses the Agent SDK, which runs the `claude` binary. The case "one user, own subscription, own
  setup" is not named.
- The spike `claude-agent-acp-host` used the subscription through a proxy base URL (ccproxy) without a problem.
- kagent 1.0.1 takes only an API key for its Claude harness (ADR-0009).

## Decision

- Only Claude Code, until the user changes this. Question 4 is decided.
- The credential is a setup token of the user (question 10 is decided).
- The token is not in the session pod (R8). The launcher keeps it (a Secret in the namespace `happiest`, made out
  of band) and its proxy forwards the model requests of its session: it replaces the placeholder token of the pod
  with the real token. Spike K0-3 must show that Claude Code operates with a placeholder token and this proxy.
- If K0-3 fails: a route on the agent gateway that replaces the bearer token is the second option. The token in
  the session pod needs the agreement of the user (design rule of AGENTS.md).

## Consequences

- No API costs; the sessions use the limits of the subscription, together with the interactive use of the user.
- The user decides about the remaining uncertainty of the Agent SDK note and about the use on dc1. A Go adapter
  around `claude -p --input-format stream-json` would remove the Agent SDK, if necessary (not planned).
- The launcher proxy holds a credential. It must permit only the model paths that K0-3 finds.
- A later runtime `kagent` needs a proxy that turns its API key header into the bearer token (02, "kagent fit").

## Related ideas

- IDEA-0001 (kagent as the runtime): makes it more difficult. kagent expects an API key.
- IDEA-0011 (other harnesses and models for a role): prevents it. It needs a new ADR that supersedes this one.
