# 06 – Work funnel

Status: **draft** (2026-12-05). The decision is ADR-0016 (Proposed). The user answered questions 38, 39 and 50 to 83
(05). Steps F1 to F6 of 04 are built and tested (VM tests, and Go tests for F5 and F6); F1 to F5 run on dc1
(`happiest-next`). The unverified points are spikes (the section "Unverified assumptions").

The source is the document "Agent work funnel: build spec v1" of the user (2026-12-05), the file
`Agent work funnel build spec v1.md` at the top of this repository. This plan calls it "the funnel
specification". It describes a service on one machine, with nono and a shell loop. This plan puts the same concept
into happiest: the cluster, the session pods, `happiest-proxy` and Happier. The first project is Magrathea (07).

## Problem

One person writes specifications. Some agents implement and verify. Today an agent stops at the end of each turn
and when it has a question. The person must then tell each session to continue.

Facts from Magrathea (07):

- The user answered approximately 28 questions each day. Almost all of them were a part of the planning dialogue.
  On 2026-12-05 the user answered 35 questions in 40 minutes.
- During the 14 commits of the last review round, no agent asked a question.
- Magrathea does not record how long an agent waited for an answer.

Thus a question that does not block is only one part of the gain for Magrathea. The other parts are:

- a queue of tasks that are ready;
- sessions that take the next task without the user;
- a second agent that verifies;
- more than one session at the same time.

## Concept

- A **work item** is an object in the store of the service: a task, a question or a release. ADRs, ideas and plans
  are files of the project (question 51).
- A **question** parks one task. The agent then takes the next task that is ready. The agent does not wait.
- A **role** says what a session does: `spec`, `implementer`, `verifier`, `inbox`. The role `human` is the user.
- Only the service writes the store. Agents and the user talk to the service.
- A task can start only when the service has checked its Definition of Ready.

## The decisions of the funnel specification in happiest

"Settled" and "Provisional" are the status in the funnel specification.

| # | Decision of the funnel specification | Status there | In happiest |
|---|--------------------------------------|--------------|-------------|
| D1 | The service is the only writer of the coordination state | Settled | Kept. The service is `happiest-funnel`, one for each user |
| D2 | The state is in a private git repository of the service | Settled | Kept. A PVC of the user that no session pod mounts. The state has tasks, questions and releases; ADRs and ideas stay in the project (question 51) |
| D3 | Git stores the state but is not the sync channel | Settled | Kept. A session reaches the service only through `happiest-proxy` |
| D4 | Claude Code through its real CLI; other harnesses too | Settled | Changed. Claude Code through `claude-agent-acp`, which starts the real binary (ADR-0018). Other harnesses: later (IDEA-0011, question 56) |
| D5 | A question parks one item; the agent continues | Settled | Kept |
| D6 | MCP over local HTTP, and a CLI for hooks | Provisional | Kept, with another transport: routes of `happiest-proxy` |
| D7 | One Markdown file with YAML frontmatter for each item | Provisional | Kept for the items in the state repository. The registers of Magrathea move into the funnel (question 63) |
| D8 | Publishing squashes the state into `docs/` on a release branch | Provisional | Kept; the branch is `happiest/publish-<tag>` (the push filter); only the state at a release (question 58) |
| D9 | The user answers in a local inbox page, later in Happier | Provisional | Changed. Happier, without a change of Happier: a session with the role `inbox` (question 54) |
| D10 | Go | Settled | Kept (ADR-0010). The service is a part of the Go module of happiest |
| D11 | Each user brings own credentials; sharing only by a grant | Settled | happiest has the first part (ADR-0014). No store in the service (question 59); grants: IDEA-0012 |

The funnel specification wants one ADR for each of D1 to D10. This plan has one ADR (ADR-0016) for the integration,
because ADR-0010 to ADR-0015 hold most of these decisions already.

Parts of the funnel specification that this plan does not take (the user, questions 56, 59 and 60):

- The runners `local` (nono) and `oci` (podman, docker). happiest has one seam for the runtime: the launcher
  (ADR-0009). The service never starts a sandbox.
- OCI images of a user as the environment. The environment of a workspace is its `.envrc` (02, "Environments").
  Images of users can come later (IDEA-0014).
- A credential store in the service. The Happier saved secrets and `happiest-proxy` do this (ADR-0014).
- `funnel run` as a loop that starts a harness process. The dispatcher replaces it: it asks Happier to start a
  session through the launcher (refer to "The dispatcher").
- A project that some users share. One service and one state volume belong to one user (ADR-0014). Each item keeps
  the field `owner` (the user) of the funnel specification, thus a later change stays possible.
- The fallback role for the weekly limit of the subscription (IDEA-0011). At the limit, the work stops.
- "From M3 on, the service manages its own remaining roadmap." The first project is Magrathea. The roadmap of
  happiest stays in 04 until the user decides to manage happiest with the funnel.

## Overview

```
 namespace happiest-<user>
┌──────────────────────────────────────────────────────────────────────────────────────────────┐
│ happier-daemon-<user> pod (runc, trusted)                                                    │
│   daemon:     happier daemon ──▶ happiest-launch (one for each session; it gives the role    │
│               of the session to the proxy)                                                   │
│   dispatcher: happiest-funnel dispatch ──▶ Happier CLI: start a session, send a message      │
│   proxy:      happiest-proxy :7001  /model  /git  /mcp  /funnel/mcp  /funnel/hook            │
│                    │ checks the session token; sets user, session, role, project             │
│                    ▼ Unix socket (sessions)          ▲ Unix socket (trusted local clients)   │
│   funnel:     happiest-funnel ──▶ state repository (PVC happiest-funnel-<user>)              │
│               no workspace, no credential                                                    │
│                    ▲                                                                         │
│ session pod (runsc), role implementer        session pod (runsc), role verifier              │
│   claude: MCP server "funnel", hooks ──▶ :7001/funnel/…      git in /workspaces/<project>    │
└──────────────────────────────────────────────────────────────────────────────────────────────┘
 the user: the Happier app (a session with the role `inbox`, the terminal of the daemon pod)
```

## The service (`happiest-funnel`)

- A Go program (ADR-0010), a new container `funnel` in the daemon pod of the user (the user, question 57).
- It listens on two Unix sockets in `/run/happiest`, not on a TCP port. Thus the route `/mcp/<session>/<port>` of
  the proxy cannot reach it.
  - The socket for sessions: only `happiest-proxy` uses it, for the routes `/funnel/…`.
  - The socket for trusted local clients: the dispatcher, and the command `happiest-funnel` in the terminal of the
    daemon pod. A client there acts as the user.
- Each process of the daemon pod can reach the two sockets. The daemon pod is trusted for the state, as the user
  who has a shell there (ADR-0014). Thus D1 protects the state from the agents, not from the user.
- The proxy checks the session token. It deletes each identity header of the request, and sets the user, the
  session, the role and the project from its registry.
- The state repository is on a new PVC, `happiest-funnel-<user>` (StorageClass `happiest-retain`). Only the
  container `funnel` mounts it. The admission policy `happiest-session-pods` has a list of PVC names; this PVC is
  not on it.
- **The service mounts no workspace and runs no git command on the files of a project** (the user, question 61).
  An agent can write `.git/config` and `.git/hooks` of its workspace. A git command of the service there would run
  the code of an agent outside the sandbox, beside the state. The sessions do the git work; the service records
  commit IDs.
- One state repository for each project. A project is one workspace (ADR-0015) at first.
- The service commits each operation: one commit for each operation, with the session in the commit trailer.
- The service has no credential: no model token, no git token, no Happier credential.
- The core (the store, the state machine, the Definition of Ready) does not use Kubernetes. Thus unit tests run it
  in a temporary directory.
- **The service is the only place of enforcement.** The hooks, the settings and the brief in a session pod help the
  agent. They are not a boundary: an agent can call the routes directly with its session token, and a build can
  change files in the Nix store of the user (question 39).
- **What a session reports, the service cannot check:** a commit ID, the result of a check, the status of an ADR.
  The controls are the verifier, and the check of the user before a push (question 72).

## Configuration

Only the service writes the state repository, also its configuration. The sessions of the agents cannot change it. The
role `inbox` can change a part of it, when the user says so: the model of a role (the tool `set_model`), what happiest
tells the user (`set_push`), the stop of the agents (`pause`), the budget (`budget`), and the keys of the tool
`settings` below.

- **The tool `settings`** (question 114), for the roles `inbox` and `human`. Without a key it shows the settings. With
  a key and a value it changes one key: one commit. The value `default` sets the default again.
  - It changes: `roles.<role>.max_sessions` (1 to 10) and `tasks_per_session` of the agents, `release_auto`,
    `release_templates`, `progress_report`, `archive_sessions`, `finding_severity_first`, `leases.*`.
  - Only the terminal changes all other keys, for example `release_push` (ADR-0020), `checks`, `blocking_subjects`, the
    permission mode, the credential, the backend, the branches, the ID formats. The tool shows the important ones, and a
    refusal has the command for the terminal.
  - The reason: the session reads text of other agents and of the repository. Such a text could mislead it. It must not
    be able to remove a check or to open a push. The keys of the tool can cost usage or start work too early.

- `config/project.yaml` in the state repository of a project. Its keys:
  - the ID formats and the first free numbers;
  - for each role: the model, `tasks_per_session`, `max_sessions`, the permission mode, the credential kind, the ID
    of the backend entry in Happier;
  - the checks of the levels `submit`, `approve` and `integration`;
  - the subjects that make a question blocking (question 62);
  - the integration method (merge or rebase);
  - the template tasks of a release;
  - the directory for the publish step.
- The user writes it in the terminal of the daemon pod: `happiest-funnel init <project>` and `happiest-funnel config
  set <key> <value>`. Each change is one commit.
- **The model of a role** (2026-12-22). `happiest-funnel model` shows the model of each role.
  `happiest-funnel model <role|all> <model|default>` sets it; the tool `set_model` of the roles `inbox` and `human`
  does the same ("use opus for the verifier"). A model is an alias of Claude Code (`opus`, `sonnet`, `haiku`) or a
  model ID. `default` removes the entry: then Claude Code selects the model. The key is `roles.<role>.model`.
  The service gives the model with the role when a session registers. The launcher sets it as `ANTHROPIC_MODEL` in
  the pod. Thus a change applies to each session that starts or resumes after it, not to a pod that runs.
  A session without a role is not changed: the manifest option `sessionEnv` can set `ANTHROPIC_MODEL` for all
  sessions, and the model of a role replaces it.
