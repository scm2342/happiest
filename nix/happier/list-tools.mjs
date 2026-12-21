// happiest-list-tools (the check mcp-tool-table, question 69): prints the names of all built-in MCP tools of the
// Happier CLI, one for each line. The table of happiest-proxy (happiest-proxy --print-mcp-tools) must have the same
// names: a new tool of Happier fails the check until it has a class in internal/proxy/mcptools.go.
//
// The list is HAPPIER_BUILT_IN_TOOLS in the file logger-*.mjs. The file has a hash in its name and the export has a
// short name; both change with the version, thus the script finds them by the prefix and by the name in the source
// (as ensure-backend.mjs). Environment: DIST (the dist directory of the Happier CLI).
import { readdirSync, readFileSync } from "node:fs";

const NAME = "HAPPIER_BUILT_IN_TOOLS";
const dist = process.env.DIST;
if (!dist) {
  console.error("DIST is not set");
  process.exit(1);
}
// More than one file can have the prefix: the file with the list in its exports is the right one.
const exportOf = (f) => {
  const text = readFileSync(dist + "/" + f, "utf8");
  const m = text.slice(text.lastIndexOf("export {")).match(new RegExp("[{,\\s]" + NAME + "( as ([A-Za-z0-9_$]+))?[,\\s}]"));
  return m ? m[2] || NAME : null;
};
const files = readdirSync(dist).filter((f) => f.startsWith("logger-") && f.endsWith(".mjs") && exportOf(f));
if (files.length !== 1) {
  console.error(`${files.length} files logger-*.mjs with ${NAME} in ${dist} (another Happier version?)`);
  process.exit(1);
}
const tools = (await import(dist + "/" + files[0]))[exportOf(files[0])];
if (!Array.isArray(tools) || tools.length === 0 || typeof tools[0]?.name !== "string") {
  console.error(`${files[0]} does not export the list ${NAME} (another Happier version?)`);
  process.exit(1);
}
for (const t of tools) console.log(t.name);
