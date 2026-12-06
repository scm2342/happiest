#import "template.typ": concept-doc, callout, kv, accent, muted, rule-color

#show: concept-doc.with(
  title: "The work funnel in happiest",
  subtitle: "How you use it, how it works, and what each role does · Partly built · 2026-12-06",
)
#show table: set par(justify: false)
#set heading(numbering: "1.1")

// Role colours: the same palette as the diagrams.
#let roles = (
  human: (rgb("#d9772b"), rgb("#fde8d4")),
  spec: (rgb("#6b4fbb"), rgb("#e6e0f5")),
  implementer: (rgb("#1f5f8b"), rgb("#dcebfb")),
  verifier: (rgb("#1f7a4d"), rgb("#dff3e6")),
  inbox: (rgb("#a8861a"), rgb("#fdf3c8")),
  service: (rgb("#33475b"), rgb("#eef1f5")),
)

#let chip(name) = {
  let (fg, bg) = roles.at(name)
  box(
    fill: bg,
    stroke: 0.6pt + fg,
    inset: (x: 5pt, y: 0pt),
    outset: (y: 3pt),
    radius: 7pt,
    text(font: "DejaVu Sans", size: 8pt, weight: "bold", fill: fg, name),
  )
}

#let role-card(name, tagline, body) = {
  let (fg, bg) = roles.at(name)
  block(
    fill: bg,
    stroke: (left: 3pt + fg),
    inset: (x: 11pt, y: 9pt),
    radius: 3pt,
    width: 100%,
    above: 0.9em,
    below: 0.9em,
    breakable: false,
  )[
    #text(font: "DejaVu Sans", size: 11pt, weight: "bold", fill: fg, name)
    #h(0.6em)
    #text(size: 9.5pt, fill: fg, tagline)
    #v(0.2em)
    #set text(size: 9.8pt)
    #body
  ]
}

#let step(n, title, body) = grid(
  columns: (1.9em, 1fr),
  column-gutter: 0.7em,
  row-gutter: 0pt,
  align(top, box(
    fill: accent,
    radius: 50%,
    width: 1.6em,
    height: 1.6em,
    align(center + horizon, text(font: "DejaVu Sans", size: 9pt, weight: "bold", fill: white, str(n))),
  )),
  block(below: 1.0em)[
    #text(font: "DejaVu Sans", size: 10pt, weight: "bold", fill: accent, title) \
    #body
  ],
)

#let fig(path, caption, width: 100%) = figure(
  image(path, width: width),
  caption: caption,
)

#callout(kind: "trap", title: "Status: partly built")[
  This document describes the design of plan 06 and ADR-0016 with your decisions of 2026-12-05 and 2026-12-06
  (questions 38, 39 and 50 to 83). Built, tested and running on dc1 as the second instance `happiest-next`:
  the core store (F1), the service in the cluster (F2), the dispatcher (F3), the hooks (F4) and the inbox with
  batches of answers (F5). Built and tested, not on dc1 yet: a worktree for each task and the integration by the
  verifier (F6). Where a statement depends
  on a step or a spike that is not done, this document says so. Section 9 lists them.
]

= The idea in one page

Today you tell each agent session to continue, and a session that has a question waits for you. The work funnel
changes three things:

- *Work is a queue.* A task is an object in a store. An agent can take a task only when the task is _ready_: it
  has acceptance criteria, its ADRs are accepted, its dependencies are done, and it has no open blocking question.
- *A question parks one task, not the agent.* The agent records the question and takes the next ready task.
- *Sessions have roles.* One session writes specifications, one implements, one verifies. You answer questions
  and do the things that only a person can do.

#fig("work-funnel/user-day.svg", [A day with the funnel. The colours are the roles: #chip("human") #chip("inbox")
  #chip("implementer") #chip("verifier").], width: 78%)

#callout(kind: "key", title: "What you get for Magrathea")[
  The questions of Magrathea are mostly planning dialogue: on 2026-12-05 you answered 35 in 40 minutes, and no
  agent asked one during the last 14 fix commits. So the larger gain is not the parked question. It is the queue
  of ready tasks, sessions that continue without you, a second agent that verifies, and several sessions at once.
]

= The roles

Each session has exactly one role. All sessions use the one Happier backend `happiest`; the service gives the
role, not the backend and not the agent:

