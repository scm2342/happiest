# Agent work funnel: build spec v1

Dec 5, 2026 · @SCM

## Purpose and scope

Build `funnel` (working name): a local coordination service that lets one person write specs while several role agents implement and verify, without any agent stopping to wait for an answer. Questions become tracked objects that park one work item; the agent takes the next ready item instead.

**In scope for v1**

- One machine, one project, one human.
- Work items, questions and ADRs stored in a private state git repo that only the service writes.
- An MCP server that every harness uses, plus a small CLI for hooks and for you.
- Claude Code as the reference harness, using the real CLI with your subscription. One second harness (OpenCode or Pi) to prove the design is harness-neutral.
- A publish step that fuses the state repo into the public project repo.
- A minimal question inbox: CLI and a single local web page.

**Not in v1**

- Kubernetes, kagent or A2A substrate.
- Happier integration (the inbox API is designed so Happier can render it later).
- Several projects; other users and OIDC sign-in (the data model is ready for them from M1).
- Automatic agent spawning. In v1 you start the agent sessions yourself; the service only hands them work.

**How to use this doc with Claude Code:** export it as Markdown into the new repo as `docs/spec/funnel-v1.md`, point `AGENTS.md` at it, and have Claude Code implement the milestones in order. From milestone M3 on, the service manages its own remaining roadmap.

## Decisions

The first five are settled. The last four were guesses on the whiteboard and nobody overrode them; treat them as provisional and record each as an ADR in M1 so they can be reversed cleanly.

| # | Decision | Status | Why |
| --- | --- | --- | --- |
| D1 | The service is the only writer of coordination state | Settled | No merge conflicts between parallel agents |
| D2 | State lives in a private git repo owned by the service | Settled | Full history; the open source project can publish the whole process later |
| D3 | Git stores state but is not the sync channel between agents | Settled | Agents talk to the service, never to the state repo |
| D4 | Claude Code must work through its real CLI; other harnesses must work too | Settled | Subscription can only be used with Claude Code; OpenRouter models via OpenCode, Pi, oh-my-pi or custom |
| D5 | A question parks one item; the agent continues with the next ready item | Settled | Replaces the "please continue" Stop hook |
| D6 | Agents reach the service via an MCP server over local HTTP, plus a CLI for hooks | Provisional | MCP is the one interface every listed harness supports |
| D7 | One Markdown file with YAML frontmatter per item | Provisional | Diffable, readable on GitHub, same format as today's ADRs |
| D8 | Publishing squashes state into `docs/` of the project repo on a release branch, keeping ADR IDs | Provisional | Public history stays readable; private churn stays private |
| D9 | You answer questions in a local inbox page now, and in Happier with phone push later | Provisional | Inbox API is UI-neutral |

**D10, settled:** Go for the service, CLI and hook adapter. TypeScript only where a harness's SDK or plugin system needs it, such as an OpenCode plugin, kept as a thin adapter that calls the Go service over MCP or HTTP.

**D11, settled:** every user brings their own credentials, for models and for every tool. Access is shared only through an explicit, scoped and logged grant, such as company-wide read-only Confluence.

## Architecture

&#91;embedded content: funnel v1 architecture · one service, two worker roles\]

Agents and you only ever talk to the service; the service alone writes the state repo, and code changes go to task branches in the project repo. The state repo reaches the public repo only through the publish step.

## Work-item model

A task becomes claimable only when the service has checked its Definition of Ready. Everything else follows from that gate.

**Item types:** `idea`, `adr`, `task` (a roadmap item) and `question`. Ideas and ADRs keep today's workflow; tasks and questions are what the service schedules.

**Task states and who moves them**

| From | To | Triggered by | Rule |
| --- | --- | --- | --- |
| draft | ready | you or a spec agent | Rejected unless the Definition of Ready passes |
| ready | claimed | a worker calling `next_item` | Atomic; sets a lease with a heartbeat TTL |
| claimed | in\_progress | the worker's first heartbeat | Service creates branch and worktree |
| in\_progress | blocked | `ask` with `blocking: true` | The worker gets its next item in the same response |
| blocked | ready | the last open question answered | Keeps branch, worktree and notes; prefers the previous worker |
| in\_progress | review | `submit` with branch and commit | Needs a test-run summary |
| review | done | a verifier's `approve` | Merge stays a separate, explicit step |
| review | ready | a verifier's `reject` | Findings attached to the task |
| claimed or in\_progress | ready | lease expired | Work on the branch is kept |

**Definition of Ready** (checked by the service, not by convention):

- At least one acceptance criterion.
- Every linked ADR is `accepted`.
- No open questions on the task.
- Every `depends_on` task is `done`.
- A `role` is set (implementer by default).

