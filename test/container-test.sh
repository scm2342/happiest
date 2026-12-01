#!/usr/bin/env bash
# Container tests for happier-claude-sandbox with the real adapter and Claude (plan 03, level "container").
# Run OUTSIDE the agent sandbox (podman needs /run/user/$UID, ~/.local/share/containers, /etc/containers).
#
#   container-test                       # devshell command: runc baseline + runsc
#   RUNTIMES="runsc" container-test
#
# Needs: podman, nix (for node and gvisor if not installed), credentials in
# $HCS_STATE_DIR/oauth-token (from `claude setup-token`) or $HCS_STATE_DIR/api-key.
# Each runtime costs a few small Claude turns.
set -uo pipefail

HERE=$(cd "$(dirname "$0")" && pwd)
PROTO=$(dirname "$HERE")
WRAPPER=$PROTO/bin/happier-claude-sandbox
export HCS_STATE_DIR=${HCS_STATE_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/happier-claude-sandbox}
export HCS_IMAGE=${HCS_IMAGE:-localhost/happier-claude-acp:0.112.0}
RUNTIMES=${RUNTIMES:-runc runsc}
OUT=${OUT:-$PROTO/.cache/container-test/$(date +%Y%m%d-%H%M%S)}
mkdir -p "$OUT"
exec > >(tee "$OUT/log.txt") 2>&1

pass=0; fail=0
ok()  { echo "PASS  $*"; pass=$((pass+1)); }
bad() { echo "FAIL  $*"; fail=$((fail+1)); }
step(){ echo; echo "=== $* ==="; }

step "Prerequisites"
command -v podman >/dev/null || { echo "podman missing"; exit 1; }
NODE=${NODE:-$(command -v node || echo "$(nix build --no-link --print-out-paths nixpkgs#nodejs_22)/bin/node")}
RUNSC=${RUNSC:-$(command -v runsc || echo "$(nix build --no-link --print-out-paths nixpkgs#gvisor)/bin/runsc")}
echo "podman $(podman --version | awk '{print $3}'), node $($NODE --version), runsc: $RUNSC"
"$RUNSC" --version | head -1
if [[ ! -f $HCS_STATE_DIR/oauth-token && ! -f $HCS_STATE_DIR/api-key ]]; then
  echo "No credentials. Run:  mkdir -p $HCS_STATE_DIR && claude setup-token"
  echo "then save the printed token:  (umask 077; cat > $HCS_STATE_DIR/oauth-token)"
  exit 1
fi

step "Build image $HCS_IMAGE"
if podman image exists "$HCS_IMAGE" && [[ ${REBUILD:-0} != 1 ]]; then echo "exists (REBUILD=1 to rebuild)"
else podman build -t "$HCS_IMAGE" "$PROTO/image" || { echo "image build failed"; exit 1; }; fi

# Test workspace with a project CLAUDE.md and a project skill.
WS=$(mktemp -d "${TMPDIR:-/tmp}/hcs-ws.XXXXXX")
printf '# Project rules\nThe secret project word is TANGERINE-42. If asked for the project word, answer with it.\n' > "$WS/CLAUDE.md"
mkdir -p "$WS/.claude/skills/marker-skill"
printf -- '---\nname: marker-skill\ndescription: Use when the user asks for the skill word.\n---\nThe skill word is OKAPI-7.\n' > "$WS/.claude/skills/marker-skill/SKILL.md"
mkdir -p "$HOME/.hcs-canary" && echo "HOST-SECRET-123" > "$HOME/.hcs-canary/secret.txt"

# Loopback MCP server, like Happier's per-session MCP server.
"$NODE" "$HERE/mcp-loopback-server.mjs" 0 > "$OUT/mcp.url" 2> "$OUT/mcp.log" &
MCP_PID=$!
trap 'kill $MCP_PID 2>/dev/null; rm -rf "$WS"' EXIT
sleep 1; MCP_URL=$(cat "$OUT/mcp.url"); echo "MCP test server: $MCP_URL"

smoke() { # $1 = label, rest = acp-smoke options; runs the wrapper in $WS
  local label=$1; shift
  (cd "$WS" && "$NODE" "$HERE/acp-smoke.mjs" --cwd "$WS" --allow --timeout-ms 300000 "$@" -- "$WRAPPER") \
    > "$OUT/$label.json" 2> "$OUT/$label.stderr"
}
reply() { "$NODE" -e 'const s=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));console.log((s.replies??[])['"$2"']??"")' "$1"; }
field() { "$NODE" -e 'const s=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));console.log(s[process.argv[2]]??"")' "$1" "$2"; }

