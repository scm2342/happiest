# IDEA-0003: Egress allowlist for the sessions

- Status: Parked (2026-12-01: egress is open for now, question 13)
- Date: 2026-12-01
- Related ADRs: ADR-0007 (makes it easier), ADR-0008 (makes it easier: the option `sessionEgress`)

## Idea

Permit only some destinations from a session container: the Anthropic API, package registries, git hosts. Use an
HTTP proxy with an allowlist, or nftables rules in the network namespace of the container.

## Reason

A session with a prompt injection can send the workspace to any host. The container isolates the host, but not
the data of the workspace.

## Notes

- The pasta forwarding to the loopback of the host (MCP of Happier) must stay.
- Package installs (npm, pip, go) need many hosts. An allowlist for each project can be necessary.
- Question 7.
