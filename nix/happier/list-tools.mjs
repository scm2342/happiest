// happiest-list-tools (the check mcp-tool-table, question 69): prints the names of all built-in MCP tools of the
// Happier CLI, one for each line. The table of happiest-proxy (happiest-proxy --print-mcp-tools) must have the same
// names: a new tool of Happier fails the check until it has a class in internal/proxy/mcptools.go.
//
// The export name is pinned to the Happier version of the flake (0.2.24), as in ensure-backend.mjs. Environment: DIST
// (the dist directory of the Happier CLI).
const dist = process.env.DIST;
if (!dist) {
  console.error("DIST is not set");
  process.exit(1);
}
const logger = await import(dist + "/logger-C9E16Tma.mjs");
const tools = logger.H;
if (!Array.isArray(tools) || tools.length === 0 || typeof tools[0]?.name !== "string") {
  console.error("the export H of logger-*.mjs is not the list of the built-in tools (another Happier version?)");
  process.exit(1);
}
for (const t of tools) console.log(t.name);