- **Stop the agents** (2026-12-22). `happiest-funnel pause [--now] [role…]` and `resume [role…]`; the tool `pause`
  of the roles `inbox` and `human` with the mode `on`, `now` or `off`. The keys are `roles.<role>.paused` and
  `roles.<role>.stopped`.
  - `on`: `next_item` gives the role no task, and the dispatcher starts and wakes no session of the role. A running
    session finishes its task.
  - `now`: as `on`, and the dispatcher stops the running sessions of the role (`session stop`). The service does not
    end the lease of a stopped session: each task stays with its session.
  - `off`: the roles run again. The grace time and the idle time of the leases start at this moment, and the
    dispatcher wakes each stopped session that holds a task (the rule for a session whose backend ended). The
    session continues with its context.
  - A stop ends the turn of the agent. Changes that are not committed stay in the worktree of the task.
- **The budget** (2026-12-22). The provider gives no interface for the usage of a subscription. But each model
  answer has the usage of two windows in its headers: `anthropic-ratelimit-unified-5h-utilization` and
  `…-7d-utilization` (a fraction; 1 is the full window), and `…-5h-reset` and `…-7d-reset` (the time when the
  window starts again). happiest-proxy reads them from each answer to `/v1/messages` and tells the service when a
  full percent or a reset time changes (`POST /usage` on the session socket). The service keeps the last usage in
  memory.
  - The configuration has `budget`: a window (`5h`, `7d`) to a percent from 1 to 100. `happiest-funnel budget`
    shows the usage and the budget; `happiest-funnel budget <window> <percent|off>` sets it; the tool `budget` of
    the roles `inbox` and `human` does the same. The default is no budget.
  - When the usage of a window is at its budget or above, the agents of the project stop as with `pause --now`,
    until the reset time of the window. Without a reset time the stop lasts 1 hour after the last answer. The user
    gets one notification and a message in its session (the event `budget`).
  - The session of the user (the role `inbox`) continues: the budget keeps a part of the subscription for the
    user. Its model answers also give the service the new usage.
  - The usage is one value for the user, and the budget is a value of each project. Thus a project with a lower
    budget stops first.
  - After the reset time the dispatcher wakes the sessions. The first model answer gives the new usage.
  - Unverified: the names and the values of the headers come from the program text of Claude Code 2.1, not from an
    answer of the provider in a test. `happiest-funnel budget` shows what the proxy read. An API key has no such
    headers; then no usage is known, and the budget does nothing.
- **The cost of a project** (2026-12-23, question 98). `happiest-proxy` reads the field `usage` of each model answer
  (a JSON answer or a stream) and tells the service the tokens, with the session and the model. It does not change
  the answer.
  - The service counts the tokens for the project of the session: the sum, and the parts of each role, each model
    and each task (the task that the session holds at that time). A session without a project is not counted.
  - The cost is the number of tokens times the list price of the model, in dollars. The table `Prices` in the
    package `funnel` has the prices of 2026-12-23: input, output, a read from the cache, and a write to the cache
    (1.25 times the input for 5 minutes, 2 times for 1 hour). The start of the model ID selects the price. The key
    `prices` of the configuration adds prices and replaces them. A model without a price counts at the highest
    price of the table, and `budget` shows its name. With a subscription the cost is not a bill; it is a measure
    that gives each kind of token its weight.
  - The configuration has `budget_cost`: a limit in dollars for the sum of the project (0: no limit).
    `happiest-funnel budget cost <N>` sets the limit; `budget cost +<N>` gives the next amount: the limit becomes
    N more than the cost now, or N more than the old limit when that is higher. `budget cost off` removes it. The
    tool `budget` does the same (`window` cost, `amount`, `add`).
  - At the limit the agents of the project stop as at the budget of a window. This stop has no end time: the
    agents continue when the user gives the next amount. The user gets one notification (the event `budget`).
  - The sessions of the user (the role `inbox`) count for the cost, and they do not stop.
  - `happiest-funnel budget` shows the count; `budget tasks` also shows each task. The count is the file
    `.tokens/<project>.json` in the state directory. It is not in the state repository, because it changes with
    each model answer. It has no reset.
  - Limits: the count starts at the deploy of this function. The proxy sends the counts through a queue; when the
    service does not run, counts are lost, and the cost is too low. A stream that the session ends early has the
    input tokens and not the full output tokens. The metric `happiest_model_tokens_total` counts all sessions.
- **The sessions of a project** (2026-12-22, question 97). `happiest-funnel sessions [task]` and the tool
  `sessions` of the roles `inbox` and `human` list the sessions with their roles and the tasks that each one held.
  A session of the role `inbox` can then read such a session with the read tools of Happier (02, "MCP").
- Not here: the limits of the model requests. They are the manifest option `modelLimits` (02, "Limits").

## Files of the state (defaults of step F1)

Step F1 set these small technical defaults (2026-12-05):

- **The state directory.** One directory for each project, `<state>/<project>`, a git repository on the branch
  `main`. The default state directory is `/var/lib/happiest-funnel` (environment variable
  `HAPPIEST_FUNNEL_STATE`).
- **The files.** `config/project.yaml`, `tasks/<ID>.md`, `questions/<ID>.md`, `releases/<ID>.md`.
- **An item file** has a frontmatter between two lines `---`, then the body in Markdown. The frontmatter is JSON.
  JSON is also valid YAML: thus D7 stays, and the Go module needs no YAML library (no dependency, ADR-0010).
  `config/project.yaml` is JSON too.
- **IDs.** The key `id_formats` has one format with one `%d` for each item type (default `T-%04d`, `Q-%04d`,
  `R-%04d`); the key `first_numbers` has the first number. A new ID has the highest number in use plus one, and
  not less than the first number. The service deletes no item; thus it never uses a number again.
- **Commits.** One commit for each operation that changes the state. A read, or a heartbeat without a change,
  makes no commit. The subject is `<operation>: <IDs>`. The trailers are `Funnel-Session`, `Funnel-Role` and
  `Funnel-User`. git runs without the system and the global configuration, and without hooks. The end of a lease
  is its own commit `sweep`, with the session `happiest-funnel`.
- **Only in memory:** the registered sessions, the time of the last call of each session, and the answers that a
  session got. After a restart, the service gets the list of the sessions again ("Leases").
- **The release task** has the kind `release`. Only the service makes a task of this kind.
- **The backlog** waits also while a release on its target branch is `complete`. Its work would put the release
  back to `active`.
- **Reviews follow the same rule.** A review or an integration of a task of the backlog also waits while a release
  is active or complete on its target branch.
- **`approve`** refuses a commit that is not the submitted commit. Two commit IDs match when one starts with the
  other and both have a minimum of 7 characters.
- **A blocking `ask`** needs the task in `in_progress`. Thus a session sends a heartbeat after `next_item`, as the
  table "Task states" says.
- **The hold of 15 minutes** applies only to a session that the service knows as registered. After a restart, no
  task is held until the service has the list of the sessions again.
- **Tasks that the service makes** (template tasks, findings) are `ready` at once. A template without acceptance
  criteria gets its title as the criterion. A finding has the role `implementer` and the release of its task; the
  user sees it in the roadmap (question 76).
- **The answer to a proposal** is `accept` or `reject`.
- **The command line** of the user also has `show <id>` and `update <id> <key>=<value>…` (for example
  `update R-0001 state=active`). The terminal has the role `human` and the session ID `terminal`.

## The service in the daemon pod (defaults of step F2)

Step F2 (04) built these parts. The values below are the defaults of the agent.

- **The sockets.** `happiest-funnel serve` listens on `/run/happiest/funnel.sock` (the sessions, through the proxy)
  and on `/run/happiest/funnel-local.sock` (the trusted local clients). Both have the mode 0600.
- **The lock.** The service holds a lock on `<state>/.lock`. The command `happiest-funnel` uses the local socket
  when it exists. Else it works on the state directory directly; then it takes the same lock, and it refuses to
  work while a service runs. Thus only one process writes the state.
- **One table of tools.** The MCP server, the local socket and the command line use one table (`Dispatch`). The
  operations `init`, `config_get`, `config_set` and `sweep` are only for the local socket and the command line. A
  session cannot call them, also through the MCP server. `inbox` and `roadmap` are also MCP tools of the role
  `inbox` (step F5).
- **The MCP server** answers each POST with one JSON body. It offers no stream and keeps no MCP session. A session
  sees in `tools/list` only the tools of its `may` list. The service refuses the call of another tool with a tool
  error (`isError`), so that the agent sees the reason.
- **The identity.** The proxy deletes each header `X-Happiest-*` of a request and sets `X-Happiest-User`,
  `X-Happiest-Session-Id`, `X-Happiest-Role` and `X-Happiest-Project` from its registry. The service refuses a request
  without a session, without a project, or with a role that is not a role of a session (`human` is never a session).
- **The registration.** The launcher sends the project (the workspace), the ticket (if there is one) and the
  credential kind (`subscription`) with the registration. Since questions 80 and 81 the service gives the role (the
  section "One backend entry and the role from the service"). The proxy refuses the kind `api-key` (step F2b). A
  capability probe of Happier gets no role and no session ID.
- **Events of the registry.** The proxy sends each registration and each removal of a session with a session ID to
  the service. It sends the full list at its start, after each failed event, and each 30 s. Thus the service gets
  the list again after a restart of the service or of the proxy.
- **A session without a role.** `/funnel/mcp` answers 403. `/funnel/hook/<event>` answers `{}`: no context, and
  the stop is permitted. The launcher adds the MCP server `funnel` only for a session with a role (the role is in
  the answer of the registration).
- **The briefs.** Each role has a short default brief in the code. A project replaces it with the file
  `config/briefs/<role>.md` in its state repository.
- **A session says what it does** (question 117). The hook SessionStart adds a rule after the brief (`SayRule`), also
  after a brief of the project: two or three sentences about the task directly after `next_item`, one or two before
  each new step, the reason of a failed check, and the result at the end. The first prompt of the dispatcher says it
  too. A session of the user gets a shorter rule (`SayRuleInbox`). A session without a role gets no rule.
- **The title says the type of the session** (question 117). A new session of a worker role gets the title
  `<role>: starting`, then the dispatcher sets `<role> <task ID>: <title of the task>`. The proxy refuses
  `change_title` for a worker role, also when it is on the list `mcpRoleTools`: the session replaced the title of the
  dispatcher. The dispatcher also sets the title of the role `updates`. For the role `inbox` the proxy puts
  `inbox: ` before the title that the session gives itself.
- **The tools of Happier for a role.** The proxy option `--mcp-role-tool` (manifest `mcpRoleTools`, default
  `change_title`) is the list of the tools of Happier for a session with a role. With the default list, a session
  with a role cannot start or control another session. The table of all tools of Happier (02, "MCP"; question 69;
  built 2026-12-06) checks each call: no target with a role, no spawn into a project (question 80).
