# 06 – Work funnel

Status: **draft** (2026-12-05). The decision is ADR-0016 (Proposed). The user answered questions 50 to 64 on
2026-12-05 (05).

The source is the document "Agent work funnel: build spec v1" of the user (2026-12-05), the file
`Agent work funnel build spec v1.md` at the top of this repository (not in git yet). This plan calls it "the funnel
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

Thus the gain for Magrathea is not only a question that does not block. It is also a queue of tasks that are
ready, sessions that take the next task without the user, a second agent that verifies, and more than one session
at the same time.

## Concept

- A **work item** is an object in a store: an idea, an ADR, a task or a question.
- A **question** parks one task. The agent then takes the next task that is ready. The agent does not wait.
- A **role** says what a session does: `spec`, `implementer`, `verifier`, `inbox`. The role `human` is the user.
- Only the service writes the store. Agents and the user talk to the service.
- A task can start only when the service has checked its Definition of Ready.

## The decisions of the funnel specification in happiest

"Settled" and "Provisional" are the status in the funnel specification.

| # | Decision of the funnel specification | Status there | In happiest |
|---|--------------------------------------|--------------|-------------|
| D1 | The service is the only writer of the coordination state | Settled | Kept. The service is `happiest-funnel`, one for each user |
| D2 | The state is in a private git repository of the service | Settled | Kept. A PVC of the user that no session pod mounts. The state has tasks and questions; ADRs and ideas stay in the project (question 51) |
| D3 | Git stores the state but is not the sync channel | Settled | Kept. A session reaches the service only through `happiest-proxy` |
| D4 | Claude Code through its real CLI; other harnesses too | Settled | Changed. Claude Code through `claude-agent-acp`, which starts the real binary (ADR-0018). The credential is a setting (question 50). Other harnesses: later (IDEA-0011, question 56) |
| D5 | A question parks one item; the agent continues | Settled | Kept |
| D6 | MCP over local HTTP, and a CLI for hooks | Provisional | Kept, with another transport: routes of `happiest-proxy` |
| D7 | One Markdown file with YAML frontmatter for each item | Provisional | Kept for the items in the state repository. The registers of Magrathea move into the funnel (question 63) |
| D8 | Publishing squashes the state into `docs/` on a release branch | Provisional | Kept; the branch is `happiest/publish-<tag>` (the push filter); only the state at a release (question 58) |
| D9 | The user answers in a local inbox page, later in Happier | Provisional | Changed. Happier from the start, without a change of Happier: a session with the role `inbox` (question 54) |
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
- `funnel run`, the loop that starts one harness process for each task. In happiest only Happier starts a session.
  Refer to "Who starts a session".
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
│   daemon:  happier daemon ──▶ happiest-launch (one for each session; it gives the role       │
│            of the session to the proxy)                                                      │
│   proxy:   happiest-proxy :7001  /model  /git  /mcp  /funnel/mcp  /funnel/hook               │
│                 │ checks the session token; sets user, session, role, project                │
│                 ▼ Unix socket                                                                │
│   funnel:  happiest-funnel ──▶ state repository (PVC happiest-funnel-<user>)                 │
│            no workspace, no credential                                                       │
│                 ▲                                                                            │
│ session pod (runsc), role implementer        session pod (runsc), role verifier              │
│   claude: MCP server "funnel", hooks ──▶ :7001/funnel/…      git in /workspaces/<project>    │
└──────────────────────────────────────────────────────────────────────────────────────────────┘
 the user: the Happier app (a session with the role `inbox`, the terminal of the daemon pod)