- A session that the *dispatcher* starts gets the role of a one-time *ticket* (section 5).
- A session that *you* start in the workspace of a project gets the role #chip("inbox").
- A session outside a project has no role: a normal Claude Code session.

The role stays bound to the session, also after a resume. An agent cannot select or change its role.

#role-card("human", "that is you")[
  - Describe what you want. Answer questions. Decide.
  - Do the tasks that only a person can do: a test on a phone, a signature, a tag, a login. Such a task has a
    _result_ that you type in, for example "passed on Pixel 8, release 0.38".
  - Set the order of the work: which release first, which task has priority.
  - Do the release: merge into `main`, tag, sign, push. No agent and no service pushes to `main`.
]

#role-card("spec", "does the planning tasks of the queue")[
  - Takes tasks of the role `spec` from the queue: a plan to write, an ADR to draft, a spike to document. These
    stay files in the project repository, on a task branch.
  - Can create releases and tasks with acceptance criteria, and mark tasks ready. The service runs the Definition
    of Ready and names each check that failed.
  - Cannot reorder the work. A change of the order of releases or of a priority is a _proposal_ that you accept
    or reject in the inbox. `update_item` changes only a task in draft and a release that is planned.
  - The dispatcher starts it. What you want, you tell your #chip("inbox") session.
  - *Tools:* `create_item`, `update_item`, `mark_ready`, and the worker tools.
]

#role-card("implementer", "does the work")[
  - Takes the next ready task. Runs the command `setup` of the answer: it makes the worktree and the branch
    `happiest/<task ID>` (or reuses them when the task comes back). Loads the environment there, writes the code
    and the tests, and runs the `checks` of the answer.
  - Asks with the tool `ask`, never in the text. Each question has options and a recommendation.
  - Hands the task over with `submit`: the branch, the commit and a summary of the tests that ran.
  - *Tools:* `next_item`, `heartbeat`, `ask`, `propose_amendment`, `submit`, `get_item`, `list_items`.
]

#role-card("verifier", "checks the work of others")[
  - Takes a task in review. Checks the submitted commit against the acceptance criteria and runs the checks.
  - `approve` with the commit that it checked, then runs `integrate` (one commit for each task on the integration
    branch) and `cleanup`, and reports the new commit with `integrated`. Or `reject` with findings; the task is then
    ready again for the implementer that did it. A conflict at the integration: `integration_failed`, and the
    implementer rebases.
  - Runs the full check of a release (never the session that did the last integration) and reports the result.
  - Starts with a fresh context for each task. It cannot approve a task that the same session submitted.
  - It is a check of quality, not a security boundary (section 8).
  - *Tools:* `next_item`, `heartbeat`, `ask`, `approve`, `reject`, `integrated`, `integration_failed`,
    `report_check`, `get_item`, `list_items`.
]

#role-card("inbox", "your counterpart in the Happier app")[
  - Each session that you start in the workspace of a project. Turns what you want into a plan, releases and
    tasks with acceptance criteria, and marks them ready.
  - Changes the order of the work directly when you tell it, as you can in the terminal (question 73).
  - Lists the open questions, the proposals for the order of the work, the proposed amendments and your `human`
    tasks, in batches.
  - Knows at its start how many questions are open. Shows them 5 at a time, blocking first, with numbered options
    and the recommendation marked.
  - Records your answers with the tool `answer`; one call holds the whole batch ("1: 2, 2: ok, 3: …"). A number
    takes that option, "ok" the recommendation. It tells you which tasks are ready again. Completes one of your
    tasks with the result you give, or cancels a task for you.
  - Never takes a task, and never continues on its own: it talks to you.
  - *Tools:* `inbox`, `roadmap`, `list_items`, `get_item`, `create_item`, `update_item`, `mark_ready`, `answer`,
    `complete`, `cancel`.
]

#role-card("service", "happiest-funnel and the dispatcher: programs, not agents")[
  - *`happiest-funnel`* is the only writer of the coordination state: tasks, questions, leases. It enforces what
    each role may do. It never touches your code.
  - *The dispatcher* starts a session when a role has more work than sessions (up to a limit for each role),
    sends a message to a stopped session when its task is ready again, and sends you a push notification for a
    blocking question. After two failed starts for a role it stops that role for one hour and tells you.
  - `happiest-funnel pause` stops the worker roles: no new task, no new session. `resume` starts them again.
]

