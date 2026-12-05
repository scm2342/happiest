# IDEA-0012: Shared grants and token exchange

- Status: New
- Date: 2026-12-05
- Related ADRs: ADR-0014 (the credentials are personal, from Happier saved secrets), ADR-0012 (the proxy is the
  place for it), ADR-0016 (the funnel stores no credential)

## Idea

Two parts of the funnel specification that 06 does not take:

- **A shared grant.** An admin gives a credential of the organization to named users, roles and scopes, with an
  expiry, read-only by default (for example Confluence). `happiest-proxy` logs each use with the user, the session
  and the task.
- **Token exchange.** A session gets a short-lived token (RFC 8693) for the user, the task and the role, with the
  agent in the `act` claim. Remote MCP servers with OAuth get this token, not a stored secret.

## Reason

A team wants to share some access without sharing personal credentials. A token for each task limits what a
session can do, and shows who did it.

## Notes

- The agent gateway of dc1 stays an option for credentials of the company (ADR-0008).
- Keycloak is there (the realm `happiest`); token exchange is a feature of Keycloak to check.
- Remote MCP servers need a way out of the session pod, or a route of the proxy (IDEA-0003, IDEA-0005).
- A project that some users share needs more: one service for more than one user (06 has one for each user).
- Question 59 of 05.
