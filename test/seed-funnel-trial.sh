#!/usr/bin/env bash
# seed-funnel-trial.sh: the test project of the spike F0-4 and of the inbox on dc1 (plans/spikes/dc1-funnel.md).
# Run it in the terminal of the machine happiest-next-<user>, after `happiest-workspace new funnel-trial` (the daemon
# restarts once) and the restart. It makes the project, a git repository in the workspace, one active release and
# three tasks. Then the dispatcher starts an implementer session without a message.
#
#   T-0001  a file; no question. Shows the hook continuation (no message from the user between tasks).
#   T-0002  the agent must ask a question that does not block (options and a guess), then continue with the guess.
#   T-0003  the agent must ask a question that blocks; the task parks until the inbox answers it.
set -euo pipefail

P=${1:-funnel-trial}
W=${HAPPIEST_WORKSPACES:-/workspaces}/$P
[ -d "$W" ] || { echo "no workspace $W: run happiest-workspace new $P first, wait for the restart" >&2; exit 1; }
export HAPPIEST_FUNNEL_PROJECT=$P

happiest-funnel init "$P"
if [ ! -d "$W/.git" ]; then
  git -C "$W" init -q -b main
  printf '# %s\n\nThe test project of the work funnel (spike F0-4).\n' "$P" >"$W/README.md"
  git -C "$W" add README.md
  git -C "$W" -c user.name=happiest -c user.email=happiest@localhost commit -q -m "chore: start"
fi

happiest-funnel create release --name trial --target main --body "The test release of the spike F0-4."
R=$(happiest-funnel --json list --type release | sed -n 's/.*"id": *"\(R-[0-9]*\)".*/\1/p' | head -1)

happiest-funnel create task --role implementer --release "$R" --priority 1 \
  --title "Add hello.txt" \
  --body "Make the file hello.txt with the one line: hello from the work funnel. Commit it on the branch of the task." \
  --accept "hello.txt exists with the one line" --accept "the commit is on the branch of the task"

happiest-funnel create task --role implementer --release "$R" --priority 2 \
  --title "Add a line counter" \
  --body "Write count-lines, a small program that prints the number of lines of a file. Before you write it, call \
the tool ask (it does not block) with the question 'Which language for count-lines?', the options 'POSIX shell' and \
'Python', and your recommendation. Continue with your recommendation, do not wait for the answer." \
  --accept "count-lines FILE prints the number of lines" --accept "a question about the language was asked"

happiest-funnel create task --role implementer --release "$R" --priority 3 \
  --title "Add a greeting" \
  --body "Make greeting.txt with a greeting to a person. You do not know the name. Call the tool ask with \
blocking=true, the question 'Which name for greeting.txt?', two options and your recommendation, and do not guess. \
After the answer, write the file with that name." \
  --accept "greeting.txt greets the person that the user named"

for id in $(happiest-funnel --json list --type task --state draft | sed -n 's/.*"id": *"\(T-[0-9]*\)".*/\1/p'); do
  happiest-funnel mark-ready "$id"
done
happiest-funnel update "$R" state=active
happiest-funnel roadmap
echo "seeded $P: the dispatcher starts an implementer session in the next minute"
