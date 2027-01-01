# happiest: guide for a new user

This guide takes you from nothing to Claude Code sessions on dc1 that work through a queue of tasks. You need no
access to the cluster, no command line on the cluster, and no help from the admin except one: your account in
Keycloak. Each section starts with a skip rule: if it applies to you, go to the section it names.

happiest is in an early state. If a step does not work as written here, tell the admin. The names of menus in the
Happier app can be slightly different from this guide.

> **Names during the transition.** happiest runs on dc1 next to an older version that will be retired. Until then,
> the address of the portal and the name of your machine carry the suffix `-next`: the portal is
> <https://dc1.example.org/happiest-next>, your machine is `happiest-next-<your name>`. This guide uses these
> real names.

## What you get

- Claude Code sessions that run on dc1, each in its own sandbox, not on your laptop.
- You control them with the Happier app from your phone, the web or the desktop. They continue when your laptop is
  off.
- Claude uses **your** Claude subscription.
- **The work funnel:** sessions with roles take tasks from a queue. A session with the role `spec` turns what you
  want into tasks; `implementer` sessions do the work; a `verifier` session checks it. A question parks one task,
  and the agent takes the next one. You answer questions when you have time. Section [The work
  funnel](#the-work-funnel) explains it; `research/work-funnel.pdf` in the repository explains it with pictures.
- Normal sessions without a role work too, as one Claude Code session in a sandbox.
- Section [How to use it](#how-to-use-it) has short stories from the daily work.

## Overview

| Step | What | Where | Skip it when |
|------|------|-------|--------------|
| 0 | Prerequisites | | |
| 1 | Make a Happier account | Happier app | you have a Happier account |
| 2 | Connect more devices to Happier (optional) | Happier app | you use only one device |
| 3 | Get a Claude setup token | Laptop | you have a valid setup token |
| 4 | Save the token in Happier | Happier app | the saved secret exists |
| 5 | Log in to the portal: your daemon is made | Browser | the portal shows your daemon |
| 6 | Approve your daemon | Portal and Happier | the portal says "Your daemon is logged in" |
| 7 | Check the backend `happiest` (your daemon makes it) | Happier app | the backend exists |
| 8 | Start your first session | Happier app | |
| 9 | Check that it works | Portal | |

## Step 0: Prerequisites

You need:

- **A Keycloak account in the group `happiest-users`.** The admin adds you once (realm `happiest`) and gives you
  your user name and a first password. That is all the admin does; your daemon on dc1 is made when you first log in
  to the portal.
- **A Claude subscription** (Pro or Max) of your own. happiest does not give you one.
- **A browser.** Recommended: also a phone (iOS or Android) for the Happier app.
- **For step 3 only: a laptop** with a terminal, once a year.

## Step 1: Make a Happier account

> **Skip:** if you have a Happier account, go to step 2.

Happier has no password. Your account is a key that lives on your devices. If you lose all devices and the backup
of the key, you lose the account (also your sessions on dc1).

1. Install the Happier app on your phone (App Store or Google Play: "Happier"). Recommended: start on the phone; it
   makes it easy to connect more devices later. Without a phone: use the web app at <https://cloud.happier.dev>.
2. Open the app and select **Create account**. Keep the server "Happier Cloud" (the default).
3. When the app shows the **recovery key** (or "secret key"): write it down or save it in your password manager.
   Do this now. It is the only way back into your account.

## Step 2: Connect more devices to Happier (optional)

> **Skip:** if you use only one device, or your devices are already connected, go to step 3.

Connect each device with the same account. Do not make a second account.

1. On the new device (for example the web app at <https://cloud.happier.dev> on your laptop), select **Sign in**.
2. The new device shows a QR code. On your phone, in the Happier app, scan it (or use **Add device** / **Link
   device** in the settings) and confirm.
3. The new device now shows the same account.

## Step 3: Get a Claude setup token

> **Skip:** if you have a valid Claude setup token (it starts with `sk-ant-oat01-` and is less than one year old),
> go to step 4.

The token lets happiest use your Claude subscription. You make it once with Claude Code on your laptop. It is valid
for one year.

1. Install Claude Code on your laptop, if you do not have it: refer to
   <https://docs.claude.com/en/docs/claude-code/setup> (for example `npm install -g @anthropic-ai/claude-code`).
2. In a terminal, run:

   ```sh
   claude setup-token
   ```

3. A browser window opens. Log in with your Claude account and confirm.
4. The terminal shows the token (`sk-ant-oat01-…`). Copy it for step 4.

Keep the token secret, like a password. Do not put it into a chat, a file in git or a ticket. To make it invalid,
log out the token in your Claude account.

## Step 4: Save the token in Happier

> **Skip:** if you saved the token as a saved secret before (and it is still valid), go to step 5.

The Happier app encrypts a saved secret on your device. The Happier server cannot read it; only your devices and your
daemon can.

The phone app and the web app have the same screens.

1. In the Happier app, open **Settings** → **Features** and switch on **AI Profiles**. Without it, the app does
   not show **Secrets**.
2. Go back to **Settings**. Under **Profile & Account**, open **Secrets**.
3. Add a secret. Name: exactly `HAPPIEST_CLAUDE_TOKEN`. Value: the token from step 3.
4. Save.

The name matters: your daemon binds each saved secret whose name begins with `HAPPIEST_` to the backend `happiest`
(step 7). Name your git tokens the same way later: `HAPPIEST_GIT_TOKEN_<HOST>` (section [Git](#git)).

## Step 5: Log in to the portal

> **Skip:** if the portal already shows your daemon, go to step 6.

1. Open <https://dc1.example.org/happiest-next> in your browser.
2. The browser goes to the login page of Keycloak (realm "happiest"). Enter your user name and the first password
   from the admin. Keycloak asks for a new password the first time. Set it.
3. You are back on the portal. It shows "Logged in as <your name>" and the section **Your daemon**.
4. The first time, the portal says **"Your daemon is being made"**. happiest now makes your part of dc1: your
   daemon, your Nix builder, your volumes. Reload the page after a minute or two.

If the portal says "your account is not in the group happiest-users", ask the admin to add you to the group.

## Step 6: Approve your daemon

> **Skip:** if the portal says "Your daemon is logged in to Happier", go to step 7.

Your daemon is your "machine" in Happier: the part of happiest on dc1 that starts your sessions. It must be
connected to your Happier account once.

1. On the portal, under **Your daemon**, there are two buttons:
   - **Approve in the Happier web app**: use this on a computer where the Happier web app is logged in (step 2).
   - **Approve in the Happier app (on the phone)**: use this when you opened the portal on your phone.
2. Select one. Happier asks whether you want to connect this machine (terminal). Confirm.
3. Wait 10 to 20 seconds, then reload the portal. It shows "Your daemon is logged in to Happier".
4. In the Happier app, the list of machines now has the machine `happiest-next-<your name>`.

Important:

- **Do not give these links to another person.** The first account that approves gets your daemon.
- The links are valid for about 14 minutes. If they are too old, reload the portal: it shows new links.

## Step 7: Check the backend `happiest`

> **Skip:** if the Happier app shows the backend **happiest** with your secret, go to step 8.

A backend tells Happier how to start a session on dc1. You need one: **happiest**. Your daemon makes it in your
account after step 6, and binds your saved secrets `HAPPIEST_*` to it. It checks again every five minutes, thus a
secret that you save later is bound too. The work funnel needs no more backends: it gives each session its role
itself.

1. In the Happier app, open **Settings** → **AI backends** (or "ACP backends"). Wait up to five minutes after step 6.
2. The list has **happiest (Claude Code in a sandbox)**. Open it: the environment has `HAPPIEST_CLAUDE_TOKEN` = your
   saved secret.

Your daemon never changes a value that is there; it only adds what is missing.

The backend is in your Happier account, thus the app shows it for each of your machines. Do not delete it while
sessions run: on dc1, the running sessions of the backend ended when it was deleted (seen 2026-12-06). To start
again from nothing, delete it when no session runs; your daemon makes it again within five minutes.

**If the backend does not appear** (for example after an update of Happier), add it yourself: **Add ACP backend**
with

| Field | Value |
|-------|-------|
| ID and name | `happiest` |
| Title | `happiest (Claude Code in a sandbox)` |
| Command | `/bin/happiest-launch` |
| Arguments | (none) |
| Session resume | on |
| Environment variables | `HAPPIEST_CLAUDE_TOKEN` = **Saved secret** `HAPPIEST_CLAUDE_TOKEN`; for git also `HAPPIEST_GIT_TOKEN_<HOST>` = the saved secret of the same name |

Do not paste a token as plain text. Do not add a variable `HAPPIEST_FUNNEL_TICKET` or `HAPPIEST_FUNNEL_ROLE`: the
work funnel gives these itself.

## Step 8: Start your first session

1. In the Happier app, start a **new session**.
2. Machine: `happiest-next-<your name>`. If you also have a machine of the older version (`happier-daemon-<your
   name>-…`), do not take that one: the backend **happiest** is in the list of each machine.
3. Agent / backend: **happiest** (the generic ACP icon).
4. Folder: a **workspace**, `/workspaces/<name>`. Each workspace has its own volume, and a session sees only its
   own workspace. Make one in the terminal of the machine (in the app): `happiest-workspace new first-steps`. The
   daemon restarts once (about a minute); then start the session in `/workspaces/first-steps`. To get a repository
   into it, ask the agent to clone it (section [Git](#git)).
   A session in another folder (for example the folder that the app offers first, `/home/happier`) works in a
   temporary folder, and its files are lost when the session ends.
5. Send a first message, for example "Which folder are you in? List the files."

The first answer can take some seconds: happiest starts a sandbox for the session. With the first message, your
daemon also gets the Claude token from your saved secret. Until this first message, the portal says "The proxy has
no Claude token yet": that is normal.

## Step 9: Check that it works

1. Reload the portal. Under **Your daemon** it shows "The proxy has a Claude token".
2. The session answers your message.

If the session says that there is no Claude token: check step 7 (the variable name must be exactly
`HAPPIEST_CLAUDE_TOKEN`, the value a saved secret), then start a new session.

## The work funnel

**Status (2026-12-06): early.** Running on dc1: the service with its tools for the agents, the dispatcher, which
starts and wakes the sessions of the roles, and the hooks that keep a session of a role at work at the end of a turn
(it takes the next task without a message), the inbox with batches of answers. Built and tested, not on dc1 yet: a
worktree for each task, and the integration of approved work onto the target branch.

### The roles

| Role | What it does | Who starts it |
|------|--------------|---------------|
| `inbox` | The session that you talk to: it turns what you want into a plan, releases and tasks, shows the open questions and your own tasks, and records your answers | You: each session that you start in a project has this role |
| `updates` | Optional: reports the progress while you watch, and can only read the work funnel | You: start a session in the project and write only `updates` |
| `spec` | Does planning tasks of the queue (a plan to write, a spike to document) | The dispatcher |
| `implementer` | Takes the next ready task, writes the code and the tests, hands the task to review | The dispatcher |
| `verifier` | Checks the work of an implementer against the acceptance criteria; approves or rejects it | The dispatcher |
| You | Decide, answer, set the order of the work, do the tasks that only a person can do (a test on a phone, a release) | |

All sessions use the one backend **happiest**. The work funnel gives each session its role: the dispatcher gives its
sessions a one-time ticket for their role, and a session that you start in the workspace of a project, without a
ticket, is your `inbox` session, or your `updates` session when its first message is `updates`. A session outside a
project has no role.

A question of an agent always has options and a recommendation. A question that blocks parks its task, and the agent
takes the next one. A question that does not block lets the agent continue with its recommendation until you answer.

### Set up a project (once)

A project of the work funnel is one workspace. In the Happier app, open the terminal of the machine
`happiest-next-<your name>`:

```sh
happiest-workspace new <name>          # the daemon restarts once (about a minute)
happiest-funnel init <name>            # the project: the same name as the workspace
export HAPPIEST_FUNNEL_PROJECT=<name>  # else give --project <name> to each command below
happiest-funnel config get             # the configuration (roles, limits, checks)
```

Clone the repository into the workspace from a session (section [Git](#git)): the main checkout is
`/workspaces/<name>` itself. The agents do not change it. Each task gets its own worktree in
`/workspaces/<name>/.w/<task ID>` on the branch `happiest/<task ID>`; git ignores `.w`, and Syncthing does not sync it.
Optional settings, for example two implementers at the same time, and the checks that the agents run:

```sh
happiest-funnel config set roles.implementer.max_sessions 2
happiest-funnel config set checks '{"submit":["go test ./..."],"approve":["go vet ./...","go test ./..."],"integration":["nix flake check"]}'
```

`submit` runs the implementer before it hands over a task, `approve` the verifier, `integration` a `check` task on
the target branch. A task can name more checks.

### Daily use

1. **Say what you want.** Start a session with the backend **happiest** on your machine, in `/workspaces/<name>`. It
   is your `inbox` session. Describe the feature. The session writes the plan and makes a release and tasks.
2. **Make the release active.** Only you set the order of the work:

   ```sh
   happiest-funnel roadmap
   happiest-funnel update R-0001 state=active
   ```

   Or tell your `inbox` session to do it.
3. **Let it run.** The dispatcher starts the sessions of the roles `implementer` and `verifier` itself. You see them
   in the app and can read or stop each of them. They run without permission requests: the sandbox and the tools of
   the role are their limits.
   Each task gets its own session, with a new context. When a task comes back (the verifier rejects it, or you
   answer its question), the session that did it continues. `roles.<role>.max_sessions` is the number of sessions
   of a role that work at the same time (default 1). A project from before 2026-12-22 needs
   `happiest-funnel config set roles.implementer.tasks_per_session 1` for this.
4. **Answer.** Your phone tells you about a new question that blocks a task. Ask your `inbox` session "what is open?",
   or use the terminal:

   ```sh
   happiest-funnel inbox --limit 5                # blocking questions first; * marks the recommendation
   happiest-funnel answer Q-0001 '#2' Q-0002 '#' Q-0003 "<your answer>"   # option 2, the recommendation, text
   happiest-funnel complete T-0012 "<result>"     # one of your own tasks, for example a test on the phone
   ```

5. **Release.** A session pushes only branches `happiest/…`. The verifier puts approved work onto the branch
   `happiest/integration` (the target branch of the release): one commit for each task. A conflict sends the task
   back to an implementer, who rebases and resolves it. When a release is complete (all its tasks done, the full
   check passed), you get one task: put the named commit onto `main`, make the tag, push, then complete the task
   with the tag. Run your own check
   before the push: the result of the check is a report of an agent.

## How to use it

Short stories from the daily work. Commands with `happiest-funnel` run in the terminal of your machine (Happier app:
the machine → terminal), with `HAPPIEST_FUNNEL_PROJECT` set (section [Set up a project](#set-up-a-project-once)).
Most of it your `inbox` session can do too: tell it in your own words. Only the terminal can change the
configuration and pause the agents.

### "I want a small change, without the work funnel"

1. Start a session with the backend **happiest** in a workspace that is not a project (`happiest-workspace new
   scratch` makes one), or in a project if you want the agent to see the tasks.
2. Tell the agent what you want, for example "fix the typo in the README of `git@github.com:me/app.git`".
3. The agent clones, changes, commits and pushes a branch `happiest/…`. Open the pull request in the web interface of
   the host and merge it there.

### "I want agents to build a feature"

1. Start a session with the backend **happiest** in the project (`/workspaces/<project>`): your `inbox` session.
2. Describe the feature as you would to a colleague: the goal, the limits, how you will know that it works. The
   session asks its questions, writes the plan, and makes a release with tasks. Each task has acceptance criteria.
3. Read the plan (the Happier app shows the files). Ask for changes until you agree.
4. Say "make the release active", or run `happiest-funnel update R-0001 state=active`.
5. Close the app. The dispatcher starts an `implementer` session for the first ready task, and a `verifier` session
   when a task is in review.

### "An agent has a question, and I am on the train"

1. Your phone shows a notification: a question blocks a task.
2. Open your `inbox` session in the Happier app. When it starts, it knows how many questions are open. Ask "what is
   open?". It shows one question, blocking questions first, with a button for each option. The recommendation of
   the agent is the first button.
3. Tap a button, or type your own answer. The session records it, tells you which task is ready again, and shows
   the next question. "all ok" takes the recommendation for all open questions: the session lists them in one line
   each and asks you to confirm with one tap.
4. The parked task is ready again; the dispatcher gives it back to the session that asked, or to a new one.

You do not have to ask. When your `inbox` session is open and idle (its last turn ended), happiest sends it a
message about each new question, blocking or not, after about 20 to 50 seconds. The session then shows the first
new question with its buttons and waits for your answer. Some new questions give one message, and each question
comes once. While a turn runs in
the session, nothing interrupts it. To switch this off: `happiest-funnel push questions off` (refer to "Tell me
when the agents stop").

A question that does not block lets the agent continue on its recommendation. When its task is done before you
answer, the question is closed with that recommendation. The inbox tells you how many such questions there are
("decided by the agent") and shows them when you want. You can confirm one, or decide differently: that makes a
new task, which starts only when you say so.

The session of the inbox does not change the code itself. A change that you dictate there becomes a task, with the
checks and the review.

The buttons need the setting for response options of the Happier app; it is on by default. When you see the text
`<options>` instead of buttons, switch that setting on.

A question that does not block does not send a notification. The agent works on with its recommendation, and the
question waits in the inbox. If your answer is different, the verifier is told, or a new task fixes it.

### "I want to see what happened"

- `happiest-funnel roadmap`: each release with its tasks by state, the open questions, your own tasks.
- `happiest-funnel list --state done` and `happiest-funnel show T-0012`: what a task was, who did it, its commit.
- In the Happier app: each session of the dispatcher is a normal session. Read what the agent did, and see the
  changed files.
- Ask your `inbox` session: "summarize what was done since this morning", or "show me the commits on
  `happiest/integration`".

### "I want a different order"

- **One task first:** `happiest-funnel update T-0007 priority=10` (higher is earlier), or tell your `inbox` session
  "do T-0007 first".
- **A task into a later release:** `happiest-funnel update T-0007 release=R-0002`.
- **A release is not wanted any more:** `happiest-funnel cancel R-0004 "<reason>"`, or tell your `inbox` session.
  Move or cancel its open tasks first. The roadmap then does not show it.
- **A task must wait:** tell your `inbox` session "set T-0007 back to draft", or `happiest-funnel update T-0007
  state=draft`. No agent gets it until it is marked ready again. When a question of a task is open, answer "park it".
- **A task is not wanted any more:** `happiest-funnel cancel T-0007 "<reason>"`. This works for a task that is in
  draft, ready, or parked on a question; not for a task that an agent works on.
- **A new idea in between:** tell your `inbox` session; it makes a task in draft. It goes into the queue only when it
  is marked ready.
- A release cannot go back from active to planned. To stop its work for a time, pause the agents (below).

### "There is a test that only I can do"

Some tasks have the role `human`, for example "test release 0.38 on a phone". They are in your inbox and in the
roadmap; no agent takes them. Do the test, then record the result:

```sh
happiest-funnel complete T-0012 "passed on Pixel 8, release 0.38"
```

A release is complete only when its tasks of the role `human` are done.

**Tasks that each release needs**, for example the slides or the change log: the service makes them when a release
starts. With `"last": true`, such a task waits until the other tasks of the release are done:

```sh
happiest-funnel config set release_templates \
  '[{"title":"Update the slides","role":"implementer","when":"active","last":true,"acceptance":["The slides agree with the plans"]}]'
```

A task that waits can have the state `ready`. The field `waits_for` then names the tasks that it waits for; no agent
gets it before.

### "I want to make a release"

1. When all tasks of a release are done and the full check passed, the roadmap shows the release as `complete`, and
   you get one task: "release 0.38", with a commit ID.
2. The commit is on your git host, in the branch `happiest/integration`; the task has the exact commands (ask your
   `inbox` session to show them). On your laptop: fetch, run your own check on that commit (the check of the agent is a
   report, not a proof), put the commit onto `main`, make the tag, push.
3. Record the tag: `happiest-funnel complete T-0031 v0.38.0`. The release is `released`. The tasks that each release
   needs after the tag (for example a new upgrade test) are made for the next release.

You can leave the release task open for as long as you want. Activate the next release, and the agents work on it in the
meantime. It builds on the release that waits for you.

When a release is done and none is active, your `inbox` session offers the next one with a button. To let the releases
follow each other without you, tell your `inbox` session "turn auto mode on", or run
`happiest-funnel config set release_auto true`. As soon as a release is complete, the next planned one starts, if you
marked a task of it ready. The agents then build on releases that you did not look at yet. Your `inbox` session tells
you each time that a release started by itself.

You can also push `main` yourself at any time: the next task of an agent starts with your new commits.

**From your phone.** Your `inbox` session can push a complete release to `main` after your click. Turn this on once for
the project, in the terminal of the machine, then start a new `inbox` session:

```sh
happiest-funnel config set release_push true
```

Each click permits one push of exactly the checked commit. You then do without your own check before the push: only an
agent checked the release. Protect `main` at your git host against a forced push. Tags stay with you.

### "I want the agents to stop"

```sh
happiest-funnel pause             # spec, implementer and verifier; or name roles: pause implementer
```

No role gets a new task, and the dispatcher starts no new session. A session that works on a task finishes it.

```sh
happiest-funnel pause --now       # also stop the sessions that run
happiest-funnel pause --show      # the state of each role
happiest-funnel resume            # go on
```

With `--now` the dispatcher stops the running sessions at once. Each task stays with its session. After `resume`
the dispatcher wakes these sessions, and each one continues its task with what it knows. Changes that an agent did
not commit stay in the worktree of the task.

Or tell your `inbox` session: "pause the agents now", "continue".

### "I want to keep a part of my subscription for myself"

Each answer of the model says how much of your subscription is used: of the window of five hours (`5h`) and of the
window of seven days (`7d`). happiest reads this. You can set a budget: at that percent the agents stop, and they
continue when the window starts again.

```sh
happiest-funnel budget            # the usage now, and the budget
happiest-funnel budget 5h 80      # the agents stop at 80 % of the 5-hour window
happiest-funnel budget 7d 90
happiest-funnel budget 5h off
```

Or tell your `inbox` session: "stop the agents at 80 percent of the 5-hour window".

- At the budget the agents stop as with `pause --now`. You get one notification, and your `inbox` session tells you why
  they stopped, when they continue, and later that they work again. Your `inbox` session itself continues to work.
- In the app, a session that happiest stopped in the middle of its work ends with "Provider reported an error". This
  text comes from Happier. Ask your `inbox` session "why did the agent stop?" to see if it was the budget or a pause.
- The budget is a setting of each project. Give the less important project a lower percent: it stops first.
- The usage is known after the first answer of the model since the last start of happiest.
- With an API key instead of a subscription there is no such usage, and the budget does nothing.

### "I want to give a project an amount, and then the next one"

happiest counts the tokens of each model answer for the project, and it gives them a cost: the list prices of the
provider in dollars. With a subscription you do not pay this cost. It is a measure, because an output token is
much more expensive than an input token from the cache.

```sh
happiest-funnel budget            # the tokens and the cost of the project, by role and by model
happiest-funnel budget tasks      # also for each task
happiest-funnel budget cost +5    # the agents can use 5 dollars more, then they stop
happiest-funnel budget cost 50    # or: set the limit of the sum
happiest-funnel budget cost off
```

Or tell your `inbox` session: "give the agents 5 dollars more" or "what did T-0012 cost?".

- At the limit the agents stop as with `pause --now`, and you get one notification. They continue when you give
  the next amount.
- Your own `inbox` session counts for the cost, and it does not stop.
- The count starts when this function is installed, and it has no reset.
- The prices are a table in happiest. For a model that the table does not know, `budget` shows a note and counts
  the highest price. The key `prices` of the configuration adds a price.

### "Many tasks fail at the integration with a conflict"

When some implementers work at the same time, a file that each task changes gives a conflict at each integration:
a changelog, a status list in the README. In one day of use, 17 of 19 conflicts had such a file.

- Give append-only files the union merge in the `.gitattributes` of your project: `CHANGELOG.md merge=union`.
- Or tell your `inbox` session that the status in the README and the roadmap is one task at the end of a phase,
  not a criterion of each task.
- A rule that a verifier enforces (a line length, a format) belongs into the `submit` checks of the project. Then
  the implementer sees it before the review.

### "The list of sessions in the app is too long"

happiest cleans the list by itself.

- Each title starts with the type of the session: `implementer T-0012: add the loader`, `verifier T-0012: …`,
  `spec T-0013: …`, `inbox: …`, `updates: <project>`. A new session of an agent has the title
  `implementer: starting` until it has a task.
  An agent cannot change its title. You can rename each session in the app.
- In the session, the agent says in short sentences what it works on: the task at the start, each new step, a failed
  check, and the result. Sessions that started before this change do not do that.
- Ten minutes after a session of an agent ended, happiest archives it, when no task can come back to it. An
  implementer session stays while its task is in review, because a reject goes back to it.
- An archived session is not deleted: the app shows it in its archive, and your `inbox` session can still read
  it. `happier session unarchive <id>` brings it back.
- Your own sessions are never archived.

```sh
happiest-funnel config set archive_sessions 1h    # later
happiest-funnel config set archive_sessions off   # never
```

### "I want to look at what an agent did"

For example for a retrospective: why did a task come back three times? Tell your `inbox` session: "look at the
session that did T-0012, and tell me where it lost time". The session finds the sessions of the task and reads
them.

```sh
happiest-funnel sessions          # the sessions of the project: role, state, ID, tasks
happiest-funnel sessions T-0012   # only the sessions of one task
```

Your `inbox` session can read the sessions of the agents of its own project, and only read them. It cannot read
the sessions of another project. In the Happier app you can open each session yourself.

### "Tell me when the agents stop"

happiest tells you by itself, you do not have to ask "status?":

| Event | Default | When |
|-------|---------|------|
| `idle` | `both` | No work runs any more: all tasks are done, or the rest waits (for your answer, for one of your tasks, for a paused role) |
| `questions` | `session` | A new question |
| `blocking` | `notify` | A new question that blocks a task |
| `task_done` | `off` | A task is done (`session`: a message to your `updates` session) |
| `release_started` | `session` | Auto mode started the next release |
| `budget` | `both` | The agents stopped because the budget is reached; the `inbox` session also hears when they continue |

`notify` is a notification of Happier on your devices. `session` is a message to your `inbox` session when it is
open and idle; the session then tells you the state. `both` is the two. `idle` comes once, about one minute after
the work stopped.

```sh
happiest-funnel push                     # the events and their modes
happiest-funnel push task_done notify    # off, notify, session, both, or default
happiest-funnel push idle off
```

Or tell your `inbox` session: "also tell me when a task is done".

### "I want to watch the progress, but only sometimes"

Start a second session with the backend **happiest** in the project, and write only `updates`. It becomes your `updates`
session. While the agents work, it tells you each 5 minutes in some lines what is done, what runs and what waits for
you.

- **To stop the reports, stop that session.** Without an `updates` session nobody gets reports, and they use no tokens.
  Your `inbox` session stays quiet. Ask it "what is happening?" at any time.
- To watch again, resume the session, or start a new one.
- A report comes only when the session is idle for this time, and only when something changed. After the work ended you
  get one last report. Each report is a turn of the model and uses a small part of your subscription.
- The session cannot answer questions, make tasks or change settings: use your `inbox` session. Questions, a stop at the
  budget, a started release and "no work runs" also stay there.
- Write `updates` as the first message. A session that already worked as your `inbox` keeps its role. An `updates`
  session cannot become an `inbox` session again.
- Happier has no switch for the notifications of one session: a report can give a "ready" notification on your phone.
  You can switch off these notifications for all sessions in the settings of the app.

Tell your `inbox` session "a report each 30 minutes" or "no progress reports", or use the terminal:

```sh
happiest-funnel config set progress_report 30m   # or off
```

### "I want to change a setting from my phone"

Ask your `inbox` session: "show the settings", "let two implementers work at the same time", "turn auto mode on". It
can change the number of sessions, auto mode, the tasks of each release, the progress report, the archive and the times
of the leases; also the model, the messages, the pause and the budget.

Some settings need the terminal of the machine, because they control what the agents may do: `release_push`, the checks,
the subjects that always block, the permission mode, the credential and the branches. The session gives you the command.

### "I want another model for the agents"

```sh
happiest-funnel model                    # the model of each role
happiest-funnel model all opus           # all roles; or one role: model verifier opus
happiest-funnel model implementer default
```

Or tell your `inbox` session: "use opus for the verifier". A model is `opus`, `sonnet`, `haiku` or a model ID.
`default` gives the choice back to Claude Code. A session uses the new model from its next start; a session that
runs keeps its model. A stronger model for the verifier than for the implementer gives better reviews.

### "Nothing happens"

Check in this order:

1. `happiest-funnel roadmap`: is a release active, and does it have ready tasks? Tasks in draft do not count.
2. `happiest-funnel inbox`: does a question block the tasks? Answer it.
3. `happiest-funnel config get`: is a role paused (`"paused": true`)?
4. A notification "a role stopped": the dispatcher could not start a session two times (often: the Claude token is
   missing or old). It tries again after one hour. Check step 4 and step 7 of this guide.
5. A limit of model requests for the day: the work goes on after 00:00 UTC.
6. The usage limit of your Claude subscription: you get a notification with the time when the limit resets. The
   sessions keep their tasks, and happiest continues them by itself at that time.
7. If all this is fine: tell the admin, who can read the log of the dispatcher.

### "A task comes back again and again"

1. `happiest-funnel show T-0012`: the findings of the verifier, or "integration failed: conflict in …".
2. Each round gives the task back to the session that did it, with its worktree and its commits; it fixes the
   findings first. A conflict: it rebases its branch onto the target branch and resolves it.
3. If the findings say that the task itself is unclear, change it: `happiest-funnel update T-0012 ...`, or tell your
   `inbox` session. Or cancel it.
4. The worktree of a task stays until its integration; to look at it yourself: `/workspaces/<project>/.w/T-0012`.

### "I want to work on my laptop at the same time"

- Sync the workspace with your laptop (section [Sync a workspace with your
  laptop](#sync-a-workspace-with-your-laptop)): you see the files of the agents in your IDE.
- Do not edit a file that an agent works on. Make your own change on your own branch, or as a task.
- Commits move with git: fetch the `happiest/…` branches on the laptop.

### "I want a second project"

```sh
happiest-workspace new other
happiest-funnel init other
```

Each project has its own queue, releases and configuration. Give `--project other` to the commands, or set
`HAPPIEST_FUNNEL_PROJECT`. Start the `inbox` session of the project in `/workspaces/other`.

### "The agents need more tools"

Put a `.envrc` (for example with a Nix flake) into the repository (section [Project
tools](#project-tools-envrc-and-flakenix)). Each session of the project gets the tools. Tell the agents the checks in
the configuration of the project: `happiest-funnel config get checks`.

## Git

A session has no SSH keys and no token of its own. All git traffic to the hosts that the admin configured (default:
GitHub and GitLab) goes through the happiest proxy of your daemon, which adds your token. The session never sees the
token.

### Set up a token (once for each host)

1. Make a token at the host. Give it only the repositories that the agent may use:
   - **GitHub:** a fine-grained personal access token. Repository access: "Only select repositories". Permissions:
     **Contents: Read and write** (Metadata: Read is added automatically).
   - **GitLab:** a project or group access token, role **Developer**, scopes **read_repository** and
     **write_repository**.
   - **Gitea (if the admin added it):** an access token with repository read and write.
   For read-only use (clone, pull), give read permissions only; a push then fails at the host.
2. Save it as a saved secret in Happier (as in step 4) with the name `HAPPIEST_GIT_TOKEN_<HOST>`, for example
   `HAPPIEST_GIT_TOKEN_GITHUB` or `HAPPIEST_GIT_TOKEN_GITLAB` (the admin tells you the host names). The value is the
   token alone; for Gitea it is `user:token`.
3. Your daemon binds it to the backend **happiest** within five minutes (step 7). If you made the backend yourself,
   add the variable of the same name there, value **Saved secret**.
4. Optional plain variables: `HAPPIEST_GIT_NAME` and `HAPPIEST_GIT_EMAIL`, the author of the commits of the agent.
   Without them the author is `<your name>` and `<your name>@happiest`.
5. Start a **new** session. A running session keeps the variables it started with.

### Use it

- **Clone:** ask the agent, for example "Clone `git@github.com:me/app.git` into this workspace". The normal URL
  works: `https://github.com/…`, `git@github.com:…` and `ssh://git@github.com/…` all go through the proxy.
  Clone in a session, not in the terminal of the machine: the terminal has no token, thus only public repositories
  work there.
  A public repository of a configured host can be cloned and fetched without a token. A private repository and
  each push need the token.
- **Fetch and pull:** all branches and tags, as usual.
- **Another SSH user:** a host whose URLs are `gitea@<host>:…` needs the setting `sshUser` of the admin. Without it, use
  the HTTPS URL.
- **Push:** only to branches that start with `happiest/`, for example `happiest/fix-login`. A push to another branch
  or a tag fails with `remote: happiest: push refused for …`. Tell the agent the branch name, or tell it to use a
  `happiest/` branch. To get the work into `main`, open a pull request or merge request in the web interface of the
  host and merge it there.
- **Not available in a session:** pull requests, merge requests, issues and CI. They use the API of the host, not
  git, and the session has no token for the API (`gh` and `glab` do not work).
- **Other hosts** (not in the list of the admin): public repositories can be cloned directly; private repositories
  and pushes do not work.
- **Sync with your laptop:** Syncthing does not copy `.git`. Use git (push to `happiest/…`, fetch on the laptop) to
  move commits.

## Project tools (`.envrc` and `flake.nix`)

A session starts with a small set of tools (git, Nix, direnv, the usual shell tools). The tools of a project come
from the project itself, with the same files as on your laptop: a `.envrc` for [direnv](https://direnv.net), for
example with a Nix flake.

### With a flake

1. In the repository, have a `flake.nix` with a devShell, for example:

   ```nix
   {
     inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
     outputs = { nixpkgs, ... }:
       let pkgs = nixpkgs.legacyPackages.x86_64-linux;
       in {
         devShells.x86_64-linux.default = pkgs.mkShell {
           packages = [ pkgs.go pkgs.golangci-lint ];
         };
       };
   }
   ```

2. Next to it, a `.envrc` with one line: `use flake` (or `use flake .#name` for another devShell). Commit
   `flake.lock` too: the session then gets the same versions as your laptop.
3. Add `.direnv/` to `.gitignore`.
4. Start a session in the repository folder (or a folder below it). The `.envrc` can be in the session folder or
   in a folder above it, up to the workspace.

What happens:

- The session starts at once. The environment loads in the background. The **first** load builds or downloads the
  devShell and can take some minutes. While it loads, each command of the agent shows a line that the environment is
  not ready; the agent can wait or work on without the tools.
- Then each Bash command of the agent has the tools and variables of the devShell.
- Your daemon has **one Nix store** for all your sessions, and it stays. The next session with the same `flake.lock`
  is ready in seconds.
- After a change of `flake.nix`, `flake.lock` or `.envrc`, ask the agent to run `happiest-env-load`. New sessions
  load the new state automatically.
- The agent can also run `nix build`, `nix flake check`, `nix run` and `nix develop -c …` itself.

Limits:

- Packages come from `cache.nixos.org`, or are built on your Nix builder. The `nixConfig` of a flake (extra caches and
  keys) is ignored, thus packages that only a private cache has are built from source (slow).
- Flake inputs from public sources (`github:`, `https://` tarballs) work. Private inputs (a private repository as an
  input) do not work yet: the token of the git proxy is not given to Nix.
- Only `x86_64-linux`.
- Builds run without the sandbox of Nix, but inside the gVisor sandbox of your Nix builder. A build can read all your
  workspaces (not the workspaces of other users).

### Without a flake

A `.envrc` can also use `use devenv`, `use mise`, `dotenv`, or plain `export` lines. A workspace without `.envrc`
gets only the tools of the session.

### Parts that only work on your laptop

In a session, `HAPPIEST=1` is set. Use it to skip parts of `.envrc` that need your laptop, for example a password
manager:

```sh
use flake
if [ -z "${HAPPIEST:-}" ]; then
  export API_KEY=$(pass show my-app/api-key)
fi
```

You do not need `direnv allow` in a session.

If the environment fails, the agent says so, and the session works without it. The log is in
`/tmp/happiest-env/log` of the session: ask the agent to show it.

## Sync a workspace with your laptop

Optional. Your daemon runs [Syncthing](https://syncthing.net). It can keep a workspace and a folder on your laptop
the same, in both directions: you edit in your IDE, the agent sees the change, and the other way around. The files
go directly between the two devices (or through a public Syncthing relay, encrypted); the Happier server does not
see them.

You run the `happiest-sync` commands in the **terminal of the machine** (Happier app: your machine → terminal).

### Once: pair the laptop

1. Install Syncthing on the laptop and open its web interface (usually <http://127.0.0.1:8384>).
2. Get the device ID of your daemon: the portal shows it under **Your daemon**, or run `happiest-sync id`.
3. In Syncthing on the laptop: **Add Remote Device**. Device ID: the ID from step 2. Name: for example
   `happiest`. Save.
4. Get the device ID of the laptop: in Syncthing on the laptop, **Actions** → **Show ID**.
5. In the terminal of the machine:

   ```sh
   happiest-sync pair <device ID of the laptop> --name laptop
   ```

6. After about a minute, `happiest-sync status` shows the laptop with `CONNECTED true`, and Syncthing on the laptop
   shows the device `happiest` as connected.

For a second laptop, do the same with another `--name`.

### For each workspace: share it

1. In the terminal of the machine:

   ```sh
   happiest-sync share <workspace> laptop
   ```

   For example `happiest-sync share first-steps laptop`. You can name more than one device.
2. Syncthing on the laptop shows a message that `happiest` wants to share the folder `ws-<workspace>`. Select
   **Add**, choose a folder path on the laptop (best an empty folder, or a copy of the same files), and save.
3. The first sync starts. Syncthing on the laptop shows "Up to Date" when it is done.

What is synced and what is not:

- All files of the workspace, **except `.git` and `.direnv`**. The git history stays on each side; move commits with
  git (section [Git](#git)). `.direnv` contains links into the Nix store of dc1 and is useless on the laptop.
- `happiest-sync share` writes the file `.stignore` in the workspace with these rules (and writes it again at each
  `share`). Syncthing does not sync `.stignore`. On the laptop, put the same two lines into the `.stignore` of the
  folder too, otherwise Syncthing on the laptop shows these files as "out of sync".
- Both sides can change files. When you and the agent change the **same** file at the same time, Syncthing keeps
  both versions: the other one gets the name `<file>.sync-conflict-<date>-<device>.<ext>`. Do not edit a file that
  the agent works on.
- A delete is synced too: a file that you delete on the laptop is deleted in the workspace.

### Other commands

| Command | What it does |
|---------|--------------|
| `happiest-sync status` | the device ID of the daemon, the paired devices (connected or not), the shared workspaces |
| `happiest-sync unshare <workspace>` | stop the sync of this workspace; the files stay on both sides |
| `happiest-sync unpair laptop` | remove the laptop |

Notes:

- The daemon pod does not take connections from the internet. The two devices find each other through the public
  discovery of Syncthing and connect through a public relay. This is slower than a direct connection, but enough for
  source code. Large files (data sets, builds) are better in git LFS or outside the workspace.
- The pairing stays when the daemon pod restarts (also after `happiest-workspace new`).
- The admin can switch the sync off for all users. Then the portal shows no device ID, and `happiest-sync` fails
  with "the API key of Syncthing: … (is the container sync running?)".

## Later

- **Files:** the Happier app shows the files of a session: browse, edit, upload, download (also a folder as a zip).
- **Workspaces:** `happiest-workspace list` shows them; `happiest-workspace new <name> --size 20Gi` makes a larger
  one (default 10Gi). To move files from one workspace to another, use the terminal of the machine: an agent cannot.
- **Sync with your laptop:** see [Sync a workspace with your laptop](#sync-a-workspace-with-your-laptop).
- **Your skills and CLAUDE.md:** ask the admin to copy them from your `~/.claude`: skills, agents, commands, output
  styles, `CLAUDE.md`; not `settings.json`. New sessions get them.
- **Limits:** the admin can set a limit of model requests for each session or day. When a limit is reached, the
  agent shows a message from happiest, and the work funnel stops its sessions until the limit resets.
- **MCP tools of Happier:** an agent in a session that you start outside a project has the tools of Happier, with
  checks: it can start a new session only with the backend `happiest` and not in a project; it cannot read, send to
  or stop a session of the work funnel; tools that run any action are off. A session of the work funnel (also your
  inbox session) can only change its title. The admin can make the list shorter (`mcpAllowTools`).
- **A new token after one year:** do step 3 again, then change the value of the saved secret (step 4). The next
  session uses it.
- **A new phone:** connect it to the same account (step 2) before you remove the old one.
- **Stop using happiest:** in the Happier app, remove the machine `happiest-next-<your name>` and the saved secret;
  in your Claude account, log out the setup token; tell the admin. There is no automatic removal yet: the admin
  removes your daemon and your data.

## Help

| Problem | What to do |
|---------|-----------|
| Portal: "your account is not in the group happiest-users" | Ask the admin to add you to the group in Keycloak. |
| Portal: "Your daemon is being made" for more than five minutes | Tell the admin. |
| Portal: "There is no happiest daemon for …" | Tell the admin: your daemon could not be made. |
| Portal: "The daemon does not answer" or "Try again in a minute" | Wait one minute and reload. If it stays, tell the admin. |
| The approval link does not work | The link is too old. Reload the portal and use the new link. |
| Error page before the Keycloak login, or "not logged in" after it | A problem of the setup on dc1. Tell the admin. |
| The backend **happiest** does not appear | Wait five minutes after the approval. Then add it yourself (step 7). The admin can read why: `kubectl -n happiest-next-<your name> logs deploy/happier-daemon-<your name> -c daemon \| grep happiest-backend`. |
| The dispatcher starts no session | The release is not active (`happiest-funnel roadmap`), no task is ready, or the backend is not named `happiest`. |
| A session in a project has no tools of the work funnel | The workspace is not a project (`happiest-funnel init`), or the service did not answer at the start of the session: start a new session. |
| An agent says that it cannot build remotely, searches for an SSH key, or thinks that it can push to `main` | The session did not get the text about its sandbox, or the text does not say enough. Ask it: "What does happiest tell you about this sandbox?" The admin can add facts with `sessionNotes` (section [For the admin](#for-the-admin)). |
| git: "no token for …" | Save the token as `HAPPIEST_GIT_TOKEN_<HOST>` (section [Git](#git)), wait five minutes, then start a new session. |
| git: "push refused for refs/heads/main" | The agent may push only to `happiest/…` branches. For a release of the work funnel: [I want to make a release](#i-want-to-make-a-release). |
| git: "Authentication failed" or "403" from the host | The token is expired or has not enough permissions or repositories (section [Git](#git)). Change the value of the saved secret, then start a new session. |
| `nix`: a flake input cannot be fetched | Private inputs do not work yet (section [Project tools](#project-tools-envrc-and-flakenix)). Use a public input, or vendor the code. |
| The agent says: "the environment of .envrc failed" | The log is in `/tmp/happiest-env/log` of the session; fix `.envrc`. |

## For the admin

- **Add a user:** add the user in Keycloak (realm `happiest`, user name = happiest user name) to the group
  `happiest-users`. Nothing else: the provisioner makes the daemon at the first portal login (ADR-0019).
- **Remove a user** (no automatic removal yet; it comes with SCIM, IDEA-0015):
  `nix run ~/temp/happiest#happiest -- remove --namespace-prefix happiest-next --user <user>`, with the kubeconfig
  of dc1, outside an agent sandbox.
- **Look:** `nix run ~/temp/happiest#happiest -- status --namespace-prefix happiest-next --user <user>`.
- **Only when the portal does not work:** `happiest setup --namespace-prefix happiest-next --user <user>` connects a
  daemon from the laptop.
- **Tell the sessions about your instance:** each session gets a text about its sandbox at its start. happiest
  makes it from the configuration: the git hosts, the rule for a push, and where a Nix build runs. Add what only
  you know with `sessionNotes` of the manifest builder (`services.happiest.settings.sessionNotes` in the NixOS
  module), for example: "The build machine is this host; the command check of a project is a remote build
  already." Keep it short: each session reads it.
- Always give `--namespace-prefix happiest-next`; without it, the commands act on the older instance.
- The deploy and the addon: `~/nixos-config`, `modules/nixos/k3s-addons/files/happiest-next.nix`. The design:
  `plans/02-architecture.md` (sections "Users", "Portal", "Delivery", "Provisioning at the first login") and
  `plans/06-work-funnel.md`. More admin commands: the [README](../README.md#use).
