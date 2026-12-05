# ADR-0012: One happiest-proxy for each user

- Status: Proposed
- Date: 2026-12-01

## Context

ADR-0011 puts the setup token into "the launcher" and lets "its proxy" forward the model requests. Two facts came
later on the same day:

- Each session has its own launcher process. A listener in each launcher process on one port of the daemon pod
  fails when two sessions run at the same time.
- The user wants git push to Gitea, GitLab and GitHub on the level of the git protocol (question 17). The
  credentials are personal. The agent gateway of dc1 cannot filter the refs of a push.

## Decision

- One process `happiest-proxy` for each user, in the daemon pod of the user (Go, ADR-0010). It holds the setup
  token and the git credentials of the user.
- - Routes: `/model` (ADR-0018, before ADR-0011: it replaces the session token with the setup token), `/git/<host>`
  (git smart HTTP,
  push filter for `refs/heads/happiest/`), `/mcp/<session>/<port>` (the MCP server of Happier).
- Each launcher registers its session at the proxy and gets a session token. A session pod has only this token. The
  proxy refuses tokens of sessions that are not registered.
- This is the proxy that ADR-0011 names. The rule "no token in the pod" does not change. ADR-0018 now has the
  decision about the credential.

## Consequences

- No port conflict between sessions; one place for all credentials of a user.
- happiest does not use the agent gateway of dc1 (ADR-0008).
- The session token is in the pod. It is short-lived and valid only while the session is registered (R8).
- The proxy is a security-relevant part: tests for the push filter and the token check are necessary.

## Related ideas

- IDEA-0005 (web fetch through MCP): makes it easier. The fetch can be a route of the proxy.
- IDEA-0006 (merge requests): makes it easier. An API route of the proxy.
- IDEA-0011 (other harnesses and models for a role): makes it easier. A second upstream of the route `/model`.
- IDEA-0012 (shared grants and token exchange): makes it easier. The proxy is the place for a grant and its log.