**File format:** one Markdown file per item, YAML frontmatter for what the service reads, the body for people and agents.

```yaml
# tasks/T-0042.md
id: T-0042
type: task
title: Add lease expiry to next_item
state: ready
roadmap: M3
role: implementer
adrs: [ADR-0007]
depends_on: [T-0040]
acceptance:
  - An expired lease returns the task to ready within one sweep interval
  - Work on the task branch is not lost
assignee: null
lease: null
branch: task/T-0042
questions: []
```

```yaml
# questions/Q-0013.md
id: Q-0013
type: question
item: T-0042
asked_by: implementer/claude-code/<session-id>
blocking: true
state: open            # open | answered | withdrawn
options: ["Sweep every 30 s", "Expire lazily on next_item"]
guess: "Expire lazily on next_item"
answer: null
```

A non-blocking question carries a `guess`: the agent proceeds on the guess, and the verifier later checks that the answer matched it.

## Service interface

One core, three faces: MCP tools for agents, a CLI for hooks and for you, and a small HTTP API for the inbox page (and Happier later). All three call the same operations.

**MCP tools for workers**

| Tool | Purpose | Returns |
| --- | --- | --- |
| `next_item(role, harness, session)` | Claim the next ready task for this role | A task, or `none` with a reason |
| `heartbeat(task, note?)` | Keep the lease alive, leave a progress note | Lease expiry; any answers that arrived |
| `ask(task, question, options?, guess?, blocking)` | Record a question | The question ID, plus the next task when blocking |
| `propose_amendment(target, change, rationale)` | Draft an ADR or task change found during work | Draft ID; you review it like any idea |
| `submit(task, branch, commit, tests)` | Hand the task to review | Next task |
| `approve(task)` / `reject(task, findings)` | Verifier verdicts | Next task |
| `get_item(id)`, `list_items(filter)` | Read context | Items |

**MCP tools for the spec side:** `create_item`, `update_item`, `mark_ready` (runs the Definition of Ready and returns the failed checks), `answer(question, text)`.

**CLI**

- `funnel serve`: run the service (MCP and HTTP on 127.0.0.1).
- `funnel hook <event>`: thin adapter for harness hooks; reads hook JSON on stdin, prints the reply on stdout.
- `funnel inbox`, `funnel answer Q-0013 "…"`: answer questions from the terminal.
- `funnel publish --release <tag>`: the publish step.

**HTTP API for the inbox:** `GET /questions?state=open`, `POST /questions/{id}/answer`, and a server-sent event stream `/events` for new questions and state changes.

**Identity in v1:** each session registers as role, harness and session ID; the service listens only on localhost and checks a token from a file readable by your user. The Kubernetes version later swaps this for per-agent workload identity, which fits your token-exchange work.

## Harness adapters

Every harness gets two levels of integration. Level 1 works with any CLI that accepts a prompt and speaks MCP; Level 2 adds in-session hooks where a harness offers them, so the agent keeps its context between items.

**Level 1: MCP plus an outer loop (all harnesses)**

- Register the `funnel` MCP server in the harness config.
- `funnel run --role implementer --harness <name>` claims a task, starts the harness with the task as its prompt, and when the process exits claims the next one.
- This is the fallback for Pi, oh-my-pi and anything custom, and the first thing to get working.

**Level 2: Claude Code hooks (reference harness)**

| Hook | Command | Effect |
| --- | --- | --- |
| SessionStart | `funnel hook session-start` | Registers the session; returns `additionalContext` with the role brief and the claimed task |
| Stop | `funnel hook stop` | If the session holds a task, or a ready task exists for its role, returns `decision: block` with a reason naming the next step; otherwise lets it stop |
| PreToolUse, matcher `AskUserQuestion` | `funnel hook pre-ask` | Records the question, then returns `permissionDecision: deny` with a reason: "Recorded as Q-0013, task parked, continue with T-0043" |

Claude Code stays the real CLI, run interactively (in tmux, or through Happier) or headless with `claude -p`, inside nono with your usual permission mode. No SDK wrapper, which keeps you inside what the subscription covers.

Claude Code also accepts `http` and `mcp_tool` hook types, so a hook could call the service directly. Use `command` hooks in v1 anyway: the same `funnel hook` binary can then serve other harnesses.

**Other harnesses**

- OpenCode: MCP in its config; a plugin on its idle or stop event, if one exists, mirrors the Stop hook. Otherwise Level 1.
- Pi and oh-my-pi: MCP or their extension mechanism; Level 1 until verified.
- Custom agents and OpenRouter models through LiteLLM: any MCP client plus Level 1.

**Loop guard:** the Stop hook counts consecutive blocks per session and lets the agent stop after a limit (say 3) with no heartbeat in between, so a confused agent cannot spin forever.

