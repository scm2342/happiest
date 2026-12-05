# ADR-0018: The model credential of a session: the subscription by default, an API key as a setting

- Status: Accepted
- Date: 2026-12-05
- Supersedes: ADR-0017

## Context

ADR-0017 (2026-12-05) made the model credential of a session a setting, with two defaults: the subscription for
sessions that the user starts, an API key for sessions that the dispatcher of the work funnel starts (ADR-0016, 06).

The user examined the rules of Anthropic again on the same day (05, question 50). No document says that the use of
the own subscription by an implementer or a verifier session is against the rules:

- `claude setup-token` is documented "for CI pipelines, scripts" with a subscription, and the GitHub Action of
  Anthropic runs Claude Code unattended with such a token.
- The adapter starts the unmodified Claude Code binary, with the own subscription of one person.
- The texts against it are about other cases: a product that offers the login of claude.ai to its users, traffic of
  third parties on the limits of a subscription, a client that hides its identity.
- Not documented: some sessions at the same time, runs of hours without the user, a coordinator.

The user decided: the subscription is the default for all sessions; the setting stays.

## Decision

- Only Claude Code, through `claude-agent-acp`, until the user changes this (as ADR-0011).
- A session uses one of two credential kinds: `subscription` (the setup token of the user) or `api-key` (an
  Anthropic API key of the user).
- The kind is a setting: for a session without a role, for each role of the work funnel, and for the two ways to
  start a session (the user, the dispatcher).
- The default is `subscription` for each session: without a role, with a role, started by the user or by the
  dispatcher.
- The credential is never in the session pod (R8). `happiest-proxy` puts it in (ADR-0012). An API key is a Happier
  saved secret of the user (`HAPPIEST_ANTHROPIC_API_KEY`), as the setup token (ADR-0014).
- No credential is shared between users.

## Consequences

- The proxy keeps the credential kind for each session, not one credential for each user. The route `/model` sends
  the bearer token or `x-api-key`.
- The launcher sets the environment of the pod for the kind. To check: Claude Code operates with a placeholder for
  an API key.
- No API cost by default. All sessions use the limits of the subscription together; some sessions at the same time
  reach the weekly limit sooner. At the limit, the work stops, unless a role uses `api-key`.
- The user accepts the risk that stays: the documents do not name this use, and Anthropic can see sessions that
  work for hours without the user as automated access. A change to `api-key` for a role is a change of the setting,
  not of the code.
- The kind `api-key` is still new work in the proxy and the launcher (06), but no session needs it at the start. An
  API key is a saved secret only for a user who selects this kind.
- A later runtime `kagent` expects an API key (02, "kagent fit"): the kind `api-key` makes this easier.

## Related ideas

- IDEA-0001 (kagent as the runtime): makes it easier. kagent expects an API key.
- IDEA-0011 (other harnesses and models for a role): prevents it, as ADR-0011 did. A third credential kind and a
  second upstream need a new ADR.