```

## The service (`happiest-funnel`)

- A Go program (ADR-0010), a new container `funnel` in the daemon pod of the user (the user, question 57).
- It listens on a Unix socket in `/run/happiest`, not on a TCP port. Thus the route `/mcp/<session>/<port>` of the
  proxy cannot reach it. A session pod reaches it only through the routes `/funnel/…` of `happiest-proxy`.
- The proxy checks the session token. It deletes each identity header of the request, and sets the user, the
  session, the role and the project from its registry.
- The state repository is on a new PVC, `happiest-funnel-<user>` (StorageClass `happiest-retain`). Only the
  container `funnel` mounts it. The admission policy `happiest-session-pods` has a list of PVC names; this PVC is
  not on it.
- **The service mounts no workspace and runs no git command on the files of a project.** An agent can write
  `.git/config` and `.git/hooks` of its workspace. A git command of the service there would run the code of an agent
  outside the sandbox, beside the state. The sessions do the git work; the service records commit IDs (the user,
  question 61).
- One state repository for each project. A project is one workspace (ADR-0015) at first.
- The service commits each operation: one commit for each operation, with the session in the commit trailer.
- The service has no credential: no model token, no git token, no Happier credential.
- The core (the store, the state machine, the Definition of Ready) does not use Kubernetes. Thus unit tests run it
  in a temporary directory.
- The user owns the daemon pod and has a shell there (ADR-0014). Thus D1 protects the state from the agents, not
  from the user.
- **The service is the only place of enforcement.** The hooks, the settings and the brief in a session pod help the
  agent. They are not a boundary: an agent can call the routes directly with its session token, and a build can
  change files in the Nix store of the user (question 39).

## Work items

The model of the funnel specification stays: tasks, questions, the leases and the Definition of Ready. ADRs, ideas
and plans are files of the project repository, not items of the state (the user, question 51). A task refers to an
ADR by its ID. The Definition of Ready needs the status of each linked ADR: the session that calls `mark_ready`
reports it from the integration branch, because the service reads no workspace. The verifier checks it.
Magrathea shows what else must change (07):

| Change | Reason |
|--------|--------|
| A task has a `kind`: `step`, `finding`, `spike`, `check` | A finding of a review has a severity and a round; the result of a spike is a document |
| The role `human` | Some work is only for the user: a test on a phone, a signature, a merge, a login |
| A task of the role `human` has a `result` (text) | The project needs a record of the result, for example the table of the phone tests of Magrathea |
| A question can refer to each item, or to no item | Most questions of Magrathea are about a plan, a release or a finding |
| Each item can have `aliases` | Old names stay valid: "question 271", `S-47`, `F15` are in commit messages and in code |
| A project sets its ID formats and the first free numbers | Magrathea continues its numbers; a project never uses a number again |
| A task can have a `parent` | A review round makes many findings |
| A task has a `base` and a `target` branch | A fix for a release branch does not start from the newest state (07) |
| A task has a `release` and a `priority`; a release is an item | Refer to "Releases and the roadmap" |
| A task names its checks (`checks`) | Refer to "Checks" |

A task of the role `spec` changes a plan, an ADR or an idea on its branch, as each other change of the project.

### Task states

The table of the funnel specification, with the changes of this plan in the last column.

| From | To | Trigger | Rule | Change |
|------|----|---------|------|--------|
| draft | ready | the user, or a session with the role `spec` or `inbox` | The Definition of Ready passes | |
| ready | claimed | `next_item` of a worker | Atomic; sets a lease. The service prefers the session that had the task before | |
| claimed | in\_progress | the first call of the worker for the task | The service gives the branch name and the base; the session makes the worktree | The service does not make the worktree (question 61) |
| in\_progress | blocked | `ask` with `blocking: true` | The answer of the tool has the next task | |
| blocked | ready | the last open blocking question gets an answer | The branch, the worktree and the notes stay | |
| in\_progress | review | `submit` with the branch, the commit ID and a summary of the tests | | |
| review | done | `approve` of a verifier with the commit ID that it checked | Not the session that submitted. Then the integration (question 53) | The commit ID is new |
| review | ready | `reject` of a verifier, with findings | | |
| done | ready | the integration fails (a conflict), or the full check fails | A finding goes to the task | New |
| claimed, in\_progress | ready | the lease ends | The work on the branch stays | Refer to "Leases" |
| ready | done | the user, for a task of the role `human` | With the `result`. No lease, no branch, no review | New |

The service makes tasks of the kind `check` (refer to "Checks"). The service makes a task of the kind `finding`
when an answer is against the guess of a task that is `done`.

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
  requirement, or a subject on a list of the project (the user, question 62).
- `heartbeat` and each hook answer give the session the answers that arrived for its tasks.

### Amendments

`propose_amendment(target, change, rationale)` is for a gap that an agent finds in a specification. The target is
an item, or a file of the project repository (a plan, an ADR). The service stores the proposal as a task of the
role `spec` in the state `draft`, with the target. The inbox shows it with the questions. The user rejects it,
or marks it ready. A metric counts questions and amendments: many questions on one subject show
a gap in a specification.

### Leases

- `next_item` gives a lease. A lease lives while its session is registered at `happiest-proxy`. The proxy tells
  the service when a session goes away; the service then starts a grace time (default: 15 minutes).
- A session that comes back within the grace time (a resume after a rollout of the daemon pod, with the same Happier
  session ID) keeps its tasks.
- After the grace time the task goes to `ready`. The branch and the worktree stay; the next session continues
  there.
- Each call of a session (an MCP tool, a hook) is a sign of life. One command of an agent can run for a long time
  (a VM test through the build gate). Thus a registered session without a call keeps its lease for a long time
  (default: 2 hours); then the service frees the task and puts a note on it.

## How a session reaches the service

- **Role.** It comes from outside the sandbox. Happier gives environment variables to the custom backend. The
  launcher reads `HAPPIEST_FUNNEL_ROLE` and sends the role to the proxy when it registers the session. The user
  makes one backend entry for each role in Happier (for example `happiest-implementer`). To check: spike F0-3.
- **Project.** The workspace of the session directory.
- A session without a role is a session as today. The funnel does nothing for it.
- **MCP.** For a session with a role, the launcher adds one MCP server to `session/new` and `session/load`:
  `funnel`, HTTP, the URL `http://<daemon pod IP>:7001/funnel/mcp`.
