# ADR-0017: The model credential of a session: the subscription or an API key

- Status: Superseded by ADR-0018
- Date: 2026-12-05
- Supersedes: ADR-0011

## Context

ADR-0011 decided: only Claude Code, with the setup token of the Claude subscription of the user. The work funnel
(ADR-0016, 06) adds sessions that work without the user: a hook gives a session its next task, and later a
dispatcher starts sessions.

The documents of Anthropic (read 2026-12-05; 05, question 50) permit the own subscription with the unmodified
Claude Code binary, and `claude setup-token` for scripts and CI. They do not name some sessions at the same time,
unattended runs of hours, a coordinator, or `claude-agent-acp`. The Consumer Terms forbid automated access, except
with an API key or with an explicit permission.

The user decided (question 50): `claude-agent-acp` stays. The credential is a setting, and all combinations must be
possible.

## Decision

- Only Claude Code, through `claude-agent-acp`, until the user changes this (as ADR-0011).
- A session uses one of two credential kinds: `subscription` (the setup token of the user) or `api-key` (an
  Anthropic API key of the user).
- The kind is a setting: for a session without a role, for each role of the work funnel, and for the two ways to
  start a session (the user, the dispatcher).
- The defaults: `subscription` for each session that the user starts, also when the Stop hook continues it;
  `api-key` for each session that the dispatcher starts.
- The credential is never in the session pod (R8). `happiest-proxy` puts it in (ADR-0012). An API key is a Happier
  saved secret of the user (`HAPPIEST_ANTHROPIC_API_KEY`), as the setup token (ADR-0014).
- No credential is shared between users.

## Consequences

- The proxy keeps the credential kind for each session, not one credential for each user. The route `/model` sends
  the bearer token or `x-api-key`.
- The launcher sets the environment of the pod for the kind. To check: Claude Code operates with a placeholder for
  an API key.
- A session with `api-key` has API cost, and does not use the limits of the subscription.
- The user accepts the risk of the default: Anthropic can see a session that works for hours without the user as
  automated access. A change of the setting needs no change of the code.
- A dispatcher session with `api-key` needs the saved secret; without it, the dispatcher does not start a session.
- A later runtime `kagent` expects an API key (02, "kagent fit"): the kind `api-key` makes this easier.

## Related ideas

- IDEA-0001 (kagent as the runtime): makes it easier. kagent expects an API key.
- IDEA-0011 (other harnesses and models for a role): prevents it, as ADR-0011 did. A third credential kind and a
  second upstream need a new ADR.