- **The sweep** of the leases runs each 30 s.

## The dispatcher in the daemon pod (defaults of step F3)

Step F3 (04) built the dispatcher. The values below are the defaults of the agent.

- **The container.** `dispatcher` in the daemon pod runs `happiest-funnel dispatch`. It has the image of the daemon,
  the home volume of Happier and `/run/happiest`; no workspace. The manifest option `funnel.dispatcher.enable` is
  on with the funnel. The VM test `k3s` has no Happier login and switches it off; the VM test `funnel-dispatch`
  tests the dispatcher with a Happier server in the VM.
- **The state, not the events.** The dispatcher reads the state of each project (the local operation
  `dispatch_view`) each time the state changes. It waits on `GET /wait?gen=N` of the local socket; the answer comes
  when the state changed, else after 30 s. Thus a restart of the dispatcher or of the service loses nothing.
- **The view** has, for each worker role: the work (the tasks that a new session can get with `next_item`), the
  sessions of the project (registered or not, the tasks that each one holds, its tool calls), the ready tasks that a
  known session had before, the open blocking questions without a notification, the open questions that no
  session of the user got, the activity of the project and the done tasks (refer to "The inbox"), and the end of
  a daily model limit.
- **The role and the project of a session.** The service gives the role at the bind and keeps it in the state of
  the project (questions 80 and 81, below). The proxy also sends the role and the project with the event
  "registered" and with the full list.
- **The order of a run**, for each project:
  1. A notification for each new blocking question. The service records it in the question (`notified`): a
     restart sends no second notification.
  2. For each session: a pending start or message ends with a call of the session. A session whose backend ended
     gets `happier session stop` at once.
  3. For each worker role: a ready task goes to the session that had it (a message). A session whose backend
     ended and that holds a task gets `stop`, then a message, so that it keeps its task in the grace time. An idle
     registered session gets a message when work is ready. When the work is more than the sessions that can take
     it: first a known session whose backend ended (stop, then a message), then a new session, up to
     `max_sessions`.
- **A message to a session whose backend ended** comes 3 s after its `stop` (spike F0-3).
- **A new session:** `--backend acpBackend:happiest`, `--path /workspaces/<project>`, `--tag
  funnel-<project>-<role>`, `--env HAPPIEST_FUNNEL_TICKET=<value>` (question 80), the permission mode of the role,
  and a prompt that tells the session to call `next_item`.
- **A failed start** is one of three: `session create` fails; a session that the dispatcher started or woke
  registers and goes away without a call of a tool of the funnel; it does not register in 3 minutes. A call of the
  session ends the count of the role. After 2 failed starts in sequence, the dispatcher starts no session of the
  role for one hour, and sends one notification. The pause is in the memory of the dispatcher: a restart of the
  container ends it.
- **The limits of the model requests.** The proxy tells the service about each refusal (`POST /limit` on the
  session socket). A daily limit stops each start, wake and message of all roles until 00:00 UTC; the dispatcher
  sends one notification. A session that reached its own limit gets no more work; the dispatcher stops it when it
  holds no task and the dispatcher started it.
- **The usage limit of the provider** (built 2026-12-22: the sessions stopped at the limit of the subscription and
  did not continue). The limits above are limits of happiest. The provider has its own: it answers 429 to a model
  request.
  - The proxy passes the answer to the session, and it tells the service the reason `limit_upstream`, the session
    and the reset time. The reset time is the header `anthropic-ratelimit-unified-reset` (seconds since 1970), else
    `Retry-After`, else 15 minutes from now. The proxy writes the limit headers of the answer into its log.
  - The service stops each start, wake and message of all roles until the reset time, as for the daily limit. The
    session that was refused is marked (`limit_wait`). Its lease does not end for "no call" before the reset time
    plus the idle time: the session keeps its task while it waits.
  - After the reset time the dispatcher sends each marked session that holds a task one message: continue with
    your task. The turn of such a session ended with the refusal, and no other rule starts a new turn for a
    registered session that holds a task.
  - A model request of the session that passes, or a call of a tool of the funnel, removes the mark. A request that
    passes also ends the stop of the roles: the limit is over, also before the reset time.
  - If the provider refuses the session again, the stop starts again with the new reset time.
  - The dispatcher sends one notification when the reset time is 5 minutes or more away, and not more than one in
    an hour.
  - The header name is the one that Claude Code 2.1 reads for its message "limit reached". Not tested: a real
    refusal of the provider. If the header is not there, the fallback of 15 minutes operates.
- **The end of a session.** A session that the dispatcher started, that reached `tasks_per_session` and that holds
  no task, gets `stop`. This frees its pod. The dispatcher never stops a session of the user that runs.
- **The Happier CLI** runs with a timeout of 2 minutes for each command.

## One backend entry and the role from the service (defaults of questions 80 and 81)

Built on 2026-12-06. The values below are the defaults of the agent.

- **Tickets.** The local operation `ticket` (and the command `happiest-funnel ticket ROLE`) gives a ticket: the role
  (`spec`, `implementer` or `verifier`), the project, 24 random bytes in hex, valid for 5 minutes, used once. Only
  a trusted local client (the role `human`) gets one. The tickets are only in the memory of the service: a ticket
  that a restart loses is a failed start of the dispatcher. The command on the state directory (without the
  service) cannot give a useful ticket.
- **The bind.** `happiest-proxy` asks the service (`POST /sessions/bind` on the session socket: the session ID, the
  project, the ticket) before it answers the launcher. The answer has the role; the proxy keeps it in its registry
  and gives it to the launcher in the answer of the registration. If the service does not answer in 5 s, the session
  has no role.
- **The rules of the bind.**
  - A session that has a role keeps it (a resume, also after a restart of the service). A ticket is then not used.
  - A valid ticket of the same project gives its role.
  - A ticket that is unknown, used, expired or of another project gives no role (not `inbox`).
  - A session in a project without a ticket gets `inbox`.
  - A probe, a session outside a workspace, and a session in a workspace that is not a project get no role.
- **The bound roles** are in `sessions/roles.json` of the state repository of the project (session ID to role), one
  commit "bind" for each new binding.
- **The bind is a part of the registration.** The service marks the session as registered at once. Else the
  dispatcher sees, for a moment, a session with a role that is not registered, and starts a second session (found in
  the VM test `funnel-dispatch`).
- **`HAPPIEST_FUNNEL_ROLE`** is not read any more. The launcher logs a warning when it is set.
- **The backend of the dispatcher** is `happiest` for each role. The key `backend_id` of a role overrides it (only
  for a test or a special entry). The ticket gives the role.
- **The backend entry made by the daemon** (question 81): the program `happiest-ensure-backend` (a script of Node,
  `nix/happier/ensure-backend.mjs`, with the functions of the pinned Happier CLI). The start script of the container
  `daemon` runs it after the Happier login, then each 5 minutes (`HAPPIEST_ENSURE_BACKEND_EVERY`). Only with
  `HAPPIEST_ENSURE_BACKEND=1`, which the manifest sets for an instance with the work funnel: question 81 changed
  question 20 only for this instance.
  - A missing entry `happiest`: it makes it: the title "happiest (Claude Code in a sandbox)", the command
    `/bin/happiest-launch`, no arguments, session resume on, and a binding for each saved secret whose name matches
    `HAPPIEST_[A-Z0-9_]+`.
  - An existing entry: it adds only the bindings of such secrets that are missing. It never changes or removes a
    value.
  - Another backend with the name `happiest`: it changes nothing, and logs it.
  - Without a change, Happier writes nothing (the settings compare equal).
  - On a failure it logs one line and the daemon starts as usual. The portal shows the values for the manual entry.

## Work items

The model of the funnel specification stays: tasks, questions, the leases and the Definition of Ready. ADRs, ideas
and plans are files of the project repository, not items of the state (the user, question 51). A task refers to an
ADR by its ID. A task of the role `spec` changes a plan, an ADR or an idea on its branch, as each other change of
the project. Magrathea shows what else must change (07):

| Change | Reason |
|--------|--------|
| A task has a `kind`: `step`, `finding`, `spike`, `check` | A finding of a review has a severity and a round; the result of a spike is a document |
| The role `human` | Some work is only for the user: a test on a phone, a release, a login |
| A task of the role `human` has a `result` (text) | The project needs a record of the result, for example the table of the phone tests of Magrathea |
| A question can refer to each item, or to no item | Most questions of Magrathea are about a plan, a release or a finding |
| Each item can have `aliases` | An imported entry keeps its old name, for example "question 130" |
| A project sets its ID formats and the first free numbers | Magrathea continues its numbers; a project never uses a number again |
| A task can have a `parent` | A review round makes many findings |
| A task has a `base` and a `target` branch | A fix for a release branch does not start from the newest state (07) |
| A task has a `release` and a `priority`; a release is an item | Refer to "Releases and the roadmap" |
| A task names its checks (`checks`) | Refer to "Checks" |

### Definition of Ready

The service checks it when a task goes from `draft` to `ready`, not at the other transitions to `ready`:

- The task has a minimum of one acceptance criterion.
- The task has a role.
- Each task in `depends_on` is `done`. When this is the only point that does not pass, `mark_ready` queues the task
  (the field `queued`, the state stays `draft`), and the service makes it ready when the last dependency is done.
  The other points are checked at the call and again then, with the ADR statuses of the call. A dependency that is
  cancelled is an error: the task stays in `draft` (the first run with a real model, 2026-12-22: a task waited for
  a "status?" of the user).
- No blocking question of the task is open.
- Each linked ADR has the status `Accepted`. The service reads no workspace. Thus the caller of `mark_ready` reads
  the status on the integration branch and reports it. The verifier checks it later.
- The release of the task exists.

### Task states