- **Tools.** `next_item`, `heartbeat`, `ask`, `propose_amendment`, `submit`, `approve`, `reject`, `get_item`,
  `list_items`, `create_item`, `update_item`, `mark_ready`, `answer`. The answer of `ask` (blocking), `submit`,
  `approve` and `reject` has the next task, as in the funnel specification.
- **The `may` list** of a role says which tools a session can call. The service enforces it. It limits only the
  tools of the funnel. What a session can do with git is the subject of the push filter (02, "Git").
- This route does not use the tool lists of the MCP server of Happier (02, "MCP").
- **The MCP tools of Happier and the roles** (the user, question 38). A session with a role gets only a short list
  of these tools. For each session, the proxy refuses a call that starts a session with the backend of a role, and
  a call that sends a message or an answer to a session with a role. Without this rule, an implementer can start a
  verifier and tell it to approve.

| Role | `may` | Stop hook |
|------|-------|-----------|
| `implementer` | `next_item`, `heartbeat`, `ask`, `propose_amendment`, `submit`, `get_item`, `list_items` | Blocks while work is ready |
| `verifier` | `next_item`, `heartbeat`, `ask`, `approve`, `reject`, `get_item`, `list_items` | Blocks while work is ready |
| `spec` | The tools of `implementer`, and `create_item`, `update_item`, `mark_ready` | Blocks while work is ready |
| `inbox` | `list_items`, `get_item`, `create_item`, `update_item`, `mark_ready`, `answer` | Never blocks: the session talks to the user |

The funnel specification gives `answer` to no agent: only the user answers. This plan gives it to the role `inbox`,
because Happier has no inbox (refer to "The inbox"; the user, question 54).

## Hooks: no "please continue"

Facts (read in the source of the adapter 0.112.0 and of Happier 0.2.24 on 2026-12-05; no hook ran yet):

- The adapter loads the settings of Claude Code (`user`, `project`, `local`) and starts the real binary. Thus the
  hooks of a settings file run. The adapter drops the hook events: Happier shows nothing of a hook.
- `AskUserQuestion` does not exist in a happiest session. The adapter removes the tool, because a custom ACP
  backend of Happier does not announce the capability for forms. Claude asks in plain text at the end of a turn.
  Thus the hook on `AskUserQuestion` of the funnel specification has no function here.
- The Stop hook gets `stop_hook_active` and `last_assistant_message`. Claude Code stops after 8 continuations
  without a tool call.

The design:

| Hook | Effect |
|------|--------|
| SessionStart | Registers the session at the service. Returns the brief of the role and the tasks that the session holds, as `additionalContext` (a maximum of 10,000 characters). Runs again after a compaction |
| Stop | For a worker role: if the session holds a task, or a task is ready for its role, `decision: block`; the reason names the next step. Else the session stops |