#table(
  columns: (auto, 1fr, 1fr, 1fr),
  align: (left, left, left, left),
  [Role], [Works without you], [Model credential (default)], [Who starts it],
  [#chip("spec")], [Yes, while tasks are ready], [Subscription], [The dispatcher],
  [#chip("implementer")], [Yes], [Subscription], [The dispatcher],
  [#chip("verifier")], [Yes, one task for each session], [Subscription], [The dispatcher],
  [#chip("inbox")], [No], [Subscription], [You: each session in a project],
)

= How you use it

== Set up once

#step(1, "Log in to the portal")[
  Open the portal (during the transition: `/happiest-next` on dc1) and log in with Keycloak. If you are in the group
  `happiest-users`, the first login makes your namespace and your daemon: no deployment, no admin (ADR-0019).
  Approve the daemon in the Happier app with the link of the portal. The machine is `happiest-next-<your name>`.
]
#step(2, "Save the credentials")[
  Save your Claude setup token as the Happier saved secret `HAPPIEST_CLAUDE_TOKEN`, and a git token as
  `HAPPIEST_GIT_TOKEN_<HOST>`. You make no backend: the daemon makes the one backend entry `happiest`
  (`/bin/happiest-launch`, session resume on) and binds each saved secret whose name begins with `HAPPIEST_`,
  within five minutes (questions 80 and 81). It never changes or removes a value that is there. If this fails
  after an update of Happier, the portal shows the values for a manual entry. By default every session uses your
  subscription, also the sessions that the dispatcher starts (ADR-0018). An Anthropic API key for a role is a
  setting of a later step (F2b).
]
#step(3, "Prepare the project")[
  The project is one workspace, for example `magrathea` (`happiest-workspace new magrathea`, then
  `happiest-funnel init magrathea` in the terminal of your machine). Its configuration lives in the state
  repository and you write it with `happiest-funnel config set`: the roles with their session limits, tasks for
  each session and permission mode, the ID formats, the checks for `submit`, `approve` and `integration`, the
  subjects that always block, and the template tasks of a release. The limit of model requests is not here: it is
  the option `modelLimits` of the deployment.
]

== The daily loop

#step(1, "Say what you want")[
  Start a session with the backend `happiest` in `/workspaces/<project>`: it is your #chip("inbox") session.
  Describe the feature. It writes the plan, makes a release and tasks, and asks its design questions. Then make
  the release active: tell the session, or run `happiest-funnel update R-0001 state=active`.
]
#step(2, "Answer in the inbox")[
  Open (or continue) your #chip("inbox") session. Ask "what is open?". It shows 5 questions at a time, blocking
  first, with numbered options and the recommendation of the agent. Answer the batch short: "1: 2, 2: ok, 3: expire
  lazily", or "all ok". The session records the batch in one call and tells you which tasks are ready again.
  From a terminal of the daemon pod you can do the same without an agent (`#N` is option N, `#` the
  recommendation):

  ```
  happiest-funnel inbox --limit 5
  happiest-funnel answer Q-0013 "Expire lazily on next_item" Q-0014 '#2' Q-0015 '#'
  happiest-funnel complete T-0051 "passed on Pixel 8, release 0.38"
  happiest-funnel roadmap
  ```
]
#step(3, "Let it run")[
  When a task is ready, the dispatcher starts an implementer. When a task is submitted, it starts a verifier. You
  see each session in the Happier app, as today, and you can read or stop any of them. You do not type
  "continue": the hooks of step F4 keep a session at work at the end of a turn; a session that stopped gets a
  message from the dispatcher when it has work again. These sessions run without permission prompts: nobody is
  asked, and the sandbox, the proxy and the role's tool list are the boundaries. To stop the work for a time: `happiest-funnel pause`; a session
  finishes the task that it holds. `happiest-funnel resume` goes on.
]
#step(4, "React to notifications")[
  Your phone tells you about two things: a new *blocking* question, and a session that stopped because nothing is
  ready for it. A question that does not block waits in the inbox; the agent continues on its recommendation.
]
#step(5, "Release")[
  Approved work collects on `happiest/integration`. A full check runs there as its own task. When a release is
  complete, the service gives you one task: merge, tag, sign and push the commit that it names (section 4).
]