## Roles

A role is a named bundle of harness, model, instructions, tools and permissions. The service uses it to pick tasks and brief sessions; `funnel run` uses it to start the harness. Roles live in `config/roles.yaml` in the state repo, which the publish step leaves out.

```yaml
roles:
  spec:
    harness: claude-code
    model: opus
    brief: roles/spec.md          # reads ideas and ADRs, writes tasks, runs mark_ready
    may: [create_item, update_item, mark_ready, propose_amendment]
  implementer:
    harness: claude-code
    model: opus
    brief: roles/implementer.md
    may: [next_item, heartbeat, ask, propose_amendment, submit]
    worktree: true
  verifier:
    harness: opencode
    model: openrouter/<model>     # via local LiteLLM
    brief: roles/verifier.md      # checks acceptance criteria and late answers vs guesses
    may: [next_item, heartbeat, ask, approve, reject]
  implementer-fallback:
    extends: implementer
    harness: pi
    model: openrouter/<model>
```

The `may` list is enforced by the service per session, not just suggested in the brief. A fallback role lets work continue on open models when the Claude weekly limit is reached, without touching task definitions.

## Environments, extensions and users

Users bring their own tools, so a role never assumes a fixed machine. Each role runs in an **environment**: an OCI image plus a declared set of extensions. v1 has one user and runs locally, but the data model and config are multi-user and environment-aware from M1, so nothing has to be torn out later.

**What a user can bring**

| Extension | How it is declared | Where it runs |
| --- | --- | --- |
| Local tools and CLIs | Baked into the user's image, or a layer on a harness base image | Inside the role's environment |
| Local MCP servers | Command plus arguments | Started inside the environment, stdio |
| Remote MCP servers | URL plus auth method | Outside; the session reaches them over HTTP |
| Harness plugins and skills | Directory or package reference | Mounted or installed into the harness config at start |
| Instructions | Markdown brief | Injected at SessionStart |

```yaml
environments:
  scm-go:
    image: ghcr.io/<user>/agent-env-go:2026-12   # user-built, any base
    harness_base: claude-code                    # funnel adds the harness if missing
    mcp:
      local:
        - name: linear-local
          command: ["/usr/local/bin/my-mcp", "--stdio"]
      remote:
        - name: company-api
          url: https://mcp.example.internal/
          auth: oauth                            # token brokered, never in the image
    plugins: [./plugins/go-review, ./skills]

roles:
  implementer:
    environment: scm-go
```

**Rules**

- Images carry tools, never secrets. Credentials for remote MCP servers come from the service at session start, scoped to the user and the task.
- The service starts environments through a runner interface: `local` (nono, as today) and `oci` (Podman or Docker) in v1, `kagent` later. A role picks the runner; an environment works with all of them.
- Every item, question and session records its `owner` (the user). Questions are routed to their owner's inbox.

**OIDC, once there are other users**

- People sign in to the service and the inbox through OIDC, using the same identity provider as your Happier setup.
- Agent sessions never hold the user's token. The service exchanges it (RFC 8693 token exchange) for a short-lived token per session, scoped to that user, task and role, with the agent's identity in the `act` claim.
- Remote MCP servers that support OAuth receive these exchanged tokens. The `may` list and the token scopes enforce the same boundary twice.

**Credentials: own by default, shared only by explicit grant**

Every user brings their own credentials for everything: model access (Claude subscription login, OpenRouter key, own Anthropic account), Kubernetes, Git hosting, any MCP server. Nothing is shared unless someone grants it.

| Kind | Owned by | Who can use it | Example |
| --- | --- | --- | --- |
| Personal credential | One user | Only that user's sessions | Claude login, kubeconfig, personal GitHub token |
| Shared grant | An admin, on behalf of the organization | Users or groups named in the grant, for the roles and scopes it lists | Company-wide Confluence, read-only |

- Credentials live in a per-user store inside the service, encrypted at rest. Images, task files and the state repo never contain them.
- At session start the service hands the session only the credentials its owner holds or has been granted, limited to what the role's environment declares.
- A shared grant states who may use it, which roles, which scopes (read-only by default) and an expiry. Every use is logged with the user, session and task.
- Where the target supports it, the service passes exchanged, short-lived tokens instead of the stored secret. A static secret is the fallback, and the grant says which one applies.
- A session can never see or pass on another user's credentials, even when it works on a task in a shared project.

## State repo and publishing

The service owns a private git repo next to the project and commits every state change itself, one commit per operation, with the acting session in the commit trailer. Agents never write to it.