- The brief of each role says: do not ask in the text; use the tool `ask`. If a turn ends while the session holds a
  task in progress, the Stop hook says: continue, or `submit`, or `ask`.
- The settings are in the session image, at the path of the managed settings of Claude Code
  (`/etc/claude-code/managed-settings.json`). To check: spike F0-2.
- The hook command is `happiest-funnel-hook <event>` in the session image. It sends the hook JSON to
  `/funnel/hook/<event>` of the proxy with the session token, and prints the answer. The pod gets no new secret.
- A session without a role gets an empty answer: no context, and the stop is permitted.
- If the proxy does not answer, the session stops (fail open). A metric counts the hook calls and the failures.
- **Loop guard.** The service counts the blocks of a session without another call between them. After 3 it lets
  the session stop.
- **Tasks for each session.** A role has the option `tasks_per_session`. The context of a session grows with each
  task. Default: 1 for `verifier`, because a verifier must start without the context of other work; no limit
  for the other roles. The dispatcher starts the next session.
- **Sub-agents.** The review skills of Magrathea start 5 sub-agents in one turn (07). To check in spike F0-1: the
  adapter keeps the Agent tool, and the Stop hook does not block a turn that waits for sub-agents.

## Who starts a session

In the funnel specification, v1 has no automatic start. The user decided (question 55): happiest has a dispatcher
from the start. It is the equivalent of `funnel run` (step F3 of 04).

- A program in the container `daemon`, where the Happier CLI and its credential are. It is trusted code outside
  the sandboxes. A session with a role gets no tool of Happier that starts or controls a session (question 38).
- It uses commands of the Happier CLI 0.2.24 (read in the source, not run): `happier session create --backend …
  --path … --tag … --prompt …`, `happier session send`, `happier session wait`, `happier notify`. To check: spike
  F0-3.
- It starts a session for a role when a task is ready and no session of the role runs. It sends a message to a
  stopped session when its parked task is ready again, and after a rollout of the daemon pod. It runs `happier
  notify` for a new blocking question.
- It has limits: the number of sessions for each role. Without a credential of the configured kind (default: the
  subscription, ADR-0018), it starts no session.
- In a session, the SessionStart hook gives the first task, and the Stop hook gives the next task while tasks are
  ready. When no task is ready, the session stops; Happier sends its normal notification ("ready").
- The user can also start a session in Happier with the backend of a role, in the workspace of the project. Such a
  session uses the same credential setting.

## The inbox: how the user answers

Happier stays as it is. Happier 0.2.24 has no extension point for a new type of inbox item. The user decided for
a session with the role `inbox` (question 54).

- **A session with the role `inbox`.** The user talks to it in the Happier app, on the phone or the laptop. The
  session lists the open questions, the proposed amendments and the tasks of the role `human`, in batches. It
  records the answers with the tool `answer`; one call can hold a batch of answers.
- **This session is an agent.** It can record an answer that the user did not give. Today an agent also writes
  the decisions of the user into the questions file; the trust is the same. The service records the session of
  each answer. A permission request of Happier for `answer` is not a control: Happier approves all requests in
  the permission mode `yolo`, and a session can call the route without the tool.
- **The terminal.** `happiest-funnel inbox` and `happiest-funnel answer <id> "<text>"` in the terminal of the daemon
  pod (as `happiest-workspace`). No session pod can do this.
- **Speed.** The target is the speed of today: 35 answers in 40 minutes (Magrathea, 2026-12-05).
- This plan does not build the HTTP API of the funnel specification for an inbox page. The portal stays read-only
  (ADR-0014). IDEA-0013 keeps the inbox in the app.

## Code: branches, worktrees, integration

The funnel specification has one branch and one worktree for each task, made by the service. It keeps the merge
manual in v1, and asks the user if `approve` merges to `main`. The user decided for an integration branch
(question 53).

- **Branch.** `happiest/<task ID>`, for example `happiest/T-0042`. The push filter of the proxy permits it
  (question 37 does not change). The base is the field `base` of the task; the default is the integration branch.
- **Worktree.** The session makes it: `/workspaces/<project>/.worktrees/<task ID>`. The answer of `next_item`
  names the path, the branch and the base. The directory `.worktrees` is in `.git/info/exclude` and in the ignore
  list of Syncthing. No agent writes the files of the main checkout of the workspace.