#callout(kind: "note", title: "What a question looks like")[
  Every question has options and a recommendation; the service refuses a question without them. The agent decides
  whether the question blocks its task. The service overrules it and makes the question blocking when it refers
  to an ADR, a requirement, or a subject on the list of the project. If your later answer differs from the
  recommendation that the agent worked on, the verifier is told; if the task is done already, the service creates
  a finding.
]

= Releases and the roadmap

The roadmap stays what it is today: a plan file in the project, in prose. What is new is that a *release is an
item* of the funnel, so the service knows what belongs to it, what is still open, and what comes first.

#table(
  columns: (auto, 1fr),
  [Thing], [How it works],
  [A release], [An item with a name (for example `0.38`), a place in the order of the releases, a target branch and
    a state. A project without versions calls it a milestone.],
  [A task], [Names its release and has a priority. A task without a release is backlog.],
  [The order of the work], [*You* set it: the order of the releases and the priorities, in the terminal or by an
    answer in the inbox. A #chip("spec") session can only propose a change. An agent then gets the ready task of
    the active release, by priority, then the oldest.],
  [One active release], [For each target branch only one release is active. While it is, agents get no task of a
    later release or of the backlog for that branch, so the commit you release holds only that release's work.],
  [The overview], [`happiest-funnel roadmap` shows each release: its tasks by state, the open blocking questions and
    your own pending tasks.],
  [Release chores], [Templates of the project. For Magrathea: the change of `VERSION`, the status in the README,
    the new upgrade test after the tag. The service creates them at the right moment.],
)

#fig("work-funnel/release.svg", [The life of a release.], width: 80%)

The service decides when a release is *complete*. Its Definition of Done:

- every task of the release is done or cancelled;
- no blocking question of the release is open;
- a full check passed on the commit of the last integration (a verifier runs it and reports the result);
- your own required tasks are done, for example a test on a phone.

Then you get *one* task for the release, with the commit ID: put that commit onto `main`, tag, sign, push, and
enter the tag as the result. You can leave the task open if you want to wait. A fix for an older release has its
own target branch such as `happiest/release-0.35`; you move it to `release-0.35` instead of merging into `main`.

#callout(kind: "trap", title: "Run your own check before you push")[
  The service reads no code. The commit ID and "the full check passed" are reports from agent sessions. Your own
  check before the push is the real control; for Magrathea the pre-push hook already runs the full check. A false
  report then costs you one failed run, not a bad release.
]

#callout(kind: "note", title: "The cadence is yours")[
  Every release needs you once. Magrathea cut 49 tags in 14 days; at that pace you are needed three or four times
  a day. The funnel does not decide how often a project releases. A laptop command that does the steps of a
  complete release is a later option, not planned now. Note also: when every remaining task of the active
  release is parked on your answers, the agents have no work.
]

= How it works

#fig("work-funnel/architecture.svg", [The parts. Everything that holds a secret or the state is in the trusted
  daemon pod. A session pod has neither.])

== The path of a request

A session pod has one way out for coordination: `happiest-proxy`. The proxy checks the session token, deletes any
identity header that the session sent, and sets the user, the session, the role and the project from its own
registry. Only then does the request reach `happiest-funnel`, over a Unix socket.

The role is fixed when the session registers. The dispatcher asks the service for a ticket (the role, the
project, a random value, valid for 5 minutes, used once) and starts the session with
`--env HAPPIEST_FUNNEL_TICKET=<value>`. The launcher sends the ticket with the registration; the proxy asks the
service, and the service binds the role to the Happier session ID. Only the socket for trusted local clients gives
a ticket, and the proxy removes the environment variables of a Happier tool call, so no agent can make or pass one.
A session in a project without a ticket gets #chip("inbox"); a bad ticket gives no role. Two routes exist:

#kv[`/funnel/mcp`][
  The MCP server `funnel`. The launcher adds it to each session that has a role. These are the tools of section 2.
]
#kv[`/funnel/hook/<event>`][
  The two Claude Code hooks. A small program in the session image, `happiest-funnel-hook`, forwards the hook data
  and prints the answer.
]

