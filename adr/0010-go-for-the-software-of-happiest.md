# ADR-0010: Go for the software of happiest

- Status: Accepted
- Date: 2026-12-01

## Context

happiest needs its own programs: the launcher `happiest-launch` (k8s API, a TCP stream to stdin and stdout, a
change of some ACP messages, an MCP proxy), `acp-bridge` in the session pod, and test tools. Plan 02 said
"TypeScript on Node". The user prefers Go (2026-12-01) if no reason prevents it.

Facts:

- The launcher and the bridge need only the standard library (HTTP, TCP, JSON) and optionally `client-go`.
- A static binary is small and has no runtime in the session image.
- kagent is in Go (ADR-0009): a later runtime `kagent` can use its A2A and gRPC clients.
- magrathea, the other project of the maintainer, is in Go.
- `claude-agent-acp` and the Happier CLI are TypeScript. They are upstream programs, not ours. The images need
  Node for them in any case.
- agentbot has `agent-runtime` (TypeScript). It is made for batch Jobs, not for interactive sessions
  through stdio. happiest needs only some of its constants (the audience prefix of the gateway, token paths).

## Decision

- Write the software of happiest in Go: one module, static binaries without cgo.
- New test tools are in Go too. The Node test tools (`test/*.mjs`) stay until a step replaces them.
- The podman local backend stays Bash until question 15 is answered.
- Upstream programs keep their language (`claude-agent-acp`, the Happier CLI).

## Consequences

- The constants of the agent platform are copied from agentbot. A check or a comment names the source, so
  that a change there is visible.
- The devshell gets Go, gopls and golangci-lint; `check` gets `go test`, `go vet` and the linter.

## Related ideas

- IDEA-0001 (kagent as the runtime): makes it easier. The kagent clients are in Go.