| From | To | Trigger | Rule |
|------|----|---------|------|
| draft | ready | `mark_ready`: the user, or a session with the role `spec` or `inbox` | The Definition of Ready passes |
| ready | claimed | `next_item` of a session with the role of the task | Atomic; sets a lease. The answer has the branch, the base and the path of the worktree |
| claimed | in\_progress | The first `heartbeat` of the session for the task | The session made the worktree |
| claimed, in\_progress | blocked | `ask` with `blocking: true` | The lease ends. The answer of the tool has the next task. From `claimed`: the setup command failed, and the session asks before its first heartbeat |
| blocked | ready | The last open blocking question of the task gets an answer | The branch, the worktree and the notes stay |
| in\_progress | review | `submit` with the branch, the commit ID and a summary of the tests | The lease ends |
| review | review, with a review lease | `next_item` of a verifier | Atomic. Not the session that submitted |
| review | approved | `approve` with the commit ID that the verifier checked | Only the session with the review lease; the lease stays |
| review | ready | `reject` with findings | Only the session with the review lease |
| approved | done | `integrated` with the new commit ID on the target branch | The answer has the next task |
| approved | ready | `integration_failed` with the reason (a conflict) | A finding goes to the task. Only for a conflict: for each other failure of the integration the verifier asks a blocking question, and the task stays `approved` |
| claimed, in\_progress | ready | The lease ends | The work on the branch stays |
| review, approved | the same state, without a lease | The review lease ends | Another verifier takes the task |
| ready | done | `complete` with a `result`: the user, for a task of the role `human` | No lease, no branch, no review |
| ready | draft | `update_item` with `state` `draft`: the user holds the task back (question 116) | A queued task is not queued any more. `mark_ready` is the way back |
| blocked, ready | draft | `answer` with `park`: the answer of the user means that the task waits (question 116) | The branch, the worktree and the last session stay |
| draft, ready, blocked | cancelled | `cancel` with a reason: the user | The service withdraws the open questions of the task |

- A task of the kind `check` has the role `verifier` and no review. The verifier ends it with `report_check`: the
  commit ID, passed or failed, and a summary. A failed check makes a new task of the kind `finding`.
- A verifier can ask a blocking question about a task in `review` or `approved`. The review lease ends, and no
  verifier gets the task until the answer. The answer of `next_item` has the body of the task and the answers to its
  questions (a maximum of 5), because the session that continues is often not the session that asked.
- The service makes a task of the kind `finding` when an answer is against the guess of a task that is `done`.

### Which task `next_item` gives

1. A task that the calling session had before, and that is ready again.
2. For a verifier: a task in `approved` without a lease, then a task in `review` without a lease.
3. A ready task of the role, in this order: the order of the releases, then the priority, then the oldest first.

Limits:

- `next_item` gives only tasks of a release that is `active`, and tasks without a release (the backlog).
- While a release is active (not `complete`; question 108), `next_item` gives no task of a later release and no task of
  the backlog with the same target branch (the user, question 71). Thus the commit of a release has only the work of
  this release. Risk: when each task of the active release is parked, the sessions have no work.
- A project can set a severity. `next_item` then gives each finding of this severity or higher before all other
  tasks of the same release.
- A ready task that a registered session had before is kept for this session for 15 minutes.
- A session that reached `tasks_per_session` gets no new task. It gets a ready task that it had before.

### Questions