== The two hooks (step F4, built; tested in a VM)

#table(
  columns: (auto, 1fr),
  [Hook], [What it does],
  [SessionStart], [Registers the session and returns the brief of its role and the tasks it holds. It runs again
    after a context compaction, so a long session does not forget its role.],
  [Stop], [Runs when a turn ends. If the session holds a task, the hook blocks the stop and says "continue". If
    work is ready for its role, it says "call `next_item`". Otherwise the session stops. For the role `inbox` it
    never blocks. A hook never hands out a task itself; only `next_item` does.],
)

What the spikes F0-1 and F0-2 showed, with the real adapter and the real Claude Code in a VM:

- A block of the Stop hook continues the turn; the model sees the reason. Claude Code permits 8 continuations in a
  row, then it ends the turn anyway.
- *Exit code 2 blocks.* A hook that fails in another way (exit code 1, a timeout, bad output) lets the turn end.
  Thus `happiest-funnel-hook` never exits with code 2: on an error it writes one line and exits with code 1.
- The hooks are in the managed settings of the session image (`/etc/claude-code/managed-settings.json`). A project
  or a user cannot switch them off.
- Sub-agents run in the background. The Stop hook does not send the session to `next_item` while sub-agents still
  run; a sub-agent that ends after the turn wakes the session once more.

Two safety rules: after three blocks in a row without any other call, the service lets the session stop (a
confused agent cannot spin). And if the proxy does not answer within 10 seconds, the session stops. The VM test
`funnel-hooks` shows both Accept lines of F4: one session did two tasks after one prompt that did not mention them,
and a session without a role, or without an answer from the proxy, stopped after one model request.

== The life of a task

#fig("work-funnel/states.svg", [The states of a task. Purple: not ready yet. Yellow: waiting for an agent
  (`review`: for a verifier). Blue: an agent has it. Orange: waiting for your answer. Green: done.], width: 92%)

A task that an agent holds has a _lease_. The lease lives while the session is registered at the proxy. If the
session disappears (a crash, a restart of the daemon pod), the task waits 15 minutes for the same session to
resume; then it is ready again for another session. The branch and the worktree stay, so no work is lost. A
verifier holds a task in review with a lease of the same kind.

== One task from start to finish

#fig("work-funnel/task-flow.svg", [Two tasks, one blocking question, one review.], width: 76%)

== Where the code lives

#table(
  columns: (auto, 1fr),
  [Thing], [Where],
  [The main checkout], [`/workspaces/<project>`. No agent writes its files.],
  [A task], [Branch `happiest/<task ID>`, worktree `/workspaces/<project>/.w/<task ID>`, made by the
    session with the command `setup` (the program `happiest-task`). The session loads the environment (`.envrc`)
    of the worktree for each task. Git ignores `.w`; Syncthing does not sync it.],
  [Approved work], [Branch `happiest/integration`, put there by the verifier in its own worktree. New tasks start
    from it.],
  [A patch release], [A task names its own base and target, for example `happiest/release-0.35`.],
  [Plans, ADRs, ideas], [Files in the project repository, as today.],
  [Tasks, questions, leases], [The state repository of the service: one Markdown file with YAML frontmatter for
    each item, one git commit for each operation. No session pod can mount it.],
)

The proxy lets a session push only branches that start with `happiest/`. That rule is unchanged.

= What changes for Magrathea

- The questions file and the findings list (plan 30) stop at their last number and stay as history. New questions
  and findings are items of the funnel. Old names such as "question 271" or `S-47` still point to the history
  files; new numbers continue after them.
- `AGENTS.md`, the two review skills and `release/README.md` of Magrathea change: they tell agents to write into
  those files and to commit on `main` today.
- The NixOS VM tests need KVM. They go through the build gate to machines outside the cluster. The full `check`
  (51 builds with KVM) runs on the integration branch, not for each task.
- Twelve gaps in happiest are listed in plan 07, for example the environment of a worktree, release branches,
  the review skills that start five sub-agents, and how an APK reaches your phone.
- Not possible for now: the Mac as a builder and test host (planned for release 0.39 of Magrathea).

= What you still decide, and what is automatic

