# IDEA-0001: kagent as the runtime of the sessions

- Status: Parked
- Date: 2026-12-01
- Related ADRs: ADR-0007 (makes it less necessary), ADR-0008 (makes it easier: the sessions run on Kubernetes),
  ADR-0009 (makes it easier: one seam in the launcher; the list "kagent fit" in 02), ADR-0010 (makes it
  easier: the kagent clients are in Go), ADR-0011 (made it more difficult: kagent expects an API key; superseded by
  ADR-0017, which makes it easier: a session can use an API key), ADR-0016
  (the hooks and the MCP server of the work funnel must operate in the sandbox of kagent; 02, "kagent fit")

## Idea

A service "kagent-bridge" registers as a Happier machine. It starts each session as a kagent session on
Kubernetes (Agent Substrate, gVisor sandbox for each session) and translates between the Happier protocol and A2A.
The full plan (2026-11-25, reviewed, before ADR-0002, not in ASD-STE100) is in
`0001-kagent-bridge-plan.md`.

## Reason

kagent gives a sandbox for each session, a durable workspace, suspend to S3 and a scheduler for many sessions.

## Notes

- Effort: approximately 6 to 7 weeks. The bridge must implement the machine and the session protocol of Happier.
- kagent 1.0.1: API key only, no replay, approvals only for MCP tools; open issues #3759, #3760, #3436.
- `kagent acp` does not exist (giantswarm/kagent-upstream#120 and giantswarm/klausctl#362 closed "not planned").
- With ADR-0009, the smaller way is a runtime `kagent` in `happiest-launch` (an ACP to A2A adapter), not the full
  bridge of the plan.
- Examine again when #3759 and #3436 are closed and kagent 1.1 is released without a break.
