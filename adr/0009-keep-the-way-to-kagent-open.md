# ADR-0009: Keep the way to kagent open

- Status: Accepted
- Date: 2026-12-01

## Context

The user wants to keep the option to use kagent as the runtime later (2026-12-01). kagent (1.0.1, CNCF Sandbox)
runs each session as an actor on its Agent Substrate (`go.ate.dev/substrate`, fork `kagent-dev/substrate`), with
gVisor, a durable `/data/workspace`, and A2A as its API. It does not use `kubernetes-sigs/agent-sandbox`. Its
Claude harness takes an API key. It has no ACP front end, and no replay. Approvals exist only for MCP tools with
`requireApproval` and for AskUserQuestion (research of 2026-11-24 and 2026-11-25, IDEA-0001).

## Decision

- **One seam.** Happier talks ACP to the launcher only. The launcher has a runtime interface: "start a sandbox for
  session S, give an ACP stream, stop it". The first runtime is `k8s-pod` (ADR-0008). A later runtime `kagent`
  implements the same interface (for example with an ACP to A2A adapter). Nothing else in happiest knows the
  runtime.
- **Session identity.** The Happier session ID names the sandbox (pod, PVC directory; later the kagent session).
- **Same contracts as kagent where it costs nothing:** gVisor; the model through a gateway with a base URL and no
  key in the sandbox; the workspace on a volume; the Claude configuration of a session on a volume, not in the
  image.
- **Record each dependency that kagent cannot give** in 02, section "kagent fit", when a design step adds it.

## Consequences

- A change to kagent replaces one runtime, not the Happier integration.
- Some functions of the `k8s-pod` runtime will not exist with kagent today: the approval of each tool call,
  the replay of a session, the MCP server of Happier in the sandbox. The section "kagent fit" keeps the list.

## Related ideas

- IDEA-0001 (kagent as the runtime): makes it easier. The idea gets this seam as its starting point.
