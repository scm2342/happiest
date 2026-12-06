# Spike: the work funnel on dc1 (F0-4 and the inbox)

- Date: 2026-12-06 (prepared; not run yet)
- Versions: happiest-next with F1 to F6, adapter 0.112.0, Happier 0.2.24
- Test: manual on dc1, with the Happier app of the user. The reason: only the app shows what the user sees.
  Seed: `test/seed-funnel-trial.sh`. The steps for the user: `docs/dc1-funnel-test.md`.

## Question

1. F0-4: how does the Happier app show a turn that the Stop hook continues? Can the user stop it? What happens to a
   message of the user during such a turn? Can the user see the files that the session makes?
2. F5: can the user answer the questions of the funnel in the inbox session in a short form ("1: 2", "all ok")?
   Does the inbox session map the numbers of the batch to the correct questions?
3. Does a real model follow the reason of a Stop block (call `next_item`, continue the task, call `ask`)?

## Method

Preparation (the user, in the terminal of the machine `happiest-next-<user>` in the app; about 3 minutes):

1. `happiest-workspace new funnel-trial`. The daemon restarts once (about a minute).
2. Copy `test/seed-funnel-trial.sh` into the terminal and run it. It makes the project, a git repository, the active
   release `R-0001` and three ready tasks of the role `implementer`:
   - T-0001: a file, without a question.
   - T-0002: a question that does not block (`ask`), then the agent continues with its recommendation.
   - T-0003: a question that blocks; the task parks.

Observation A, the dispatcher and the hooks (about 10 minutes; do not send a message first):

1. In the next minute, a new session of the role `implementer` appears in the app. Record how it appears (title, a
   notification).
2. Watch the session. Record:
   - A1: is there a visible end of the turn between T-0001 and T-0002? What does the app show for the Stop block?
   - A2: does the session call `next_item`, `heartbeat`, `submit` in that order?
   - A3: does T-0002 make a question (`happiest-funnel inbox`) and does the session continue without an answer?
   - A4: does T-0003 park (`happiest-funnel list --type task`: `blocked`)? Does the session stop then?
3. During a long turn, send the message "status?". Record A5: does the app accept it, and when does the session
   answer it?
4. Start a second turn and press stop in the app. Record A6: does the turn stop, or does the Stop hook continue it?
5. Open the file list of the session in the app. Record A7: are `hello.txt` and `count-lines` visible in
   `/workspaces/funnel-trial/.w/T-0001` and `.w/T-0002`?
6. After a `submit`, the dispatcher starts a session of the role `verifier`. Record A8: does it run the commands of
   `next_item` (`happiest-task worktree`, the checks, `happiest-task integrate`, `happiest-task remove`), and is the
   task `done` with one commit on `happiest/integration` (`git -C /workspaces/funnel-trial log --oneline
   happiest/integration`)? The main checkout stays on `main`.

Observation B, the inbox (about 5 minutes):

1. Start a session with the backend `happiest` in `/workspaces/funnel-trial`. It is the inbox session.
2. Write "inbox". Record B1: does it show the questions in a batch, with numbers, options and the recommendation?
3. Answer in the short form, for example "1: 2, 2: ok". Record B2: did the session record the correct answer for
   each question (`happiest-funnel show Q-000N`)?
4. Record B3: after the answer to the blocking question, is T-0003 `ready` again, and does the dispatcher start a
   session for it?
5. Record B4: if the answer to T-0002 is not the guess, is the task flagged (`happiest-funnel show T-0002`)?

Data for the log (the agent, with read access to dc1): the logs of the containers `funnel`, `dispatcher` and `proxy`
in the daemon pod; the hook metric `happiest_funnel_requests_total{route="hook"}`.

Clean up: stop the sessions in the app; `happiest-funnel pause` stops the dispatcher for the project. The workspace
can stay.

## Result

Not run yet.

## Decision

Not run yet.

## Effect on ADRs and ideas

Not run yet. A pass of F0-4 is one condition of ADR-0016 (Proposed) (refer to 04, phase 3, "Exit").
