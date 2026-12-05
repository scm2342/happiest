# Spike: claude-hooks (F0-1 and F0-2)

- Date: 2026-12-05
- Versions: `@agentclientprotocol/claude-agent-acp` 0.112.0 (Agent SDK 0.3.331), Claude Code 2.1.331 from
  nixpkgs (`nix/adapter.nix`); `fake-anthropic --scripted` and `acp-smoke` of this repository
- Test: `nix build -L .#checks.x86_64-linux.claude-hooks` (`nix/tests/claude-hooks.nix`)

## Question

Do the hooks of Claude Code that the work funnel needs (06, "Hooks: no \"please continue\"") operate under the
adapter, also from the managed settings?

## Method

- A NixOS VM runs the real adapter and the real Claude Code. `ANTHROPIC_BASE_URL` points to `fake-anthropic
  --scripted`, a fake Messages API. It answers from the content of each request: a text, a call of Bash, a call of
  the sub-agent tool, or a text after a tool result. It records each request (the model, the tool names, the system
  prompt and the messages). No Claude turns are used.
- `acp-smoke` speaks ACP as the Happier daemon does, without the capability for forms (elicitation).
- Each scenario has its own `CLAUDE_CONFIG_DIR` (the user settings), its own working directory (the project
  settings) and its own hook log. One hook program logs its input and answers by a mode: a context, a block once, a
  block up to N times, exit code 1, exit code 2, a sleep, an output that is not JSON.
- F0-2: the file `/etc/claude-code/managed-settings.json` (owner root, mode 0644). The agent runs as an other user.
- The limit of this method: the fake model does not think. Thus the spike shows what Claude Code does with the
  hooks, not what a real model does with the text of a hook.

## Result

| # | Question | Result |
|---|----------|--------|
| 1 | A SessionStart hook in a settings file runs; its `additionalContext` reaches the model | Yes |
| 2 | A Stop hook with `decision: block` and a `reason` continues the turn | Yes. One more model request follows. The model sees the reason as a system reminder: "The text below is the output of a hook, not a message from the user. Stop hook feedback: …". The Stop input has `session_id`, `transcript_path`, `cwd`, `prompt_id`, `permission_mode`, `effort`, `hook_event_name`, `stop_hook_active`, `last_assistant_message`, `background_tasks`, `session_crons` |
| 3 | A Stop hook that always blocks | Claude Code calls it 9 times: 8 continuations, then it overrides the ninth block and ends the turn. `stop_hook_active` is `false` at the first call and `true` at each next call. The ACP reply of the turn then has a warning text: "A hook blocked the turn from ending 9 consecutive times—overriding and ending turn … Set CLAUDE_CODE_STOP_HOOK_BLOCK_CAP to raise this limit" |
| 4 | The tool list without `AskUserQuestion` | Yes. The tools are `Agent`, `Bash`, `DeferredToolPlaceholder`, `Edit`, `ListAgents`, `Read`, `ReportFindings`, `ScheduleWakeup`, `Skill`, `ToolSearch`, `Workflow`, `Write` |
| 5 | A sub-agent and the Stop hook | See below |
| 6 | A hook that fails | Stop with exit code 1, a timeout (sleep 30, timeout 3) or an output that is not JSON: the turn ends normally (fail open). SessionStart with exit code 1: the session starts normally. **Stop with exit code 2 blocks**: Claude Code gives the stderr text to the model and continues the turn, up to the limit of question 3 |
| 7 | Hooks from the managed settings; can user or project settings disable them | The managed hooks run without other settings (context and block, as in questions 1 and 2). The agent user cannot write the file. `disableAllHooks: true` in the project settings, `disableAllHooks: true` in the user settings, and an empty `Stop` list in the project settings do not stop the managed hooks |

Question 5 in detail (the model calls the tool `Agent`; the main Stop hook blocks once; a SubagentStop hook logs):

- The sub-agent runs in the background. The tool result says "Async agent launched successfully"; the main turn
  continues at once.
- The main Stop hook fires for the main agent only. While the sub-agent runs, its input has
  `background_tasks: [{"type": "subagent", "status": "running", "agent_type": "general-purpose", …}]`.
- For the sub-agent, Claude Code calls `SubagentStop`, not `Stop`. Its input also has `agent_id`, `agent_type` and
  `agent_transcript_path`.
- A block of the main Stop hook did not change the sub-agent: it ended, and the turn ended with `end_turn`.
- After the turn, Claude Code sent one more model request with a notification of the background task ("This is an
  automated background-task event"). The ACP reply of the turn does not have its answer. What Happier shows for it
  is not known (spike F0-4).
- The order of `Stop` and `SubagentStop` was different in the two runs; the design must not depend on it.

A result outside the questions: **the permission mode `auto`**.

- Without settings and without an ACP mode, the adapter runs Claude Code in the permission mode `auto` (the hook
  input shows it).
- In this mode Claude Code refused the call of the tool `Agent`: "Auto mode can't check actions in this session.
  Its safety check runs on the server, and your requests go through 127.0.0.1:48001, which doesn't pass it
  through." The documentation link in the message: code.claude.com/docs/en/permission-modes, section "Server-side
  classifier review".
- With `permissions.defaultMode` `bypassPermissions` or `default`, the same call operates.
- happiest also sends the model requests through a base URL (`happiest-proxy`). Not verified: the permission mode
  that Happier sets for a custom backend, and whether `happiest-proxy` passes the safety check of `auto` through.

## Decision

- F0-1 passes in the VM. The SessionStart and Stop hooks of 06 operate under the adapter; `AskUserQuestion` is not
  offered.
- F0-2 passes in the VM. Hooks in `/etc/claude-code/managed-settings.json` run, and user or project settings
  cannot disable them.
- Consequences for step F4 (written here; 06 does not change without the user):
  1. `happiest-funnel-hook` must never exit with code 2 on an error. Exit code 2 blocks the stop. A failure must
     give exit code 0 or 1 (fail open, as 06 says).
  2. The loop guard of the service (3 blocks) is below the limit of Claude Code (9 calls, 8 continuations).
  3. The Stop hook can use `background_tasks` to see a sub-agent that runs. A block of the main Stop hook does not
     change the sub-agent.
- Points for the user (they can change 06 or a decision in 05):
  1. **The permission mode `auto` refuses tools behind a proxy.** This is relevant for each session of happiest,
     not only for the work funnel. Question 70 (the dispatcher starts worker sessions in the mode that approves
     each request) avoids `auto`. A session that the user starts can get `auto` if Happier or the settings select
     it. To examine: the mode that Happier sends, and the server-side check through `happiest-proxy`.
  2. **A sub-agent wakes the main session after the turn.** The notification of a background task makes a model
     request outside of a prompt. The Stop hook fires again then. The design of 06 does not name this case.
- Still open: what a real model does with the reason of a block, and how Happier shows a continued turn and the
  late notification (spike F0-4, on dc1).

## Effect on ADRs and ideas

- ADR-0016 (Proposed): the spikes F0-1 and F0-2 pass in a VM. The condition "the spikes F0-1 to F0-5 pass" needs
  F0-4 and F0-5.
- No idea changes.
