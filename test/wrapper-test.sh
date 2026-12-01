#!/usr/bin/env bash
# Offline test of bin/happier-claude-sandbox with a fake podman (plan 03, level "unit"; part of check).
# The fake podman records each call and, for `run`, acts as the container: it copies stdin to stdout until EOF.
# Usage: test/wrapper-test.sh [path to the wrapper]
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
WRAPPER=${1:-$(dirname "$HERE")/bin/happier-claude-sandbox}
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT

export HOME=$T/home
export HCS_STATE_DIR=$T/state
export PODMAN=$T/podman
export CALLS=$T/calls
mkdir -p "$HOME/.claude/skills/real-skill" "$HOME/.agents/skills/linked-skill" "$T/ws"
ln -s ../../.agents/skills/linked-skill "$HOME/.claude/skills/linked-skill"
echo "user rules" > "$HOME/.claude/CLAUDE.md"
mkdir -p "$HCS_STATE_DIR" && (umask 077 && echo "tok-123" > "$HCS_STATE_DIR/oauth-token")

{ echo "#!$(command -v bash)"; cat; } > "$PODMAN" <<'EOF'
printf '%s\n' "$*" >> "$CALLS"
case "$1" in
  run) [[ " $* " == *" -e CLAUDE_CODE_OAUTH_TOKEN "* ]] && echo "token-in-env=${CLAUDE_CODE_OAUTH_TOKEN:-}" >> "$CALLS"
       exec cat ;;
  ps)  cat "$CALLS.ps" 2>/dev/null ;;
  rm)  echo "removed ${*: -1}" >> "$CALLS" ;;
esac
EOF
chmod +x "$PODMAN"

fail=0
pass() { echo "PASS  $*"; }
bad() { echo "FAIL  $*"; fail=1; }
has() { if grep -qF -- "$2" "$CALLS"; then pass "$1"; else bad "$1: no '$2' in:"; cat "$CALLS"; fi; }
hasnt() { if grep -qF -- "$2" "$CALLS"; then bad "$1: found '$2'"; else pass "$1"; fi; }

# 1. A session: stdin reaches the "container", stdout comes back, the arguments are complete.
: > "$CALLS"
out=$(cd "$T/ws" && echo '{"ping":1}' | HAPPIER_SESSION_ID='abc/1' "$WRAPPER")
[[ $out == '{"ping":1}' ]] && pass "stdin and stdout pass through" || bad "pass-through: got '$out'"
ws=$(cd "$T/ws" && pwd -P)
has "container name from the session ID (unsafe characters replaced)" "--name hcs-abc_1"
has "workspace mounted at the same path" "-v $ws:$ws:rw"
has "working directory is the workspace" "-w $ws"
has "per-session config directory" "-v $HCS_STATE_DIR/sessions/abc_1/claude:/home/node/.claude:rw"
has "user CLAUDE.md seeded read-only" "/home/node/.claude/CLAUDE.md:ro"
has "symlinked skill mounted by its real path" "-v $HOME/.agents/skills/linked-skill:/home/node/.claude/skills/linked-skill:ro"
has "runsc by default, with its flags" "--runtime runsc --runtime-flag=ignore-cgroups --runtime-flag=network=host"
has "token passed by name only" "-e CLAUDE_CODE_OAUTH_TOKEN "
has "token value reaches podman through the environment" "token-in-env=tok-123"
hasnt "token value not on the command line" "CLAUDE_CODE_OAUTH_TOKEN=tok-123"
has "capabilities dropped" "--cap-drop=all"
has "stale container removed before the start" "removed hcs-abc_1"
[[ $(stat -c %a "$HCS_STATE_DIR/sessions/abc_1/claude") == 700 ]] && pass "config directory is mode 700" || bad "config mode"

# 2. No session ID (a capability probe): a throwaway config directory, removed at the end.
: > "$CALLS"
(cd "$T/ws" && echo x | "$WRAPPER" > /dev/null)
has "probe gets a probe container name" "--name hcs-probe-"
[[ -z $(ls -A "$HCS_STATE_DIR/tmp") ]] && pass "probe config directory removed" || bad "probe dir left: $(ls "$HCS_STATE_DIR/tmp")"

# 3. SIGTERM: the wrapper removes the container and exits fast.
: > "$CALLS"
mkfifo "$T/fifo"
(cd "$T/ws" && HAPPIER_SESSION_ID=term exec "$WRAPPER") < "$T/fifo" > /dev/null &
wpid=$!
exec 7> "$T/fifo"
for _ in $(seq 1 50); do grep -q "^run " "$CALLS" && break; sleep 0.1; done
t0=$(date +%s%N)
kill -TERM "$wpid"
wait "$wpid" && rc=0 || rc=$?
ms=$(( ($(date +%s%N) - t0) / 1000000 ))
exec 7>&-
[[ $rc == 143 ]] && pass "exit code 143 after SIGTERM" || bad "exit code after SIGTERM: $rc"
(( ms < 1000 )) && pass "exit within Happier's 1 s grace (${ms} ms)" || bad "SIGTERM exit took ${ms} ms"
[[ $(grep -c "removed hcs-term" "$CALLS") -ge 2 ]] && pass "container removed on SIGTERM" || bad "no removal on SIGTERM"

# 4. --reap: remove containers whose wrapper is gone, keep the others.
: > "$CALLS"
printf 'hcs-dead 999999\nhcs-alive %s\n' "$$" > "$CALLS.ps"
"$WRAPPER" --reap 2> /dev/null
has "reap removes an orphan" "removed hcs-dead"
hasnt "reap keeps a live session" "removed hcs-alive"

# 5. --print: no container starts.
: > "$CALLS"
(cd "$T/ws" && HAPPIER_SESSION_ID=p "$WRAPPER" --print) | grep -q "run --rm -i" && pass "--print shows the command" || bad "--print"
hasnt "--print does not run podman" "run --rm"

# 6. HCS_RUNTIME=runc: no runsc flags.
: > "$CALLS"
(cd "$T/ws" && echo x | HAPPIER_SESSION_ID=r HCS_RUNTIME=runc "$WRAPPER" > /dev/null)
hasnt "runc gets no runsc flags" "--runtime-flag"

exit "$fail"
