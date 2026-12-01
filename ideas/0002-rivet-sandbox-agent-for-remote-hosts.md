# IDEA-0002: Rivet Sandbox Agent for sessions on other hosts

- Status: Parked
- Date: 2026-12-01
- Related ADRs: ADR-0007 (no effect now), ADR-0008 (makes it less necessary: `acp-bridge` gives ACP over TCP)

## Idea

If a session runs on an other host or in a VM without a stdio channel, use Rivet Sandbox Agent
(rivet-dev/agents, Apache-2.0) as the ACP transport through HTTP. A small bridge from stdio to HTTP connects
Happier to it.

## Reason

ADR-0007 needs a stdio channel to the container. A remote sandbox does not always have one.

## Notes

- Sandbox Agent gives no isolation; the sandbox comes from elsewhere.
- Telemetry to `tc.rivet.dev` is on by default (`--no-telemetry`).
- Open bug #407: DELETE of a session hangs and leaves the agent process. Request timeout 120 s by default.
- The Rust server changed little after 0.4.2; one founder wrote approximately 73 % of the commits.
- Rivet Gaming, Inc. sells a closed-source Enterprise Edition and Rivet Cloud. Sandbox Agent is not gated
  (2026-11-25).