- **Environment.** The session loads the environment once, for its start directory (02, "Environments"). A task in
  a worktree needs the environment of the worktree: the devshell of Magrathea makes links and caches below its
  project root (07, gap 7). Thus, for each task, the session changes into the worktree and runs
  `happiest-env-load` there. Each worktree then has its own caches. To check: spike F0-5.
- A session pod mounts its workspace. Thus all sessions of one project see all worktrees and the one `.git`
  directory. The design does not isolate the implementer from the verifier. A session can move each branch. The
  verifier is a check of quality, not a security boundary. The user accepted this (question 52).
- **Commit IDs.** `submit` and `approve` carry a commit ID. The service records them. The published record says
  which commit a verifier approved.
- **Integration.** A task often needs the result of an earlier task. Magrathea has approximately 67 commits each
  day; a person cannot merge each task. Thus, after `approve`, the verifier session puts the approved commit onto
  the target branch of the task (default `happiest/integration`) and reports the new commit ID. A project sets the
  method; for Magrathea: rebase, one commit for each task. A conflict sends the task back to `ready`. The user
  merges `happiest/integration` into `main` (a task of the role `human`).
- **Push.** The service pushes nothing. A session pushes `happiest/…` branches through the route `/git`.
- **Registers.** A file that many tasks change causes a conflict at almost each integration: a list of findings
  with a mark "done", a questions file, a status section. Thus the state of a finding and the answer to a question
  are state of the service, not a change of a file on a task branch (the user, question 63).

## Checks

A project says which commands prove what (the configuration of the project in the state repository):

| Level | When | Example for Magrathea |
|-------|------|-----------------------|
| `submit` | The implementer, before `submit` | `go test` of the changed packages, the linter, one VM test that the task names |
| `approve` | The verifier | The checks of the task, and the acceptance criteria |
| `integration` | A task of the kind `check`, made by the service after a number of integrations or once each day | The full `check` (51 builds with KVM through the build gate, 02) |

`submit` needs a summary of the tests that ran (the rule "`Tested: …`" of AGENTS.md, as a mechanism). The full
check does not run for each task: it costs CPU hours at the build machines (IDEA-0010).

## Releases and the roadmap

The user decided on 2026-12-05 (questions 65 to 68). The funnel specification has only a field `roadmap` of a task.
That is not sufficient: the service cannot say what is in a release, what is open, and which task comes first.

- **A release is an item** (the type `release`; a project without versions calls it a milestone). It has a name
  (for example `0.38`), a place in the order of the releases, a target branch (default `happiest/integration`; for a
  patch release `happiest/release-0.35`), and a state.
- A task can have a `release` and a `priority`. A task without a release is in the backlog.
- **The order of the work.** The user sets the order of the releases and the priorities, directly or through a
  session with the role `spec`; a `spec` session only proposes a change (the inbox shows it). `next_item` gives a
  role the ready task with the first release in the order, then the highest priority, then the oldest. The backlog
  comes last. A project can put findings above a severity first.
- **The roadmap** stays a plan file of the project, in prose (question 51). A session with the role `spec` makes the
  releases and their tasks from it. A task can name the plan and the section that it implements. The command
  `happiest-funnel roadmap` (and the tool `list_items`) shows each release: the tasks by state, the open blocking
  questions, the tasks of the role `human`.

The states of a release:

| State | Meaning | Who |
|-------|---------|-----|
| planned | It has tasks, but no session takes them before the earlier releases | The user or `spec` |
| active | Its tasks are in the order of the work | The user or `spec` |
| ready | The Definition of Done passes | The service |
| released | The user completed the release task | The user |

**Definition of Done** of a release (the service checks it):

- Each task of the release is `done`, or the user moved it to another release.
- No blocking question of the release is open.
- The `integration` check passed on the newest commit of the target branch.
- Each task of the role `human` that the release needs is done (for example a test on a phone).

When it passes, the service makes one task of the role `human`: "release 0.38", with the commit ID. The user merges
the target branch into `main`, makes the tag and the signature, and pushes. The user completes the task with the
result (the tag). The release is then `released`, and the publish step can run.

**Release tasks.** A project has a list of tasks that each release needs, as templates: for Magrathea the change of
`VERSION`, the status in the README, the new upgrade test after the tag. The service makes them when a release
becomes active (before the tag) or released (after the tag).