#table(
  columns: (1fr, 1fr),
  [Automatic], [Yours],
  [Which task an agent takes next, within your order], [What gets built, and in which order: releases and priorities],
  [Parking a task on a blocking question], [Limits: sessions for each role; model requests through the deployment],
  [Starting and waking sessions], [Which credential each role uses; pausing the roles],
  [Review of each task by a second agent], [Every answer in the inbox],
  [Integration of approved commits], [Tests on real devices],
  [Deciding that a release is complete; creating its chores], [The release itself: one task with merge, tag, signature, push],
  [IDs, one commit for each operation, the `Tested:` summary], [],
)

= Limits you should know

#block(breakable: false)[#callout(kind: "trap", title: "What is not a security boundary")[
  - *The verifier.* All sessions of a project share one workspace and one `.git`. An implementer can change the
    files of another task and move any branch. You accepted this (question 52). The controls are the full check
    and your merge.
  - *The inbox session.* It is an agent and can record an answer that you did not give. The service records
    which session wrote each answer. This is the same trust as today, where the agent writes your decisions into
    the questions file.
  - *The hooks.* They help the agent; they do not hold it. Only `happiest-funnel` enforces anything.
  - *Reports.* The sessions do the git work and report commit IDs and check results. The service does not read
    your code. Your own check before a push is the control.
  - *Permission prompts.* Sessions that the dispatcher starts approve every tool call themselves. The sessions
    that you start run in the mode `auto` of Claude Code (a check at Anthropic approves or refuses each tool call),
    also when the app shows `default`; you kept it (question 82). No person sees these calls; the sandbox, the
    proxy and the role's tool list hold.
  - *Happier's own tools.* A session with a role gets only a short list of them. For other sessions the proxy
    checks each tool against a table, removes environment variables that a caller supplies, and refuses unknown
    tools, so that no agent can start or steer a role session or give itself a role.
]]

#callout(kind: "note", title: "Cost and rules")[
  - Several sessions at once use the weekly limit of the subscription faster. At the limit, the work of those
    sessions stops; there is no fallback model.
  - A role that you switch to an API key costs money for each request, and does not use the weekly limit.
  - The documents of Anthropic do not say clearly whether a session that works for hours without you is permitted
    on a subscription. No document says it is against the rules either. You decided: the subscription
    for all sessions by default, and an API key as a setting for each role.
  - The model limits of the proxy are off by default. Set them before the first run without you.
]

= What must be true first

#table(
  columns: (auto, 1fr, auto),
  [Spike], [What it shows], [Where],
  [F0-1], [The hooks run under the adapter `claude-agent-acp`; the Stop hook can continue a turn; sub-agents
    work with it. *Passed in a VM.*], [VM test],
  [F0-2], [Claude Code reads the hook settings from the session image; a project cannot stop them. *Passed in a
    VM.*], [VM test],
  [F0-3], [A backend entry carries the role; the dispatcher can start, message and wake sessions with the Happier
    CLI; such a session gets your saved secrets and runs without permission prompts. *Passed in a VM.*], [VM test],
  [F0-4], [The Happier app shows a long, continued turn in a usable way], [dc1, you],
  [F0-5], [One session can switch worktrees and load each environment; `go test` of Magrathea passes. *Passed in
    a VM and on the host, after a fix of `happiest-env-load`.*], [VM test],
)

F0-1, F0-2 and F0-3 passed in VMs on 2026-12-05, F0-5 on 2026-12-06. The build order is: the core store (F1), the
service in the cluster (F2), the dispatcher (F3), the hooks (F4), the inbox (F5), worktrees and the verifier (F6),
Magrathea (F7), publishing (F8). F1 to F5 are built and run on dc1 in `happiest-next`, with the one backend and the
tickets; F6 is built and tested, not on dc1 yet. The
API-key credential is a separate step (F2b) that the first use does not need.

#v(0.6em)
#set par(justify: false)
#text(size: 9pt, fill: muted)[
  Sources in the repository: `plans/06-work-funnel.md`, `plans/07-reference-project-magrathea.md`,
  `plans/04-roadmap.md` (phase 3), `plans/05-open-questions.md` (questions 38, 39, 50 to 82),
  `adr/0016-work-funnel.md`, `adr/0018-the-model-credential-subscription-by-default.md`,
  `adr/0019-users-at-the-first-portal-login.md`, `docs/user-guide.md`.
]