```text
state/
  ideas/      I-0001.md …
  adr/        ADR-0001.md …
  tasks/      T-0001.md …
  questions/  Q-0001.md …
  config/     roles.yaml, roles/*.md   (never published)
```

Code lives in the project repo as usual: one branch and one worktree per task, created by the service when a task is claimed.

**Publish step** (`funnel publish --release <tag>`):

1. Export ideas, ADRs, tasks and answered questions into `docs/process/` of the project repo, on a release branch.
2. One squashed commit per release, with IDs unchanged so links in code and commit messages still resolve.
3. Leave out `config/`, and anything marked `private: true`.
4. Optionally attach the full private history later, for example with `git subtree`, if you decide the process history itself should be public.

## Milestones

Implement in this order. Each milestone ends with its acceptance checks passing and a short note in `docs/spec/progress.md`. From M3 on, the remaining work goes into `funnel` itself as tasks.

1. **M0: Skeleton and decisions.** New repo, `AGENTS.md`, this spec, and ADRs for D1 to D10.
   - Accept: ADRs exist with status; the build and test command runs green on an empty project.
2. **M1: Core store and state machine.** State repo as single writer, all item types, every transition in the table, the Definition of Ready, CLI `create`, `list`, `mark_ready`.
   - Accept: a test for each allowed transition and for rejection of illegal ones; one commit per operation with the acting session in the trailer; leases expire; every item and question has an owner.
3. **M2: MCP server and Level 1 loop.** Worker tools, `funnel run` for Claude Code.
   - Accept: one Claude Code session finishes two tasks in a row unattended; a blocking `ask` parks the first task and the session moves to the second.
4. **M3: Claude Code hooks.** SessionStart, Stop and the `AskUserQuestion` interception, plus the loop guard. Move the rest of this roadmap into `funnel`.
   - Accept: a two-hour run needs no manual "continue"; a question asked through the built-in tool lands in the inbox, or the fallback is documented.
5. **M4: Inbox.** CLI answers, a single local web page, the `/events` stream.
   - Accept: answering the last open question returns its task to `ready` within a second; an answer that contradicts a non-blocking guess flags the task for the verifier.
6. **M5: Second harness and role enforcement.** A verifier on OpenCode or Pi through OpenRouter; `may` lists enforced.
   - Accept: the verifier rejects a task with findings, the implementer picks it up again; a tool outside a role's `may` list is refused.
7. **M6: Publish step.**
   - Accept: a release branch with `docs/process/`, IDs unchanged, `config/` absent.

**M7: Environments.** The runner interface with `local` and `oci` runners; environments with local and remote MCP servers and plugins; per-user credential store and shared grants; credentials brokered at session start.

- Accept: the same role runs once under nono and once in a user-supplied image with a local MCP server, with no change to the task; no secret appears in an image or in the state repo; a second test user's session cannot use the first user's credentials; a shared grant works only for the users and roles it names.

**After v1:** render the inbox in Happier with phone push; a kagent runner using sandboxes over ACP; OIDC sign-in and token exchange for other users; several projects.

## Risks and open questions

**Unverified assumptions** (check each in the milestone named; none is confirmed yet):

- That a PreToolUse matcher on `AskUserQuestion` catches Claude Code's built-in question tool (M3). Fallback: the brief tells agents to use `ask` instead.
- The exact Stop hook input fields for loop detection (M3). Fallback: the service counts blocks itself.
- That OpenCode, Pi and oh-my-pi have a usable idle or stop event for Level 2 (M5). Fallback: Level 1.
- That headless `claude -p` runs for hours behave the same as interactive sessions under nono (M2).

**Design risks**

- *Stale work after a late answer.* A task built on a guess may need rework. The verifier compares answers with guesses (M4).
- *Spec gaps found during work.* Without `propose_amendment` they reappear as repeated questions. Watch the ratio of questions to amendments.
- *Parallel implementers editing the same code.* Worktrees isolate the work but not the merge. v1 keeps merging manual; consider `conflicts_with` on tasks if it hurts.
- *Weekly Claude limit.* The fallback role keeps work flowing, at a quality you will want to compare.

**Open questions for you**

- [ ] Does merging stay manual, or does `approve` merge to main?
- [ ] Should the full private history be published too, or only the squashed state per release?

**Sources**

- [Claude Code hooks reference](https://code.claude.com/docs/en/hooks): Stop `decision: block`, PreToolUse `permissionDecision`, `additionalContext`, hook types `command`, `http`, `mcp_tool`.
- [Happier README](https://raw.githubusercontent.com/happier-dev/happier/dev/README.md): ACP agents can be added in settings.
- [What is kagent?](https://www.getmaxim.ai/articles/kagent/): kagent 1.0 splits agents into Harness and AgentTemplate, each conversation in its own sandbox.
