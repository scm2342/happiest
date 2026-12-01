# Spike: claude-agent-acp on the host

- Date: 2026-11-25
- Versions: `@agentclientprotocol/claude-agent-acp` 0.112.0 (Agent SDK 0.3.331, ACP SDK 2.12.0), Claude Code 2.1.329
  on the host, Node 22.23.5
- Test: manual in a nono session; now `smoke-host` (`test/smoke-host.sh`)

## Question

Does the adapter give the functions that ADR-0007 needs: CLAUDE.md, skills, writes, resume, MCP on the loopback
interface, and a stop on stdin EOF?

## Method

A test workspace with a `CLAUDE.md` (a secret word) and a project skill (a second word). The ACP client
`test/acp-smoke.mjs` started the adapter in a clean environment with the login of the user in `~/.claude` and
`ANTHROPIC_BASE_URL` of ccproxy. Prompts: the project word, the skill word, a file write, a tool of
`test/mcp-loopback-server.mjs`. Then a second adapter process with `session/load`. Then an `initialize` and a
closed stdin.

## Result

| Function | Result |
|----------|--------|
| Subscription login through the adapter | Yes (`~/.claude` credentials) |
| Project `CLAUDE.md` | Yes: `TANGERINE-42` |
| Project skill | Yes: `OKAPI-7` (tool call "Load skill") |
| File write | Yes: `hello.txt` |
| `session/load` in a new process | Yes: "I created hello.txt, and the secret project word was TANGERINE-42." |
| HTTP MCP on `127.0.0.1` | Yes: tool call `hostmcp: get_host_word`, reply `HOSTWORD-99` |
| Stop on stdin EOF | Yes: the process stopped approximately 10 ms after stdin closed |

More facts:

- `initialize` reports `loadSession: true` and `mcpCapabilities: {http, sse, acp}`. Thus, Happier sends its MCP
  server as an HTTP URL, not as a stdio command.
- The adapter loads the setting sources `user`, `project` and `local` (source: `settingSources`).
- `CLAUDE_CODE_EXECUTABLE` can select an other Claude Code binary. Else the adapter uses the binary of the Agent
  SDK package (approximately 400 MB).
- There were no permission requests: the user settings permit the tools. A test with permission requests is open.
- Resume needs the same `CLAUDE_CONFIG_DIR`.

## Decision

The adapter is sufficient for ADR-0007. The wrapper keeps one configuration directory for each session.

## Effect on ADRs and ideas

- ADR-0007: supports the decision. It stays Proposed until S0-2 and S0-3 (plan 04).