**The cadence.** Magrathea made 49 tags in 14 days. Each release needs the user once (question 68). A project can
make fewer releases; the funnel does not decide this. If the visits are too many, a command for the laptop of the
user can do the four steps of a ready release (not planned now).

## Publishing

`happiest-funnel publish --release <tag>` writes the items of a project as files to its standard output. A session
(or the user in the terminal) puts them into a directory of the project repository, on the branch
`happiest/publish-<tag>`, in one commit. The IDs do not change. The export has the tasks and the answered questions
(the ADRs and the ideas are in the project already, question 51). It leaves out the configuration and each
item with `private: true`. The directory is a setting of the project. The export has only the state at the
release, not the history (the user, question 58).

## The model credential

The user decided (question 50, ADR-0018): the credential of a session is a setting, `subscription` or `api-key`.
The default is `subscription` for each session: without a role, with a role, started by the user or by the
dispatcher. The configuration of the user can set `api-key` for a role, and for each of the two ways to start a
session.

Reason: no document of Anthropic says that this use of the own subscription is against the rules, but no document
names it (ADR-0018). The setting keeps the other way open.

Today `happiest-proxy` has one model credential for each user. The kind `api-key` is new work. No session needs it
at the start; it is a part of step F2 of 04, and can come later than the other parts:

- The credential kind in the entry of a session in the registry of the proxy. The route `/model` selects for each
  session, and sends `x-api-key` for the kind `api-key`.
- A saved secret `HAPPIEST_ANTHROPIC_API_KEY`. The launcher sets the environment of the pod for the kind.
- To check: Claude Code in the pod operates with a placeholder for an API key, as it does with the session token.
- A test with `fake-anthropic`: two sessions with different kinds at the same time.

The model of a role: the launcher sets it in the environment of the pod. The managed settings are one file for all
roles.

## Interaction with the other parts of happiest

- **A rollout of the daemon pod** (a new workspace, an update) stops the sessions and the service. The state is in
  git. A session that resumes within the grace time keeps its tasks ("Leases"). The dispatcher sends a
  message to each session after a rollout.
- **Limits of the model requests.** The defaults of 02, "Limits" are "no limit". The funnel needs values before the
  first run without the user. `perSession` counts all tasks of a session. At a limit, the proxy refuses the request
  and the turn ends; the session then holds its task until the lease ends.
- **The quota.** Some sessions at the same time, the container `funnel` and one more PVC need more of the
  ResourceQuota of the namespace (07, gap 2).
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
  open blocking question, questions and amendments, approved tasks that are not on `main`, hook calls, blocks,
  stops by the loop guard.

## Unverified assumptions

Each has a spike in 04 (phase 3).

| Assumption | Spike |
|------------|-------|
| The hooks of a settings file run under the adapter: SessionStart context, Stop block, the limit of 8; sub-agents | F0-1 |
| Claude Code reads the managed settings path in the session pod | F0-2 |
| A custom backend entry gives a fixed environment variable to the launcher (the role) | F0-3 |
| `happier session create --backend happiest`, `send`, `wait` and `notify` operate in the daemon pod; a message starts a stopped session again | F0-3 |
| Happier shows a turn that the Stop hook continues in a usable way: the abort, a message of the user during the turn, the files of a worktree | F0-4 |
| One session can change into a worktree and load its environment for each task; `go test` of Magrathea passes there | F0-5 |

## Risks

- **Work on a wrong guess.** A late answer can make work useless, also work that is the base of later tasks.
- **The limit of the subscription.** All sessions use it by default. Some sessions at the same time use the weekly
  limit faster. At the limit, the work stops, unless a role uses `api-key` (no fallback role).
- **Conflicts** between tasks that run at the same time. The integration branch shows them early; a field
  `conflicts_with` can come later.
- **The user is the bottleneck at another place:** the inbox, and the merge to `main`. Measure both (the metrics).
- **Two histories.** Today a decision and its code are in one history. With a state repository they are in two.
- **A new stream of questions.** Today an agent writes a small technical default into a plan, without a question.
  If each default becomes a question that does not block, the inbox gets more items than today.
- **Two sets of rules.** The AGENTS.md of a project and the brief of a role can say different things (07, "Changes
  in the Magrathea repository").