- A question always has options and a recommendation (the field `guess`). This is the rule of AGENTS.md ("each
  question must stand alone and give a recommendation"); the service now checks it. In the funnel specification
  these fields are optional.
- A blocking question parks its task.
- A question that does not block lets the agent continue with the guess. A task with such an open question can go
  to `review` and to `done`. The verifier sees the open questions of the task.
- An answer that is against the guess: the service flags a task in `review` for the verifier. For a task that is
  `done`, it makes a task of the kind `finding`.
- The agent decides if a question blocks. The service makes a question blocking when it refers to an ADR, a
  requirement, or a subject on the list of the project (the user, question 62).
- `heartbeat` and each hook answer give the session the answers that arrived for its tasks.
- A **proposal** is a question with the options "accept" and "reject" and a change that the service applies when
  the user accepts. A session with the role `spec` uses it for a change of the order of the work (refer to
  "Releases and the roadmap").

### Amendments

`propose_amendment(target, change, rationale)` is for a gap that an agent finds in a specification. The target is
an item, or a file of the project repository (a plan, an ADR). The service stores the proposal as a task of the
role `spec` in the state `draft`, with the target. The inbox shows it with the questions. The user cancels it, or
marks it ready. A metric counts questions and amendments: many questions on one subject show a gap in a
specification.

### Leases

- The identity of a session is its Happier session ID. A registration without a session ID (a capability probe of
  Happier) gets no role and no lease.
- A lease lives while its session is registered at `happiest-proxy`. The proxy tells the service when a session
  registers and when it goes away. The service then starts a grace time (default: 15 minutes).
- The service does not depend on this message. At its start, and when the proxy connects again, the service gets
  the list of the registered sessions. It starts the grace time for each lease whose session is not on the list.
- A session that comes back within the grace time (a resume after a rollout of the daemon pod, with the same
  session ID) keeps its tasks.
- After the grace time the task goes to `ready`. The branch and the worktree stay; the next session continues
  there.
- Each call of a session (an MCP tool, a hook) is a sign of life. One command of an agent can run for a long time
  (a VM test through the build gate). Thus a registered session without a call keeps its lease for a long time
  (default: 2 hours); then the service frees the task and puts a note on it.

## How a session reaches the service

- **One backend entry** (the user, question 80): `happiest`. There are no backend entries for the roles. The
  service gives the role, not the backend entry:
  - **A session that the dispatcher starts** gets the role of a **ticket**. Before the start, the dispatcher asks
    the service for a ticket (the role, the project, a random value, valid for 5 minutes, used once). It starts the
    session with `--env HAPPIEST_FUNNEL_TICKET=<value>`. The launcher sends the ticket with the registration; the
    proxy gives it to the service, and the service binds the role to the Happier session ID. An agent cannot make a
    ticket: only the socket for trusted local clients gives one.
  - **A session that the user starts** in the workspace of a project, without a ticket, gets the role `inbox`: the
    session that talks to the user. The role `inbox` has the tools to make releases and tasks, to mark them ready,
    to answer and to complete tasks of the user. Thus it is also the place where the user writes specifications.
  - **The updates session** (question 119): a new session of the role `inbox` calls the tool `start_updates`, when the
    first message of the user is `updates`. The service then binds the role `updates` to its session ID. The tool
    refuses a session that called another tool before, so that the inbox of the user does not lose its role by a
    mistake. There is no way back. `happiest-proxy` gives the role of the registration (`inbox`) until the session
    registers again; the service replaces it by the bound role for each call, each hook and the list of the tools. Until
    then the session can also use the read tools of Happier of the role `inbox`; they change nothing.
  - A session outside the workspace of a project has no role, as today.
  - The role stays bound to the session ID: a resume keeps it.
- **An agent must not get a role.** A tool of Happier can start a session with environment variables of the caller.
  The proxy removes them (question 69; 02, "MCP"), thus a caller cannot pass a ticket. A session that a tool of
  Happier starts in the workspace of a project must not get the role `inbox`: the proxy refuses a call of Happier
  that starts a session in the workspace of a project (to build with the table of question 69; until then the
  short list of question 38 refuses all such calls).
- The entry `happiest` must not set `HAPPIEST_FUNNEL_TICKET`, else `--env` cannot set it (spike F0-3: a variable of
  the entry wins).
- **The entry is made by the daemon** (the user, question 81). After its Happier login, the daemon makes the entry
  `happiest` in the account settings, if it is not there: the command `/bin/happiest-launch`, session resume on.
  It binds each saved secret whose name begins with `HAPPIEST_` to the variable of the same name (for example the
  secret `HAPPIEST_CLAUDE_TOKEN`). It never removes or changes a value that is there; it only adds missing bindings
  of such secrets. It uses internal functions of the pinned Happier (as the VM test `happier-secrets`); a VM test
  catches a change at an update. If this fails, the daemon logs it and the portal shows the values for the manual
  entry. The manual entry stays possible.
- **Project.** The project of a session is the workspace that contains the directory of the session (ADR-0015).
- A session without a role is a session as today. The funnel does nothing for it.
- **MCP.** For a session with a role, the launcher adds one MCP server to `session/new` and `session/load`:
  `funnel`, HTTP, the URL `http://<daemon pod IP>:7001/funnel/mcp`.
- **The `may` list** of a role says which tools a session can call. The service enforces it. It limits only the
  tools of the funnel. What a session can do with git is the subject of the push filter (02, "Git").

| Role | `may` | Stop hook |
|------|-------|-----------|
| `implementer` | `next_item`, `heartbeat`, `ask`, `propose_amendment`, `submit`, `get_item`, `list_items` | Blocks while it has work |
| `verifier` | `next_item`, `heartbeat`, `ask`, `approve`, `reject`, `integrated`, `integration_failed`, `report_check`, `get_item`, `list_items` | Blocks while it has work |
| `spec` | The tools of `implementer`, and `create_item`, `update_item`, `mark_ready` (a session of the dispatcher, for a task of the role `spec`) | Blocks while it has work |
| `inbox` | `inbox`, `roadmap`, `list_items`, `get_item`, `create_item`, `update_item`, `mark_ready`, `answer`, `complete`, `cancel` (each session that the user starts in a project) | Never blocks: the session talks to the user |
| `updates` | `progress`, `sessions`, `roadmap`, `list_items`, `get_item` (a session of the user that called `start_updates`) | Never blocks |

- `update_item` from a session with the role `spec` changes only a task in `draft`, and a release in `planned`. A
  change of the order of the work from this role is a proposal (refer to "Questions").
- A session with the role `inbox` changes the order of the work directly, as the user in the terminal (question
  73). The service records the session in the commit, as for each operation.
- The funnel specification gives `answer` to no agent: only the user answers. This plan gives it to the role
  `inbox`, because Happier has no inbox (refer to "The inbox"; the user, question 54).
- The MCP tools of Happier are a different subject (02, "MCP"; questions 38 and 69). A session with a role gets
  only a short list of them.

## Hooks: no "please continue"

Facts (read in the source of the adapter 0.112.0 and of Happier 0.2.24 on 2026-12-05; then shown by the spikes
F0-1 and F0-2 in the VM test `claude-hooks`, with the real adapter, the real Claude Code and a fake model; spikes,
`claude-hooks.md`):

- The adapter loads the settings of Claude Code (`user`, `project`, `local`) and starts the real binary. Thus the
  hooks of a settings file run. The adapter drops the hook events: Happier shows nothing of a hook.
- `AskUserQuestion` does not exist in a happiest session. The adapter removes the tool, because a custom ACP
  backend of Happier does not announce the capability for forms. Claude asks in plain text at the end of a turn.
  Thus the hook on `AskUserQuestion` of the funnel specification has no function here.
- The Stop hook gets `stop_hook_active` (false at the first call, true after a block) and `last_assistant_message`,
  also `background_tasks`. A block with a reason continues the turn; the model sees the reason. Claude Code calls a
  Stop hook that always blocks 9 times (8 continuations), then ends the turn.
- A hook that fails (exit code 1, a timeout, output that is not JSON) does not block: the turn ends. **Exit code 2
  blocks**, and stderr goes to the model.
- Hooks in `/etc/claude-code/managed-settings.json` run without other settings. A project or the user cannot stop
  them (`disableAllHooks` and an empty list have no effect).

The design:

| Hook | Effect |
|------|--------|
| SessionStart | Registers the session at the service. Returns the brief of the role and the tasks that the session holds, as `additionalContext` (a maximum of 10,000 characters). Runs again after a compaction |
| Stop | For a worker role: blocks while the session has work. Else the session stops. For the roles `inbox` and `updates`: never blocks; the service records that the session is idle |
| UserPromptSubmit | For the roles `inbox` and `updates`: the service records that a turn runs. No output |

- **A hook never claims a task.** Only `next_item` does. The brief tells a new session to call `next_item`.
- "The session has work" means one of the two:
  - The session holds a task in `claimed`, `in_progress`, or `review` or `approved` with its review lease. The Stop
    hook then says: continue, or `submit`, or `ask`. A parked task (`blocked`) is not held.
  - The session is below `tasks_per_session`, and `next_item` has a task for it. The Stop hook then says: call
    `next_item`.
- The brief of each role says: do not ask in the text; use the tool `ask`.
- The settings are in the session image, at the path of the managed settings of Claude Code
  (`/etc/claude-code/managed-settings.json`) (spike F0-2).
- The hook command is `happiest-funnel-hook <event>` in the session image. It sends the hook JSON to
  `/funnel/hook/<event>` of the proxy with the session token, and prints the answer. The pod gets no new secret.
- A session without a role gets an empty answer: no context, and the stop is permitted.
- If the proxy does not answer, the session stops (fail open). A metric counts the hook calls and the failures.
- **`happiest-funnel-hook` never exits with code 2.** Code 2 blocks the stop (spike F0-1). On each error the program
  writes one line to stderr and exits with code 1.
- **Loop guard.** The service counts the blocks of a session without another call between them. After 3 it lets
  the session stop.
- **Tasks for each session.** A role has the option `tasks_per_session`. The context of a session grows with each
  task. Default: 1 for `verifier`, because a verifier must start without the context of other work. Default: 1 for
  `implementer` also (the user, 2026-12-22: a new context for each task; before, there was no limit, and one session
  did tasks for 4 hours). No limit for `spec`. The dispatcher starts the next session.
  - **Its own task does not count.** A task that comes back (after a reject, or after an answer of the user) goes
    to the session that had it, also when that session is at its limit. Thus a task has one session, with the
    context of the work. The dispatcher stops the session when it holds no task, and wakes it for its task
    (`happier session send` after the stop; Happier loads the session again).
  - A task that comes back waits for its session for the hold time (15 minutes), also when that session is not
    registered. If the wake fails, another session gets the task after that time.
  - A project that existed before this change keeps its value. Set it with
    `happiest-funnel config set roles.implementer.tasks_per_session 1`.
- **Sub-agents** (spike F0-1). The review skills of Magrathea start 5 sub-agents in one turn (07). The adapter keeps
  the Agent tool. A sub-agent runs in the background; the main turn continues at once. The Stop hook fires only for
  the main agent, with the running sub-agents in `background_tasks`; a sub-agent gets `SubagentStop`. A block of the
  main Stop hook does not stop a sub-agent.
- **A wake after the turn.** When a sub-agent ends after the main turn, Claude Code makes one more model request,
  outside a prompt, and the Stop hook fires again. The service treats this Stop as each other Stop. While
  `background_tasks` is not empty, the Stop hook does not block for the reason "call `next_item`": the session
  waits for its sub-agents first.

Defaults of step F4 (the agent, 2026-12-06):

- The managed settings are in `nix/claude-managed.nix`: `SessionStart` without a matcher (start, resume, clear and
  compaction) and `Stop`, each with a timeout of 15 seconds.
- `happiest-funnel-hook` uses `HAPPIEST_PROXY_URL` and `HAPPIEST_SESSION_TOKEN` of the launcher (no new variable).
  It waits 10 seconds for the proxy. It prints only a JSON object: Claude Code adds plain text of `SessionStart` to
  the context. A panic of Go exits with code 2; the program catches it and exits with code 1.
- An instance without the funnel (`funnel.enable` false) has the same session image. Its proxy answers each hook
  with `{}`, without an error in the session.
- An entry of `background_tasks` with the status `completed`, `failed`, `killed`, `stopped` or `cancelled` has
  ended. Each other status counts as running: then the session waits.
- The metric `happiest_funnel_requests_total{route="hook"}` of the proxy counts the hook calls by result
  (`ok`, `no_role`, `refused`, `unavailable`). A hook that cannot reach the proxy is not counted.
- When the proxy does not answer, each start of a session waits 10 seconds for the hook `SessionStart`.

## The dispatcher

The funnel specification has no automatic start in its first version. The user decided (question 55): the first
version in happiest has a dispatcher (step F3 of 04). The dispatcher does the work of `funnel run`, but it starts
sessions through Happier, not harness processes. Spike F0-3 passed in a VM on 2026-12-05 (spikes,
`happier-dispatch.md`); the bullets below use its results.

- A new container `dispatcher` in the daemon pod, with the image of the daemon and the home volume of Happier (the
  Happier CLI and its credential). It runs `happiest-funnel dispatch`. It is trusted code outside the sandboxes.
- It gets events from the service through the socket for trusted local clients: a task is ready for a role, a new
  blocking question, a session went away.
- It uses commands of the Happier CLI 0.2.24: `happier session create --backend acpBackend:<backend ID> --path
  /workspaces/<project> --tag … --env HAPPIEST_FUNNEL_TICKET=<value> --permission-mode yolo --prompt …
  --json`, `happier session stop`, `happier session send`, `happier session wait`, `happier notify -t <title> -p
  <text>`.
- **The backend.** The dispatcher starts each session with the one entry `happiest` (`acpBackend:happiest`); the
  ticket gives the role (question 80).
- **The address of a session** is its session ID from the output of `session create --json`. A tag is only a
  label: Happier permits two sessions with the same tag, and then refuses `send` to the tag.
- **The start rule.** For each role: while the role has more work than sessions that can take it, the dispatcher
  starts a session, up to `max_sessions` of the role (default: 1). A session that reached `tasks_per_session` does
  not count when it holds no task. A session that holds a task counts, also at its limit (2026-12-22; before, a
  role with one task for each session got a new session for each ready task, without a limit).
- **Messages.** It sends a message to a session when a task that this session had is ready again, and after a
  rollout of the daemon pod. A session whose turn ended gets the message at once.
- **A session whose backend ended** (the session pod ended; a rollout). Happier does not notice this: the session
  stays active, and a message does not arrive. Thus the dispatcher acts when the proxy reports that the
  registration went away ("Leases"): it runs `happier session stop <id>` at once, and sends nothing before. A later
  `send` then starts a new backend with `session/load` (the entry needs "Supports session resume"). A message that
  goes to the session before the stop can block the queue of the session.
- **Notifications.** `happier notify` for a new blocking question, and when the dispatcher stops for a role. The
  notification has only a title and a text.
- **The permission mode** (the user, question 70). A session without the user must not wait for a permission
  request. The dispatcher starts a session of a worker role in the mode of Happier that approves each request. The
  boundaries are the sandbox, the proxy and the `may` list. The mode is a setting of each role.
- **The mode `auto`.** In the VM test `claude-hooks`, `auto` refused a tool, because the fake model could not
  answer its check. On dc1 (2026-12-06) the check passes through `happiest-proxy`. The adapter runs each session in
  `auto`, also when Happier shows `default`; the user keeps it (question 82).
- **The credential.** The dispatcher does not check it before a start. The saved secrets of the user come with the
  backend entry at each start of a session, also when the CLI starts it (spike F0-3). After a
  restart of the daemon pod, the first session thus gives the token to the proxy again (02). A launcher without a
  credential ends the session; this is a failed start.
- **Failed starts.** A session that ends without a call of a tool of the funnel is a failed start. After 2 failed
  starts for a role, the dispatcher stops for this role, sends one notification, and waits for the user or for one
  hour. A refusal of the proxy because of a limit of the model requests stops all roles until the limit resets.
- The user starts a session with the backend `happiest` in the workspace of the project; it gets the role `inbox`
  (question 80).
- When no task is ready, a session stops; Happier sends its normal notification.

## The inbox: how the user answers

Happier stays as it is. Happier 0.2.24 has no extension point for a new type of inbox item. The user decided for a
session with the role `inbox` (question 54).

- **A session with the role `inbox`.** The user talks to it in the Happier app, on the phone or the laptop. The
  session lists, in batches: the open questions, the proposals for the order of the work, the proposed amendments,
  and the tasks of the role `human`.
- It records the answers with the tool `answer`; one call can hold a batch of answers. It completes a task of the
  role `human` with `complete` and the result that the user gives. It cancels a task with `cancel`.
- **Built in step F5** (2026-12-06):
  - The tool `inbox` (also for the role `inbox`) gives the open questions with the blocking questions first, then
    by age. `limit` is the size of a batch; `open` counts all open questions, `more` the questions after the batch.
    `titles` has the title of the item of each question, so that a question stands alone.
  - One entry of `answer` is `{id, option, recommended, text}`. `option` (from 1) takes the text of that option, and
    `recommended` takes the guess of the agent; `text` is then a note of the user (the field `note` of the
    question). Else `text` is the answer. Thus the comparison with the guess is exact. For a proposal, option 1 is
    `accept` and option 2 is `reject`.
  - The service records each answer of a batch in its own operation (one commit). A refused answer does not stop
    the others. The result has, for each answer, `ok` or the error, and the effect: the task that is `ready` again,
    the task that is flagged for the verifier, or the new finding.
  - The hook SessionStart of the role `inbox` gives the numbers of the inbox (open questions, blocking questions,
    proposals, amendments, tasks of the user).
  - **One question with buttons** (2026-12-23; before: batches of 5 with numbered options and a typed reply such
    as "1: 2, 2: ok"). The third run showed the fault: Happier tells a session about its options block only before
    the first prompt of a new session. After a compaction only the brief of happiest stayed, and it asked for
    numbers; the user then typed 9 numbers for 8 questions. Now the brief has the rule itself (the constant
    `OptionsRule`), and the hook SessionStart gives the brief again after each compaction:
    - A message that asks for a choice ends with an options block (`<options>`, one `<option>` line for each
      choice, `</options>`). The Happier app shows it as buttons; a click comes back as a user message with the
      label. The user can always type.
    - The session shows one question in a message (`inbox` with `limit` 1, or with `ids`). Each label starts with
      the ID of the question and says the choice in a few words; the recommendation is first. A label is never a
      position number: positions change when a blocking question arrives.
    - "All as recommended" needs a second step: the session shows one line for each open question, and records
      after the user confirms. Thus one click does not accept questions that the user did not see.
    - The tool `inbox` has the filters `ids` and `blocking`, and its answer to the role `inbox` has a `hint` with
      the rule.
    - One question for each message costs one model turn for each answer. The typed form of some answers in one
      message stays valid.
    - The buttons need the setting for response options of the Happier app (on by default).
  - The terminal: `inbox [--limit N]` numbers the options and marks the recommendation with `*`.
    `answer ID TEXT [ID TEXT]…` takes a batch; `#N` is option N, `#` is the recommendation.
  - Measured in the Go tests: 35 answers in one call take less than one second; the answer to the last blocking
    question puts its task to `ready` in the same call. The time of the user to read and decide is not measured: the
    test on dc1 measures it (Accept "35 answers in 40 minutes").
- **New questions come to the session** (built 2026-12-22). The user does not have to ask "what is open?".
  - The service knows when a session of the role `inbox` is idle: its last turn ended (the hook Stop), and no
    prompt (the hook UserPromptSubmit), no tool call and no start came after it. The service keeps this in memory.
    After a restart of the service, a session is idle again when its next turn ends.
  - A question has the flag `pushed`. The view of the dispatcher has the open questions without the flag, blocking
    or not, and `idle_since` of each session.
  - The dispatcher sends one message with `happier session send` to one session: registered, idle for 20 s. Of
    some such sessions, the one whose turn ended last gets it. The dispatcher also waits 20 s after it first saw
    the questions; thus some questions in sequence give one message. Then it sets the flag (the local operation
    `pushed`). Each question is sent once.
  - The message starts with `[happiest]` and names the questions, the blocking questions first. It tells the
    session to say the number in one line, to show the first question (`inbox` with `ids`) with its options block,
    and not to show the older questions again. The brief says that such a message is not from the user, and that
    the session must wait for the answer of the user. (Before 2026-12-23 the message asked for a batch of 5; then
    a new question was cut when 5 older questions were open, and each message showed all open questions again.)
  - The message "no work runs" names the first blocking question and tells the session to show it with its
    options block.
  - Without an idle session the questions wait. The dispatcher starts no session for them. The notification of a
    blocking question does not wait (step F3).
  - `roles.inbox.paused` switches the messages off.
  - Risk: a prompt of the user and the message can cross within the 30 s of a run of the dispatcher. Then Happier
    puts the message after the turn of the user.
- **What happiest tells the user by itself** (built 2026-12-22, after the second run with a real model: the user
  asked "status?" and "are we done?"). The configuration has `push`: an event to its mode. The modes are `off`,
  `notify` (a notification of Happier), `session` (a message to the idle session of the user, as above) and `both`.

  | Event | Default | Modes | When |
  |-------|---------|-------|------|
  | `idle` | `both` | all | No work runs any more: no session holds a task, and no session can start one |
  | `questions` | `session` | `off`, `session` | A new question, blocking or not (above) |
  | `blocking` | `notify` | `off`, `notify` | A new blocking question (step F3) |
  | `task_done` | `off` | all | A task is done (`session`: the role `updates`) |
  | `release_started` | `session` | all | Auto mode (`release_auto`) started a release |
  | `budget` | `both` | `off`, `notify`, `session`, `both` | The usage reached the budget, and the agents stopped ("Configuration") |

  - The user sets a mode with `happiest-funnel push <event> <mode|default>`, or tells the inbox session (the tool
    `set_push`, for the roles `inbox` and `human`). `happiest-funnel push` shows the modes.
  - **idle.** The view of the dispatcher has the activity of the project: the tasks that a session holds, the tasks
    that a session can get, and what waits (the open blocking questions, the ready tasks of the user, the tasks in
    draft, the paused roles with a ready task). The dispatcher tells the user when work ran and then no work ran
    for 1 minute; the time between two tasks is shorter. The text says "All tasks are done", or what waits. It
    comes once for each stop of the work. The message to the session waits for an idle session; new work cancels
    it. The dispatcher keeps this in memory: after its restart it says nothing until work ran again.
  - **task_done.** The dispatcher remembers the done tasks of the last view. The done tasks of its first view are
    known, not new. Some tasks give one message to the session.
  - **release_started** (question 115). The release keeps that the service started it, and after which release. The
    message names both. When the release task of the earlier release still waits for the user, the message says so, with
    a button for the push when `release_push` is on. The state has a mark when the user was told: thus the message comes
    once, also after a restart.
  - **budget** (question 118). The message to the session says why the agents stopped, which tasks wait, and when the
    agents continue, with a button to continue now. After the stop a second message says that they work again. The
    dispatcher keeps in memory what it told: a restart during a stop can repeat the message. While this message explains
    the stop, the message of `idle` waits. The answers of `sessions` and `progress` have `agents_stopped` (the budget, a
    pause with the mode `now`, a limit of the provider), and the log of the dispatcher has the reason of each stop.
  - **The progress report** (questions 115 and 119). The key `progress_report` is a time (default `5m`, minimum `1m`) or
    `off`. The dispatcher sends a message to the idle session of the role `updates`. The session calls the tool
    `progress` and tells the user in some lines what is done, what runs and what waits. All these conditions must be
    true:
    - a session of the role `updates` is registered; without one there is no report, also not in the inbox, and a later
      session hears only what changed after its start;
    - work runs, or ran since the last report (one last report after the end of the work);
    - the session is idle for the full time;
    - a task, a note of an agent, a release or a question changed since the last report;
    - no limit of the provider and no budget stops the agents.
  - The message of `task_done` goes to the session of the role `updates` too. Without one it is dropped. All other
    messages go to the role `inbox`, because the user can have to act on them.
  - The message has no text of an agent: the titles and the notes come as the answer of the tool, thus as data. A report
    is a turn of the model, and it counts for the usage and the cost.
  - With the mode `off` of `questions` or `blocking`, the dispatcher records the questions as told. Thus a later
    change of the mode does not send old questions.
  - Not an event of this table: the notifications "a role stopped" and "the daily limit" (step F3). They are faults,
    and they always come.
- **This session is an agent.** It can record an answer that the user did not give. Today an agent also writes
  the decisions of the user into the questions file; the trust is the same. The service records the session of
  each answer. A permission request of Happier for `answer` is not a control: Happier approves all requests in
  some permission modes, and a session can call the route without the tool.
- **The terminal.** In the terminal of the daemon pod (as `happiest-workspace`), where no session pod can act:

  ```
  happiest-funnel inbox [--limit N]
  happiest-funnel answer <id> "<text>"|#N|# [<id> …]
  happiest-funnel complete <task> "<result>"
  happiest-funnel cancel <task> "<reason>"
  happiest-funnel roadmap
  ```
- **Speed.** The target is the speed of today: 35 answers in 40 minutes (Magrathea, 2026-12-05).
- This plan does not build the HTTP API of the funnel specification for an inbox page. The portal stays read-only
  (ADR-0014). IDEA-0013 keeps the inbox in the app.

## Code: branches, worktrees, integration

The funnel specification has one branch and one worktree for each task, made by the service. It keeps the merge
manual in v1, and asks the user if `approve` merges to `main`. The user decided for an integration branch
(question 53).

- **Branch.** `happiest/<task ID>`, for example `happiest/T-0042`. The push filter of the proxy permits it
  (question 37 does not change). The base is the field `base` of the task; the default is the target branch.
- **Worktree.** The session makes it: `/workspaces/<project>/.w/<task ID>` (a short path; question 83). The
  answer of `next_item` names the path, the branch, the base, and the exact command `setup` (step F6). The command is
  the program `happiest-task` in the session image (internal/gittask). An agent runs it as it is and does not write
  its own git commands for these steps:
  - `happiest-task worktree [--from R] [--commit C] PATH BRANCH BASE`: makes the worktree, or reuses it (the task
    again after `reject` or `integration_failed`: the commits of the branch stay). A missing base branch starts at
    `--from`, the release branch of the release (default `main`). It writes `.w/` into `.git/info/exclude`. For a
    review (`--commit`), the branch must be at the submitted commit and the worktree must be clean.
  - `happiest-task checkout [--from R] PATH COMMIT`: a detached worktree for a `check` task; it prints the commit.
  - `happiest-task integrate [--from R] [--method M] PATH TARGET COMMIT MESSAGE`: the integration (below).
  - `happiest-task remove PATH`: deletes the worktree; the branch stays. It first gives the owner the write
    permission on each directory: the module cache of Go in `.cache` has directories without it, and git cannot
    delete them (the second run with a real model, 2026-12-22). It deletes only a linked worktree, never the main
    checkout.
  The directory `.w` is in `.git/info/exclude` and in the ignore list of Syncthing. No agent writes the files of the
  main checkout of the workspace.
- **Environment.** The session loads the environment once, for its start directory (02, "Environments"). A task in
  a worktree needs the environment of the worktree: the devshell of Magrathea makes links and caches below its
  project root (07, gap 7). Thus, for each task, the session changes into the worktree and runs
  `happiest-env-load` there. Each worktree then has its own caches and GC roots. Spike F0-5 (spikes,
  `worktree-env.md`) passed after a fix of `happiest-env-load` (an earlier load made `env.sh` incomplete). The path
  `.worktrees/<task ID>` made a socket path of a Magrathea test too long (104 bytes): thus the short path `.w`, and
  Magrathea makes its test sockets in a short directory (question 83, step F7). The first load of a new `flake.lock`
  can take more than the 2 minutes of the Bash tool: the briefs tell the session to use a timeout of 600000 ms.
- A session pod mounts its workspace. Thus all sessions of one project see all worktrees and the one `.git`
  directory. The design does not isolate the implementer from the verifier. A session can move each branch. The
  verifier is a check of quality, not a security boundary. The user accepted this (question 52).
- **Commit IDs.** `submit`, `approve` and `integrated` carry a commit ID. The service records them. The published
  record says which commit a verifier approved.
- **Integration.** A task often needs the result of an earlier task. Magrathea has approximately 67 commits each
  day; a person cannot merge each task. Thus, after `approve`, the verifier session puts the approved commit onto
  the target branch, in its own worktree `.w/_integration-<target>` (a `/` of the target becomes `-`), with the
  command `integrate` of the answer. A project sets the method (`integration_method`); for Magrathea: `rebase`, one
  commit for each task (happiest-task makes a squash of the branch onto the target, with the message
  `<task ID>: <title>`); `merge` makes a merge commit. The worktree of the integration is detached; the target branch
  moves only at the end, with a check of its old value. A conflict leaves the target as it was, and the command
  exits with code 3 and names the files. The verifier then runs `cleanup` (the worktree of the task) and calls
  `integrated` with the new commit ID; or, on a conflict, it calls `integration_failed` with that reason and keeps
  the worktree for the implementer, who rebases the branch onto the target. A target that is checked out in another
  worktree (for example `main` in the main checkout of the workspace) moves there with a fast-forward, when that
  checkout has no change that is not committed; else happiest-task refuses, and the target stays (the first run with
  a real model, 2026-12-22: each new workspace has `main` checked out).
- **The target branch** of a task is the target branch of its release; without a release, `happiest/integration`.
- **The way to `main`.** The user puts the target branch onto the release branch of the project as a part of the
  release task (refer to "Releases and the roadmap"; question 68). There is no separate merge task.
- **Push** (question 104). The service pushes nothing. `happiest-task integrate` pushes the target branch to `origin`
  after each integration. A failed push does not undo the integration; the next one pushes again. For the check of a
  release, the answer of `next_item` has the command `push` (`happiest-task push PATH TARGET`): it makes sure that the
  checked commit is on the remote, and prints the remote. `report_check` refuses a passed check without this value
  (`none` for a repository without a remote). A target outside `happiest/` goes to `happiest/<target>` on the remote.
- **Fetch** (question 107). `happiest-task worktree` for new work fetches `origin` first. A missing target branch starts
  at its copy on the remote. New commits of the release branch go into the target branch (a fast-forward or a merge
  commit). On a conflict the target stays, and the status tells the session to merge `origin/<release branch>` in its
  task; the integration of that task then keeps the merge, also with the method `rebase`. A remote that does not answer
  does not stop the work. The local `main` of the workspace does not change.
- **Registers.** A file that many tasks change causes a conflict at almost each integration: a list of findings
  with a mark "done", a questions file, a status section. Thus the state of a finding and the answer to a question
  are state of the service, not a change of a file on a task branch (the user, question 63).

## Checks

A project says which commands prove what (`config/project.yaml`):

| Level | When | Example for Magrathea |
|-------|------|-----------------------|
| `submit` | The implementer, before `submit` | `go test` of the changed packages, the linter, one VM test that the task names |
| `approve` | The verifier | The checks of the task, and the acceptance criteria |
| `integration` | A task of the kind `check`. The service makes it after a number of integrations, once each day, and for a release | The full `check` (51 builds with KVM through the build gate, 02) |

- `submit` needs a summary of the tests that ran (the rule "`Tested: …`" of AGENTS.md, as a mechanism).
- The full check does not run for each task: it costs CPU hours at the build machines (IDEA-0010).
- A verifier runs a `check` task, but not the session that did the last integration. Its result is a report of an
  agent (question 72).

## Decisions of 2026-12-20 (planned, step F10 of 04)

The practice of Magrathea on 2026-12-19 (07) gave five questions. The user decided them. They are not built; the
text of the other sections shows the behaviour that is built.

- **The triggers of the `integration` check** (question 84). A key of the project configuration lists them:
  `count`, `daily`, `release`. The default is `release` only.
- **A failed check in a `check` task** (question 85). The session runs each failed check again, alone, one time.
  If it passes, the result is "passed"; the report names the check, and the service makes a finding "flaky test"
  with a low priority. If it fails again, the result is "failed".
- **Auto mode** (question 86). A key of the project configuration lists the subjects that an agent decides itself.
  Each subject has a rule in a file of the project. The agent records the decision as an answered question with
  the mark "decided by the agent". The inbox lists these questions apart. The user can open one again: this flags
  the task for the verifier, as an answer against a guess.
- **The integration methods** (question 87). `rebase` puts each commit of the branch onto the target, and the
  verifier also examines the message of each commit. `squash` makes one commit `<task ID>: <title>` (the behaviour
  of `happiest-task` until now, which the text called "rebase"). `merge` makes a merge commit. The brief tells the
  implementer to clean the branch before `submit`.
- **The models of a role** (question 88). A role has a list of permitted models. The first is the model of the
  session; a sub-agent can use each model of the list. The limits of the model requests count all of them.

## The third run (2026-12-23)

The third run with a real model had 99 sessions on Hotblack in one day (27 implementer sessions, 68 verifier
sessions, the session of the user). The faults that the sessions show, and the changes:

- **The inbox.** Refer to "The inbox: how the user answers": one question with buttons, and the new text of the
  messages of the dispatcher.
- **A lease ended when the limit of the provider ended.** The first model request that passed set the end time of
  the limit to zero; the next sweep then counted the idle time from the last call before the limit, and ended the
  leases of all waiting sessions. Now the idle time of the waiting sessions starts when the limit ends.
- **A question that the service made blocking** parked the task, and the next questions of the same session for
  this task were refused. Now a session with an open blocking question on a task can ask more questions for it;
  the answer of `ask` says in `note` that the service made the question blocking.
- **A task became ready before its dependency was done.** The Definition of Ready holds a task back (`queued`),
  but an answer to a blocking question, or a reject, made the task `ready` without this check. Now `next_item` does
  not give a ready task whose dependency is not done. Since question 113, the answers show this: `waits_for` has the
  tasks that a ready or queued task waits for (`get_item`, `list_items`, `update_item`, the roadmap).
- **The guess of a question** must be one of its options (the text, or the number). Before, each answer with an
  option counted as an answer against such a guess. An empty option is refused.
- **The commit of `submit`, `integrated` and `report_check`** must be a hash (7 to 64 characters of 0-9 and a-f).
  One submit had the text `$(git rev-parse HEAD)`.
- **Findings.** A submit moves `findings` to `earlier_findings`. Thus `findings` are the findings of the last
  review, and all of them are open. An implementer gets the number of the earlier findings; a verifier gets the
  list.
- **`list_items` gives a session short rows** (ID, title, state, role, release, dependencies, the session, the
  numbers of findings and open questions, the last note); `full` gives the records. The records of 40 tasks were
  more than 90,000 characters. The terminal gets the records as before.
- **The tools `sessions` and `pause` show a wait for the provider:** `model_limit` with the end time, and for each
  session `waits_for_limit` and `last_call`. The session of the user said "the agents are working" while they
  waited for the limit.
- **The briefs of the worker roles:**
  - The implementer brings the branch onto the target directly before `submit`. 35 % of the approved tasks failed
    at the integration with a conflict, and each failure cost one more full round.
  - The verifier tests first that the branch integrates (`git merge-tree`), and rejects at once on a conflict.
  - A review after a failed integration compares with the approved commit (`git range-diff`).
  - A check that takes longer than the 10 minutes of the Bash tool starts one time in the background with a log
    file; some sessions started a check a second time.
  - No cleanup after a reject. `happiest-env-load` is a command of its own.
  - A question is short, stands alone, and is asked only when the session cannot decide (23 of 27 answers were
    the recommendation).

- **A finished session stops after its turn.** The dispatcher stopped a session at once when its task left it,
  in the middle of the last turn; 90 of the 99 sessions end with "Provider reported an error" in the app. Now the
  service records the end of a turn of a worker session (the hook Stop, when it does not block), and the
  dispatcher stops a finished session then. Without a Stop hook it stops 2 minutes after the last call of the
  session (`dispatch --finish-grace`). A session at the limit of model requests stops at once, as before. The
  session holds its place in `max_sessions` until the stop.
- **Titles and the archive.** The list of the app had about 100 sessions with titles such as "Verifier: funnel
  task".
  - While a session of a worker role holds a task, the dispatcher sets its title: the role, the task, the title
    of the task (`happier session set-title`).
  - The dispatcher archives a session of a worker role (`happier session archive`) when its backend ended before
    the time of `archive_sessions` (default `10m`; `off`: never), and no task that is not done can come back to
    it: an implementer session stays while its task is in review. A verifier session goes when it holds no review.
    An archived session can be read, and `happier session unarchive` brings it back.
  - The service records the archived sessions in `sessions/archived.json`. The dispatcher archives 5 sessions in
    one run, and tries a session 3 times. After a restart of the service the end time of a session is not known;
    then the start of the service counts.
  - The sessions of the user (the role `inbox`) are never archived.
- **A session without a role** gets a short fixed text at its start (the hook SessionStart): what happiest and its
  work funnel are, and the two commands that make a project. Such a session read "set up the funnel" as another
  product. The text has no data of a project.

### The decisions of 2026-12-23

The user decided questions 99 to 103 on 2026-12-23.

- **A question that does not block, of a task that is done** (question 99). When a task becomes `done`, the
  service closes its open questions that do not block: the answer is the guess, the question has the mark
  `not_confirmed`. A question without a guess stays open. The tool `inbox` does the same for tasks that were done
  before. The answer of `inbox` has the list `decided_by_the_agent` (the newest 10) and its count. The user can
  answer such a question one time: the recommendation confirms it; another answer makes a finding task in
  `draft`, which the user starts with `mark_ready`. Before, a late answer against the guess made a task in
  `ready` that started at once.
- **The session of the user and the repository** (question 100). The brief of the role `inbox` says: never change
  a branch (no commit on the target, no `git update-ref`, no push). A change that the user dictates becomes a
  task, with the checks and the review. This is a rule of the brief, not a technical limit. Changed on 2026-12-30
  (question 105): the session pushes a branch `happiest/…` that exists, when the user asks.
- **The rule that makes a question blocking** (question 101; it changes the rule of question 62). An ADR or a
  requirement counts only in `refs`, not in the text. The tool `ask` tells the agent to put an ADR into `refs`
  only when an option changes it. A subject of `blocking_subjects` counts in the text and in `refs`, as before.
- **A task that fails the integration again and again** (question 102). No reservation of the target. The next
  run shows if the rebase before `submit` and the test of the integration before the review are sufficient.
- **A fetch without a token** (question 103): 02, "git".

**The fourth run (2026-12-23).** The session of the user did not know its sandbox (the push rule of the proxy,
where a build runs). Each session now gets a text about its sandbox at its start: 02, "What a session knows about
its sandbox".

Not built, a spike with a real model first: a session that waits for its own background command at the Stop hook.

## Releases and the roadmap

The user decided on 2026-12-05 (questions 65 to 68, 71 and 72). The funnel specification has only a field `roadmap`
of a task. That is not sufficient: the service cannot say what is in a release, what is open, and which task comes
first.

- **A release is an item** (the type `release`; a project without versions calls it a milestone). It has a name
  (for example `0.38`), a place in the order of the releases, a target branch, a release branch, and a state.
  - The target branch: where the approved work goes. Default `happiest/integration`; for a patch release, for
    example `happiest/release-0.35`.
  - The release branch: where the user puts the result. Default `main`; for a patch release, for example
    `release-0.35` (07, gap 8).
- A task can have a `release` and a `priority`. A task without a release is in the backlog.
- **The roadmap** stays a plan file of the project, in prose (question 51). A session with the role `spec` makes the
  releases and their tasks from it. A task can name the plan and the section that it implements. The command
  `happiest-funnel roadmap` (and the tool `list_items`) shows each release: the tasks by state, the open blocking
  questions, the tasks of the role `human`.
- **The order of the work** (questions 66 and 73). The user sets the order of the releases and the priority of each
  task: in the terminal, or through a session with the role `inbox`, which changes it directly. A session with the
  role `spec` makes a release in the state `planned` and tasks in the state `draft`, with a release and a priority.
  Each other change of the order from this role is a proposal: the service stores it, the inbox shows it, and the
  answer of the user applies it.

The states of a release:

| State | Meaning | Who |
|-------|---------|-----|
| planned | `next_item` does not give its tasks | A session with the role `spec`, or the user |
| active | `next_item` gives its ready tasks. Only one release for each target branch is active (question 71); a `complete` release does not count (question 108) | The user, or a session with the role `inbox` (a `spec` session proposes it) |
| complete | The Definition of Done passes | The service |
| released | The user completed the release task | The user |
| cancelled | Not wanted (question 110). The roadmap does not show it; `list_items` does | The user, or a session with the role `inbox` |

- **Cancel** (question 110). `cancel` ends a `planned` or `active` release without open tasks. The service refuses it
  with the list of the open tasks. A `ready` check of the release is cancelled with it.
- **The next release** (question 111). It is the first `planned` release on a target branch without an active one that
  has an open task; an empty release is not next. The answer of `complete` for a release task and the message "no work
  runs" name it, and the inbox session shows the button "Activate". With the setting `release_auto` the service
  activates it when a release on the same target is `complete` or `released`. The user starts the first release. A next
  release whose tasks are all in `draft` and not queued is still in planning: it waits, and no later one goes before it.

**Definition of Done** of a release (the service checks it, question 67):

- Each task of the release is `done` or `cancelled`. The release task does not count. The template tasks after the
  tag of the previous release count (question 75).
- No blocking question of the release is open.
- An `integration` check passed on the commit of the last integration onto the target branch. When the last task
  of an active release is `done`, the service makes this `check` task. A later integration onto the target branch
  makes the result invalid.
- A release whose tasks integrated no code (only tasks of the role `human`, or only cancelled tasks) also needs the
  check (question 74). The service makes the `check` task for the head of the target branch. The verifier reports
  the commit that it checked with `report_check`. This commit is then the commit of the release task.
- Each task of the role `human` that the release needs is done (for example a test on a phone).

When it passes, the service makes **the release task**: one task of the role `human` ("release 0.38") with the
commit ID of the check (question 68): the commit of the last integration, or the reported head of the target
branch (question 74). The user puts this commit onto the release branch, makes the tag and the
signature, and pushes. The user completes the task with the result (the tag). The release is then `released`, and
the publish step can run.

- The user can leave the release task open; the release stays `complete`, and the user can activate the next one
  (question 108). Its work goes onto the same target branch; the commit of the complete release does not change. When a
  late task puts the first release back to `active`, both are active: the tasks of the first release come first, and
  its new commit has the work of the second release up to then.
- **From the phone** (ADR-0020, question 109). When the project permits it (`release_push`), the inbox session offers
  the push of the release. The tool `publish` gives a permission for one push of the checked commit to the release
  branch, and the command (`happiest-task publish`). The session then completes the release task.
- A new task, a new blocking question or a new integration puts the release back to `active`. The service then
  cancels the open release task.
- **The check of the user** (question 72). The commit ID and the result of the check are reports of sessions. The
  release task names the commit ID, not only the branch. The user runs the own check before the push; for
  Magrathea, the pre-push hook runs the full check. A false report thus costs one failed run, not a bad release.

**Template tasks of a release.** A project has templates for the tasks that each release needs. For Magrathea: the
change of `VERSION`, the status in the README, the new upgrade test after the tag. The service makes them when a
release becomes active (before the tag) or released (after the tag). A task after the tag belongs to the next
release on the same target branch, and counts for its Definition of Done (question 75). Without a next release, it
goes to the backlog.

A template with `"last": true` makes a task that waits for the other open tasks of its release (question 113), for
example the slides or the README. It also waits for a task that comes into the release later. It does not wait for
another task with `last`, a task of the role `human`, the check, or a task that depends on it. `update_item` can set
`last` on each task. `last` is only possible with `when` `active`.

**Work without a release.** `next_item` gives a task of the backlog only while no release is active on its target
branch. Its commits go to the release branch with the next release. A project without releases uses one milestone
at a time.

**The cadence.** Magrathea made 49 tags in 14 days. Each release needs one action of the user (question 68). A
project can make fewer releases; the funnel does not decide this. If the user must do this too frequently, a
command on the laptop of the user can do the steps of the release task (not planned now).

## Publishing

`happiest-funnel publish --release <tag>` writes the items of a project as files to its standard output. A session
(or the user in the terminal) puts them into a directory of the project repository, on the branch
`happiest/publish-<tag>`, in one commit. The IDs do not change. The export has the release, its tasks and the
answered questions (the ADRs and the ideas are in the project already, question 51). It leaves out the
configuration and each item with `private: true`. The directory is a setting of the project. The export has only
the state at the release, not the history (the user, question 58).

## The model credential

The user decided (question 50, ADR-0018): the credential of a session is a setting, `subscription` or `api-key`.
The default is `subscription` for each session: without a role, with a role, started by the user or by the
dispatcher. The configuration can set `api-key` for a role, and for each of the two ways to start a session.

Reason: no document of Anthropic says that this use of the own subscription is against the rules, but no document
names it (ADR-0018). The setting keeps the other way open.

Today `happiest-proxy` has one model credential for each user. With the default settings no session uses the kind
`api-key`. It is its own step (F2b of 04), not a condition for the first use:

- The credential kind in the entry of a session in the registry of the proxy. The route `/model` selects for each
  session, and sends `x-api-key` for the kind `api-key`.
- A saved secret `HAPPIEST_ANTHROPIC_API_KEY`. The launcher sets the environment of the pod for the kind.
- Who started the session: the service knows it from the ticket (question 80). A session with a ticket is a
  session of the dispatcher.
- To check in step F2b: Claude Code in the pod operates with a placeholder for an API key, as it does with the
  session token.

A role can have its own model (built 2026-12-22; refer to "Configuration"). The launcher sets the model in the
environment of the pod (`ANTHROPIC_MODEL`). The managed settings cannot set it, because they are one file for all
roles.

## Interaction with the other parts of happiest

- **A rollout of the daemon pod** (a new workspace, an update) stops the sessions, the dispatcher and the service.
  The state is in git. A session that resumes within the grace time keeps its tasks ("Leases"). The dispatcher
  sends a message to each session after a rollout.
- **Limits of the model requests.** The defaults of 02, "Limits" are "no limit". The funnel needs values before the
  first run without the user. `perSession` counts all tasks of a session. At a limit, the proxy refuses the request
  and the turn ends; the dispatcher stops (refer to "The dispatcher").
- **The quota.** Some sessions at the same time, the containers `funnel` and `dispatcher` and one more PVC need
  more of the ResourceQuota of the namespace (07, gap 2).
- **The Nix builder.** All sessions of a user share one builder and one store (question 39). More sessions make
  more builds at the same time.
- **Deletion** (02, "Deletion"). `happiest-workspace delete` asks the service first; the service refuses while a
  task of the project is claimed. The service then moves the state repository of the project to a trash directory
  on its PVC for `workspaceTrashDays`; a restore of the workspace restores it. `happiest remove` deletes the PVC
  `happiest-funnel-<user>` too.
- **kagent** (ADR-0009). The service is behind the proxy, as the build gate. New rows of the table "kagent fit"
  (02): the MCP server `funnel` through the proxy; the hooks of Claude Code (the settings and the hook program in
  the sandbox); the worktrees of a workspace.
- **Monitoring.** Metrics of the service through the proxy: items by state, open questions, the age of the oldest
  open blocking question, questions and amendments, releases by state, hook calls, blocks, stops by the loop
  guard, starts and failed starts of the dispatcher.

## Unverified assumptions

Each has a spike in 04 (phase 3), or a check in a step.

| Assumption | Where |
|------------|-------|
| The hooks of a settings file run under the adapter: SessionStart context, Stop block, the limit of 8; sub-agents | F0-1: yes, in a VM |
| Claude Code reads the managed settings path; a project cannot stop the hooks | F0-2: yes, in a VM |
| Which permission mode Happier sets for a custom backend that the user starts; the mode `auto` behind the proxy | dc1, 2026-12-06: the adapter runs `auto`; its check passes the proxy (question 82) |
| A backend entry gives a fixed environment variable to the launcher (the role) | F0-3: yes |
| `happier session create --backend acpBackend:<ID>` with `--env` and `--permission-mode`, `send`, `wait` and `notify` operate; such a session gets the saved secrets and runs without a permission request; `stop`, then `send`, starts a session again whose backend ended | F0-3: yes, in a VM; the push of `notify` is not visible there |
| The same commands operate in the container `dispatcher` on dc1, and the push reaches the phone | Step F3, on dc1 |
| An empty literal value is valid in a backend entry | Step F2 |
| Happier shows a turn that the Stop hook continues in a usable way: the abort, a message of the user during the turn, the files of a worktree | F0-4 |
| One session can change into a worktree and load its environment for each task; `go test` of Magrathea passes there | F0-5, 2026-12-06: yes, after the fix of `happiest-env-load`; one test of Magrathea fails in a worktree (the length of a socket path) |
| Claude Code operates with a placeholder for an API key | Step F2b |

## Risks

- **Work on a wrong guess.** A late answer can make work useless, also work that is the base of later tasks.
- **The limit of the subscription.** All sessions use it by default. Some sessions at the same time use the weekly
  limit faster. At the limit, the work stops, unless a role uses `api-key` (no fallback role).
- **Conflicts** between tasks that run at the same time. The integration shows them early; a field
  `conflicts_with` can come later.
- **The user is the bottleneck at another place:** the inbox, and the release task. Measure both (the metrics).
- **No work.** Only one release is active for a target branch. When each of its tasks is parked, the sessions stop
  until the user answers.
- **A false report.** A session can report a wrong commit ID or a check that did not pass (question 72).
- **No person sees the tool calls** of a session that the dispatcher starts (question 70).
- **Two histories.** Today a decision and its code are in one history. With a state repository they are in two.
- **A new stream of questions.** Today an agent writes a small technical default into a plan, without a question.
  If each default becomes a question that does not block, the inbox gets more items than today.
- **Two sets of rules.** The AGENTS.md of a project and the brief of a role can say different things (07, "Changes
  in the Magrathea repository").
