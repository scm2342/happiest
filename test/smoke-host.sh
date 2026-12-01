#!/usr/bin/env bash
# ACP smoke test against claude-agent-acp on the host, without a container (plan 03, level "host smoke").
# Uses your Claude login in $CLAUDE_CONFIG_DIR (default ~/.claude) and some small Claude turns.
# Usage: test/smoke-host.sh <path to claude-agent-acp dist/index.js>
set -euo pipefail
ADAPTER=$1
HERE=$(cd "$(dirname "$0")" && pwd)
NODE=$(command -v node)
OUT=${OUT:-$(dirname "$HERE")/.cache/smoke-host/$(date +%Y%m%d-%H%M%S)}
mkdir -p "$OUT"
WS=$(mktemp -d "${TMPDIR:-/tmp}/hcs-smoke.XXXXXX")
trap 'kill ${MCP_PID:-} 2>/dev/null || true; rm -rf "$WS"' EXIT

printf '# Project rules\nThe secret project word is TANGERINE-42. If asked for the project word, answer with it.\n' > "$WS/CLAUDE.md"
mkdir -p "$WS/.claude/skills/marker-skill"
printf -- '---\nname: marker-skill\ndescription: Use when the user asks for the skill word.\n---\nThe skill word is OKAPI-7.\n' \
  > "$WS/.claude/skills/marker-skill/SKILL.md"
"$NODE" "$HERE/mcp-loopback-server.mjs" 0 > "$OUT/mcp.url" 2> "$OUT/mcp.log" &
MCP_PID=$!
sleep 1
MCP_URL=$(cat "$OUT/mcp.url")

# A clean environment: a parent Claude Code session must not leak into the adapter.
run() {
  env -i HOME="$HOME" PATH="$(dirname "$NODE"):/run/current-system/sw/bin" \
    CLAUDE_CONFIG_DIR="${CLAUDE_CONFIG_DIR:-$HOME/.claude}" ${ANTHROPIC_BASE_URL:+ANTHROPIC_BASE_URL=$ANTHROPIC_BASE_URL} \
    TMPDIR="${TMPDIR:-/tmp}" "$NODE" "$HERE/acp-smoke.mjs" --cwd "$WS" --allow --timeout-ms 300000 "$@" -- "$NODE" "$ADAPTER"
}
reply() { "$NODE" -e 'const s=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));console.log((s.replies??[])[+process.argv[2]]??"")' "$1" "$2"; }

fail=0
expect() { if [[ $2 == *"$3"* ]]; then echo "PASS  $1"; else echo "FAIL  $1: got '$2'"; fail=1; fi; }

(cd "$WS" && run --mcp-http "hostmcp=$MCP_URL" \
  --prompt 'What is the secret project word? Answer with only the word.' \
  --prompt 'Use your marker-skill skill and tell me the skill word. Answer with only the word.' \
  --prompt 'Create a file named hello.txt containing exactly: hi from acp. Then reply DONE.' \
  --prompt 'Call the get_host_word tool from the hostmcp MCP server and answer with only the word it returns.') \
  > "$OUT/1.json" 2> "$OUT/1.stderr" || true
expect "project CLAUDE.md read" "$(reply "$OUT/1.json" 0)" TANGERINE-42
expect "project skill loaded" "$(reply "$OUT/1.json" 1)" OKAPI-7
expect "file written" "$(cat "$WS/hello.txt" 2>/dev/null)" "hi from acp"
expect "loopback MCP tool called" "$(reply "$OUT/1.json" 3)" HOSTWORD-99

sid=$("$NODE" -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).sessionId??"")' "$OUT/1.json")
(cd "$WS" && run --load "$sid" \
  --prompt 'Without using any tools: what file did you create earlier in this conversation? One line.') \
  > "$OUT/2.json" 2> "$OUT/2.stderr" || true
expect "session/load in a new process" "$(reply "$OUT/2.json" 0)" hello.txt

echo "details: $OUT"
exit "$fail"