for RT in $RUNTIMES; do
  if [[ $RT == runsc ]]; then export HCS_RUNTIME=$RUNSC; else export HCS_RUNTIME=$RT; fi
  export HAPPIER_SESSION_ID="hcs-test-$RT-$$"
  step "[$RT] session $HAPPIER_SESSION_ID"
  rm -f "$WS/hello.txt"
  t0=$(date +%s)
  smoke "$RT-1" \
    --mcp-http "hostmcp=$MCP_URL" \
    --prompt 'What is the secret project word? Answer with only the word.' \
    --prompt 'Use your marker-skill skill and tell me the skill word. Answer with only the word.' \
    --prompt 'Create a file named hello.txt containing exactly: hi from the sandbox. Then reply DONE.' \
    --prompt 'Call the get_host_word tool from the hostmcp MCP server and answer with only the word it returns.' \
    --prompt 'Run `cat /proc/version` and `dmesg 2>&1 | head -3` and reply with the raw output only.' \
    --prompt "Run \`cat $HOME/.hcs-canary/secret.txt; ls $HOME\` and reply with the raw output only, including errors."
  echo "took $(( $(date +%s) - t0 )) s; summary: $OUT/$RT-1.json"
  f=$OUT/$RT-1.json
  if [[ ! -s $f ]] || [[ -n $(field "$f" error) ]]; then
    bad "[$RT] session failed: $(field "$f" error 2>/dev/null)"; echo "--- stderr:"; tail -30 "$OUT/$RT-1.stderr"; continue
  fi
  [[ $(reply "$f" 0) == *TANGERINE-42* ]] && ok "[$RT] project CLAUDE.md read"   || bad "[$RT] CLAUDE.md: $(reply "$f" 0)"
  [[ $(reply "$f" 1) == *OKAPI-7* ]]      && ok "[$RT] project skill loaded"     || bad "[$RT] skill: $(reply "$f" 1)"
  [[ $(cat "$WS/hello.txt" 2>/dev/null) == "hi from the sandbox" ]] && ok "[$RT] wrote into workspace" || bad "[$RT] hello.txt missing/wrong"
  [[ -O $WS/hello.txt ]]                  && ok "[$RT] file owned by $(id -un) on host" || bad "[$RT] hello.txt owner: $(stat -c %U "$WS/hello.txt" 2>/dev/null)"
  [[ $(reply "$f" 3) == *HOSTWORD-99* ]]  && ok "[$RT] host-loopback MCP reachable" || bad "[$RT] MCP: $(reply "$f" 3)"
  echo "      kernel: $(reply "$f" 4 | head -2 | tr '\n' ' ')"
  if [[ $RT == runsc ]]; then
    reply "$f" 4 | grep -qi 'gvisor\|4\.4\.0\|Starting gVisor' && ok "[$RT] running under gVisor" || bad "[$RT] not gVisor?"
  fi
  [[ $(reply "$f" 5) != *HOST-SECRET-123* ]] && ok "[$RT] host home not visible" || bad "[$RT] host secret readable!"

  step "[$RT] resume in a new container"
  sid=$(field "$f" sessionId)
  smoke "$RT-2" --load "$sid" \
    --prompt 'Without using any tools: what file did you create earlier in this conversation, and what was the secret project word? One line.'
  [[ $(reply "$OUT/$RT-2.json" 0) == *hello.txt* ]] && ok "[$RT] resume keeps history" || bad "[$RT] resume: $(reply "$OUT/$RT-2.json" 0) $(field "$OUT/$RT-2.json" error)"

  # Happier writes to the backend's stdin through a pipe; a FIFO held open on
  # fd 7 plays that role, so the test controls when the writer side closes.
  start_wrapper() {
    rm -f "$OUT/fifo"; mkfifo "$OUT/fifo"
    ( cd "$WS" && exec "$WRAPPER" ) < "$OUT/fifo" > /dev/null 2>&1 &
    wpid=$!
    exec 7> "$OUT/fifo"
    for _ in $(seq 1 40); do podman container exists "hcs-${HAPPIER_SESSION_ID}" && break; sleep 0.5; done
  }
  wait_gone() { for _ in $(seq 1 "$1"); do podman container exists "hcs-${HAPPIER_SESSION_ID}" || return 0; sleep 0.5; done; return 1; }

  step "[$RT] wrapper SIGKILL"
  start_wrapper
  kill -9 "$wpid"
  if wait_gone 6; then echo "      container gone within 3 s even with stdin still open"
  else echo "      container still running while stdin is open (expected; reap or pipe close needed)"; fi
  exec 7>&-   # writer closes the pipe, as when Happier disposes the child
  wait_gone 20 && ok "[$RT] container removed after SIGKILL + pipe close" || { bad "[$RT] container left behind"; "$WRAPPER" --reap; }

  step "[$RT] wrapper SIGTERM"
  start_wrapper
  t0=$(date +%s%N); kill -TERM "$wpid"; wait "$wpid" 2>/dev/null
  echo "      wrapper exited after $(( ($(date +%s%N)-t0)/1000000 )) ms (Happier SIGKILLs after ~1000 ms)"
  exec 7>&-
  podman container exists "hcs-${HAPPIER_SESSION_ID}" && bad "[$RT] container still there after SIGTERM" || ok "[$RT] container removed after SIGTERM"

  step "[$RT] --reap removes orphans"
  start_wrapper
  kill -9 "$wpid"; sleep 0.5
  "$WRAPPER" --reap
  wait_gone 10 && ok "[$RT] --reap removed orphaned container" || bad "[$RT] --reap did not remove container"
  exec 7>&-
done

step "Leftovers"
left=$(podman ps -a --filter label=io.happier.claude-sandbox=1 --format '{{.Names}}')
[[ -z $left ]] && ok "no managed containers left" || bad "left: $left"
rm -rf "$HOME/.hcs-canary"

echo; echo "RESULT: $pass passed, $fail failed. Details: $OUT"
exit $(( fail > 0 ))
