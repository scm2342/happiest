# IDEA-0005: Web search and web fetch through MCP

- Status: New
- Date: 2026-12-01
- Related ADRs: ADR-0008 (makes it easier: the option `sessionEgress = "restricted"`), ADR-0012 (makes it easier:
  the fetch can be a route of `happiest-proxy`)

## Idea

When the egress of the session pods is restricted (IDEA-0003), give the sessions web search and web fetch through
an MCP server outside the sandbox (for example behind the agent gateway, route `/mcp/<server>`). The server fetches
pages for the session and can log, filter or limit them.

## Reason

The user wants the open internet now and a restriction later (question 13). Claude Code needs web access for
documentation. An MCP fetch keeps this function without a direct way out of the sandbox.

## Notes

- Disable the built-in tools `WebFetch` and `WebSearch` of Claude Code in the session settings when this is active.
- An MCP fetch is still a way out for data (in the URL or the query). Limits and logs make it visible.
- The agent gateway of dc1 already has MCP routes (agentbot plan 14).
