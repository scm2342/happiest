# Option B: kagent as a native Happier "machine"

> Parked as IDEA-0001 (2026-12-01). The current design is ADR-0007 and `plans/02-architecture.md`.

Status: plan, 2026-11-25. Based on source reading of Happier `main` (shallow clone, 2026-11-25) and kagent `main` @ 68b2d19 (2026-11-24, v1.0.1 released).

Reviewed 2026-11-25 against source and the web; corrections are folded in below and listed in §13.

## 0. Version baseline

The research read both projects at their development heads. Build against releases, and re-check at these tags in phase 0:

| Project | Pin | Notes |
|---|---|---|
| Happier | `cli-v0.2.21` / `server-v0.2.21` (= `cli-stable`, 2026-11-16), UI 0.2.22 | Dev head is already `0.2.23-dev.430`. Checked in the stable tag: turn mutations, stream segments, pending-materialize, provider-safe spawn, machine access keys and `session.userMessage.send` all exist there. |
| kagent | `v1.0.1` (2026-11-12) | `main` is 81 commits ahead and has unreleased schema changes. `sessions.proto`, the A2A gateway docs, the HITL doc and the Claude parser exist at v1.0.1, but their content was read on `main`. Diff them before coding. |

## 1. Goal

A service ("**kagent-bridge**") registers with a Happier relay as a machine. In the Happier app it looks like any other machine. When a user starts a session on it, the session runs as a kagent Session: a Claude Code harness in a gVisor sandbox, with snapshots and auto-suspend. Chat, streaming, tool cards, abort and approvals work from every Happier client. The agent keeps working while all clients are offline.

Not a goal for v1: file browser, diffs, SCM panel, terminal attach. kagent has no file API for agent Sessions (see §7).

## 2. Architecture

```
Happier app (phone/web/desktop)
        │  E2E-encrypted Socket.IO + HTTP
        ▼
Happier relay (Happier Cloud or self-hosted)
        ▲
        │ machine-scoped socket (1)  +  session-scoped socket per session (N)
        │
kagent-bridge (TypeScript, Node; 1 replica, in-cluster)
   ├─ machine module: registration, heartbeat, machine RPCs
   ├─ session runner module: one runner object per Happier session
   ├─ A2A client  ──►  kagent controller :8083 (A2A v1 JSON-RPC + SSE)
   ├─ gRPC client ──►  kagent SessionService / CheckpointService
   └─ state store (SQLite or Postgres): happierSid ↔ kagentSessionId, cursors
        │
        ▼
kagent 1.0 ─► Agent Substrate ─► gVisor actor per session (claude -p, /data/workspace)
```

One process plays two roles that are separate in stock Happier: the **daemon** (machine) and every **session runner**. The `/session-started` webhook and PID tracking are internal to the stock daemon, so the bridge doesn't need them.

Language: TypeScript, so the bridge can vendor `@happier-dev/protocol`: schemas, RPC names, crypto envelopes, socket auth builders. It is `private:true` in the monorepo, so vendor it or build it from source at a pinned commit.

## 3. Protocol surface to implement

### 3.1 Auth and identity
- Run `happier auth` once on a workstation. The bridge mounts the resulting `~/.happier/servers/<serverId>/access.key` (JSON `{token, encryption:{publicKey, machineKey}}`, dataKey variant) as a Kubernetes Secret.
- The token never expires and has no refresh flow. If it is revoked, pair again.
- `machineId`: generate a UUID once and persist it in the state store. It must never change, because changing it makes the UI show a new machine.

### 3.2 Machine (minimum viable)
| Item | Detail |
|---|---|
| Register | `POST /v1/machines {id, metadata(enc), daemonState(enc), dataEncryptionKey, contentPublicKey…}`. Handle 409 `machine_id_conflict` and 410 `machine_revoked`. |
| Socket | `/v1/updates`, auth `{token, clientType:'machine-scoped', machineId, ownership…}`. Use `buildMachineScopedSocketAuth`. A second instance gets 409, which is why there is only **one replica**. |
| Heartbeat | `machine-alive {machineId,time}` **every ≤20 s**. The UI treats a machine as offline after 60 s without one. |
| State | `machine-update-state` with `expectedVersion`, publishing `{status:'running', pid, startedAt, startedWithCliVersion:<pinned Happier version>}`. Retry on version mismatch, and keep unknown fields. |
| Metadata | `host`, `platform:'linux'`, `happyCliVersion`, `homeDir` (required, or the UI refuses to spawn), `happyHomeDir`, `happyLibDir`. |

Machine RPCs. Method names take the form `<machineId>:<method>`. Params and results are AES-256-GCM with the machine key.

| RPC | v1 behaviour |
|---|---|
| `capabilities.detect` | `results['cli.claude'] = {ok:true, checkedAt, data:{available:true, version:<harness version>, isLoggedIn:true, authStatus:{state:'logged_in'}}}`. Report every other agent as unavailable. |
| `spawn-happy-session` (+ `.provider-safe.v1`) | See §4.1. |
| `stop-session` | Cancel the active task, then mark the session ended (§4.5). Reply `{status:'stopped'}`. |
| `daemon.spawnSession.resolve` | `{status:'unsupported'}` |
| `daemon.filesystem.listRoots` / `.listDirectory` | A **virtual directory tree** for the path picker: `/kagent/<namespace>/<agent>[/<repo>]`. See §5. |
| `daemon.executionRuns.list` | Empty list. |
| `stop-daemon` | Reply OK and ignore. |
| All others | Answer `{error, errorCode:'RPC_METHOD_NOT_FOUND'}`. The UI has fallbacks. |

Payload feature gating: the UI checks `daemonState.startedWithCliVersion`. Report a version ≥ `0.2.10-dev.41` so the UI sends `pendingFirstInput` in the spawn request.

### 3.3 Session runner (per session)
1. `POST /v1/sessions {tag, metadata(enc), agentState(enc), dataEncryptionKey}`. The `tag` is idempotent: use `kagent-bridge:<spawnNonce>`, so a retried spawn doesn't create a second session. Generate a random 32-byte session data key (DEK) and seal it with `sealEncryptedDataKeyEnvelopeV1`.
   - Metadata: `path` (virtual dir), `host`, `flavor:'claude'`, `machineId`, `startedBy:'daemon'`, `lifecycleState:'running'`, and a provider session id field that holds the kagent session id.
2. `POST /v1/access-keys/:sid/:machineId`. The relay won't accept session RPC registration without this.
3. Session-scoped socket `{token, clientType:'session-scoped', sessionId, machineId}`.
4. Register session RPCs: `abort`, `killSession`, `session.userMessage.send` (§4.2), `permission`, `session.permission.respondToOccurrence.v1`.
5. Heartbeat `session-alive {sid,time,thinking,mode:'remote'}` every ~2 s.

**Publisher fencing (verified in `apps/server/sources/app/presence/sessionPublisherPresence.ts` and `sessionUpdateHandler.ts:761`).** The relay accepts transcript writes from a machine-bound session socket only while that socket is the session's *current publisher*. The socket becomes publisher through `session-alive`. It stops being current when the session goes inactive, when another socket registers for the same session, or when the access key or machine is revoked. A write from a non-current socket is acked `{ok:false, error:'forbidden'}`. Consequences for the bridge:
- Exactly one socket per session. After any reconnect, send `session-alive` and wait for it before writing.
- Treat a `forbidden` ack as "re-register, then retry the same `localId`", not as a fatal error.
- Never run two bridge instances against the same sessions. This is a second reason for the single replica.

## 4. Behaviour and mapping

### 4.1 Spawn
1. Validate `backendTarget` is `builtInAgent:claude`. Resolve `directory` to a kagent Agent (§5).
2. Create the kagent Session through gRPC `SessionService.Create` with `request_id = spawnNonce`, which makes it idempotent. Doing it up front, rather than letting the first A2A send create it, gives a stable kagent id before any user input. Creation is cheap: kagent creates the Actor suspended and only resumes it on the first message (`docs/architecture/runtime-and-lifecycle.md:20-22`).
3. Create the Happier session (§3.3), persist the mapping, start the runner.
4. Reply `{type:'success', sessionId, pendingFirstInputAccepted:true}`. Then send `pendingFirstInput.text` as the first turn.

**Spawn with an existing `sessionId` (wake/resume).** The UI calls the same spawn RPC with `sessionId` and `initialTranscriptAfterSeq` whenever it has committed a prompt and wants a runner for it (`ensureSessionRuntimeAfterCommittedPrompt`, `apps/ui/sources/sync/sync.ts:789`). That happens for inactive sessions and after the fallback path in §4.2. The bridge must treat it as idempotent:
- Runner alive: reply success and do nothing else.
- Runner not alive (ended session, bridge was down): look up the mapping, reopen the session socket, become publisher, read the transcript after `initialTranscriptAfterSeq` for user messages not yet sent to kagent, and send them.
- No mapping, or the kagent Session has expired: reply with a spawn error that says the session can't be resumed.
- Publish `daemonPendingSessionActivationSupported: false` in daemonState, so the UI keeps ownership of waking and the bridge doesn't have to implement the daemon-side activation protocol.

### 4.2 Inbound user messages
- **Primary path: session RPC `session.userMessage.send {text, localId, meta}`.** The UI uses it whenever the session is active (`sync.ts:2787`). The bridge commits the user record itself (role `user`, same `localId`), replies `{ok:true}`, and sends the text to kagent. Keep a `localId → outcome` map so a retried RPC returns the same answer; the stock handler does the same.
- **Secondary path: `update {t:'new-message'}` with role `user`.** If the RPC is missing or times out, the UI commits the user record over the socket and then calls the wake spawn above. The code calls this compatibility with older daemons, so don't make it the main path. Dedupe both paths by `localId`.
- **Pending queue.** In some send modes the UI enqueues to the durable pending queue when the RPC fails (`bypassPendingQueueReason === 'selected_direct'`). Claiming queued items needs `pending-materialize-next`. Implement it in phase 3, and in phase 0 record when the stock UI actually uses the queue.
- kagent allows **one active task per Session**. While a turn is running, queue the message locally (persisted in the state store) and send it after the turn ends.
- `meta.permissionMode` and `meta.model`: kagent always runs Claude with `--dangerously-skip-permissions` and the model is fixed by the AgentTemplate. Reply with an `event` record of type `message` explaining that, and don't apply the change. Later versions could map model to separate Agents.

### 4.3 Outbound: A2A stream → Happier records
Per turn, call `SendStreamingMessage` (header `A2A-Version: 1.0`, `contextId = kagentSessionId`):

| kagent A2A event | Happier side |
|---|---|
| status `working` (first) | `session-turn-mutation {action:'begin', turnId:taskId}` + ACP `task_started` |
| artifact, text, new id | Start a stream: `transcript-stream-segment` with `localId = <taskId>:<artifactId>` |
| artifact, text, `append` | `transcript-stream-segment-delta {tick, baseLength}` |
| text artifact closed (next tool event or terminal status) | Commit ACP `message {message:<full text>}` with the same `localId` |
| DataPart `function_call {id,name,args}` | Commit ACP `tool-call {callId:id, name, input:args, id}`. Keep Claude tool names. They are already canonical-ish (Bash, Read, Edit…), so the UI's fallback normalizer renders them. Adding the V2 `_happier` envelope is phase 5 polish. |
| DataPart `function_response {id,name,response,is_error}` | Commit ACP `tool-result {callId:id, output:response, isError}` |
| status `input-required` + hitl `tool_approval_request` | §4.4 |
| status `input-required` + hitl `ask_user_request` | Commit an AskUserQuestion tool card plus a permission request. The answer becomes the hitl reply. |
| status `completed` | ACP `task_complete`, turn mutation `complete`, event `ready` |
| status `failed` | ACP `turn_failed`, turn mutation `fail {issue:<sanitized msg>}` |
| status `canceled` | ACP `turn_cancelled`, turn mutation `cancel` |

The `localId` of every committed record is derived from kagent ids (`taskId:artifactId`, `taskId:callId:call|result`). That makes re-committing after a crash or resubscribe idempotent.

Gaps in kagent itself (don't work around these in v1):
- No thinking: the harness drops `thinking_delta`.
- No usage or token counts (open PR #3307).
- Tool input arrives complete, with no input-JSON streaming.

### 4.4 Approvals
kagent only pauses for MCP tools bound with `requireApproval:true` and for `AskUserQuestion`. Bash, Edit and Write are never gated, because the sandbox is the boundary.
1. On `input-required` with a `tool_approval_request`, write `agentState.requests[callId] = {tool, kind:'permission', arguments, createdAt}` (`update-state`, versioned) and commit ACP `permission-request`.
2. On the session RPC `permission` / `respondToOccurrence.v1`, send an A2A message with the hitl decision. Then move the entry to `completedRequests` with the status.
3. Parallel approvals aren't supported by kagent. It denies extra calls itself, so mirror that.

### 4.5 Abort, stop, end
- `abort` → A2A `CancelTask(taskId)`. On `canceled`, emit `turn_aborted` and turn mutation `cancel`.
- `stop-session` / `killSession` → cancel if a turn is active, then turn mutation `end_session` and `session-runtime-activity-close`, and set metadata `lifecycleState`. **Don't delete the kagent Session.** The user may resume it, and kagent's 7-day idle TTL takes care of cleanup.
- If kagent returns `TaskNotFound` (TTL expired), commit a notice and end the Happier session.

### 4.6 Durability (the reason for all of this)
- Bridge restart: for each mapping with an active task, call `SubscribeToTask`. kagent keeps running turns even when the client disconnects. It has **no event replay**, so first run `GetTask` and commit any artifacts not yet committed (idempotent through `localId`), then follow the live stream.
- On restart, re-register all non-ended sessions (session sockets and RPCs) and set them active again.
- Only `KAGENT_SEND_NOT_ACCEPTED` is safe to retry blindly. After an ambiguous send error, use `GetTask` before resending, because kagent continuation sends aren't idempotent.

## 5. Workspaces and repos

kagent has **no repo-init step yet**. PR #3345 adds `spec.workspace.git` per Agent, checked out into the golden snapshot.

- **v1 (now):** one kagent Agent per "project". The Agent's system prompt tells it to `git clone` the repo into `/data/workspace` if it's missing, and to push work to a branch. Git credentials go through an EgressPolicy with header injection. The gateway only *replaces* a header, so set `http.extraHeader` to a placeholder. Use HTTPS; SSH doesn't work.
- **After #3345:** `spec.workspace.git` per Agent. New sessions start from a snapshot with the repo already checked out.
- **Path picker:** `listRoots` returns `/kagent`. `listDirectory` lists namespaces, then Agents labelled e.g. `happier.dev/expose=true`. The selected path is the session `directory`.

Reviewing code: the UI's diff and SCM panels won't work (no file API). The workflow is "agent pushes a branch, review on GitHub". A future option is a kagent standalone *Sandbox* (which does have file and process APIs) mounting the same repo, but that is separate from the agent's Actor, so it isn't the same filesystem. Out of scope.

## 6. kagent side setup

- Single node: kind or k3s with gVisor (`kagent install`). That brings Substrate, PostgreSQL 18 and RustFS (S3).
- Harness `claude-default`, ModelConfig with an **Anthropic API key**. Billing is per token: subscription OAuth has no supported path, and the ToS is unclear.
- EgressPolicy: allow api.anthropic.com (injected by the gateway), github.com plus your package registries, and nothing else.
- Bridge → kagent auth: ServiceAccount TokenReview (audience `kagent-invocation`). Don't use the default `insecure` mode outside a lab. The bridge acts as a single kagent user, which is fine for one person. For several users, map Happier account → kagent user through the `trusted-proxy` JWT.

## 7. Known limitations (accept for v1)

| Limitation | Cause |
|---|---|
| No file browser, diffs, SCM, terminal | No file API for kagent Sessions |
| No thinking blocks, no usage or cost | Harness doesn't emit them (#3297, #3307) |
| Permission modes in the UI are ignored | Harness always bypasses; sandbox and egress are the controls |
| Only Claude (Codex later, same mapping) | Bridge scope |
| API billing | kagent auth model |
| One bridge replica | Happier machine ownership plus kagent gateway lacking multi-replica coordination |
| Long turns can lose the final reply | kagent #3759. The fix PR #3760 is **still open** (checked 2026-11-25), so v1.0.1 has the bug. On a failed long turn, run `GetTask` and commit whatever artifacts exist before reporting failure. |
| The bridge holds the account's content private key | The paired `access.key` (`machineKey`) can open every session key of that Happier account, not only the bridge's sessions. Treat the Secret accordingly. To be confirmed in phase 0; see §12. |
| Images in prompts | kagent #3467 |

## 8. Phases

| # | Phase | Output / exit criterion | Est. |
|---|---|---|---|
| 0 | **Spikes, with a go/no-go decision at the end** | (a) kagent v1.0.1 on kind; send A2A with curl and record fixture streams: text, tools, HITL, cancel, failed. (b) Self-hosted Happier relay at the pinned tag plus stock daemon; capture real machine and session socket traffic as golden fixtures, including an inactive-session resume and a queued message. (c) Confirm the `access.key` dataKey flow can encrypt and decrypt with the vendored protocol package. (d) Diff the kagent docs between v1.0.1 and `main`. **Stop here if** the v1.0.1 A2A stream lacks tool calls or text deltas, or if the relay rejects a non-CLI machine. | 4–5 d |
| 1 | **Machine skeleton** | Bridge registers, stays online, `capabilities.detect` offers Claude, path picker shows kagent Agents, spawn returns a clean error. | 3–4 d |
| 2 | **Session runner, happy path** | Spawn creates both sessions. Publisher registration, `session.userMessage.send`, streaming text, tool cards, turn state, abort, stop. Chat works end to end from the phone. | 7–9 d |
| 3 | **Durability** | State store, restart recovery (resubscribe, GetTask backfill), idempotent commits, wake/resume spawn, pending-queue materialization, local message queue, TTL expiry handling. Tests: kill the bridge mid-turn and the turn finishes and appears; message an ended session and it resumes. | 6–7 d |
| 4 | **HITL** | MCP approval and AskUserQuestion round-trip through the Happier permission UI. | 3 d |
| 5 | **Polish** | V2 tool normalization (`_happier` envelope), notices for unsupported mode and model changes, metrics and logs, Helm chart for the bridge. | 3–5 d |
| 6 | **Workspace** | Agent-per-project convention and git egress. Adopt #3345 once it's released. | 2–3 d |

About **6–7 weeks** for one person to reach a dependable v1. Phases 0–2 (~3.5 weeks) give a usable demo. These are estimates from reading code, not from building anything; phase 0 is there to test them.

## 9. Testing

- **Contract tests** against the phase 0 fixtures: the bridge's emitted records and socket events must match what the stock CLI produces for equivalent turns.
- **Integration:** docker-compose relay plus kind kagent in CI. Drive the session with a scripted user-scoped socket client acting as the "app".
- **Compatibility:** pin the Happier relay and app version. On each Happier stable release, rerun the contract tests. The protocol is 0.x, so expect breakage, mostly in dev-only features. Use only what is in released stable.

## 10. Risks

1. **Happier protocol churn (high).** Large, fast-moving, 0.x surface. Many UI paths assume a local CLI daemon. Mitigation: smallest possible surface, `METHOD_NOT_FOUND` everywhere else, contract tests per release, and possibly ask upstream for a "remote runtime machine" contract.
2. **E2E crypto correctness (medium).** A mistake shows up as undecryptable sessions. Mitigation: use only the vendored protocol helpers and round-trip test against the real UI decrypt code.
3. **kagent alpha behaviour (medium).** Gateway gaps (no replay, non-idempotent continuations) and bugs like #3759. Mitigation: GetTask reconciliation and pinned versions.
4. **UI expectations of a real filesystem (medium).** Some screens may error rather than degrade. Find these in phase 1 and stub them with empty or unsupported results.
5. **ToS and billing.** API key only.

## 11. Fallback: hybrid B′

If writing a native runner turns out too expensive (risk 1), keep the bridge as the **machine** (§3.2) but make each spawn start a **stock `happier` CLI runner** in a pod. It would use a custom ACP backend whose command is a tiny stdio ACP↔A2A shim. The CLI then handles session creation, normalization, permissions, turns and the pending queue. Cost: the bridge must implement the daemon's local `/session-started` webhook contract (matching by `hostPid`, which becomes meaningless across pods) and run one CLI pod per session. It's less code to write but more moving parts, and it brings the PID-coupling problems back. Only worth it if phase 2 runs into trouble.

**Watch item: an ACP front end for kagent.** Giant Swarm proposed `kagent acp`, a stdio ACP agent that maps `session/new`, `session/prompt`, `session/cancel`, `session/load` and permission requests onto kagent's Sessions and A2A (giantswarm/kagent-upstream#120). It was closed on 2026-09-26 and moved to giantswarm/klausctl#362; nothing exists in kagent upstream (no ACP code in `main`). If that tool ships, Option A (a Happier custom ACP backend pointing at it) needs almost no code of ours, and B′ gets its shim for free. Check its state before starting phase 2.

**Update 2026-11-25:** void. giantswarm/klausctl#362 was also closed "not planned", and klausctl was archived on
20 Nov 2026. No ACP front end for kagent exists or is planned.

## 12. Open questions for the user

- Should the bridge pair with your own Happier account or a separate one? With your own account the bridge's Secret can decrypt all your sessions (§7). A separate account limits that but needs Happier's sharing to show sessions on your devices.

- Happier Cloud relay or self-hosted? Self-hosted makes contract testing and pinning much easier.
- One user (you) or several company users? That changes kagent auth (§6) and the bridge's account model.
- Is API-key billing acceptable?
- Claude only, or Codex in v1? The mapping is the same and the harness is the same family.

## 13. Review log (2026-11-25)

Checked directly in source or on GitHub:
- Session socket binding needs a machine access key; `POST /v1/access-keys/:sid/:mid` with `data: 'session-machine-control:<uuid>'` creates it. Confirmed.
- UI machine-online grace is 60 s by default. Confirmed.
- `installationProof` on machine registration is optional in the schema. Confirmed.
- kagent creates the Actor suspended at Session creation. Confirmed (was marked inferred).
- kagent gateway: no event cursor or replay, `KAGENT_SEND_NOT_ACCEPTED`, one active execution. Confirmed, also in the v1.0.1 docs.
- kagent #3759, #3760, #3345, #3307, #3467 are all still open.

Corrected in this revision:
1. User input: the plan relied on the UI's socket-commit fallback. That is a compatibility path. `session.userMessage.send` is now primary (§4.2).
2. Added the wake/resume spawn with an existing `sessionId` (§4.1). Without it, messages to an ended session never reach kagent.
3. Added publisher fencing (§3.3). Without it, writes after a reconnect fail with `forbidden`.
4. Pending queue moved from "skip" to phase 3.
5. Added the version baseline (§0): research was done on dev heads, not releases.
6. #3760 was described as a fix to pin; it isn't merged.
7. Added the key-exposure limitation and the ACP watch item.
8. Estimate raised from 5–6 to 6–7 weeks.

Not verified, still from the research reports only: the exact ACP record shapes the UI renders, the turn-mutation payloads, the HITL reply format, ServiceAccount auth on the A2A gateway, and the EgressPolicy git header injection. Phase 0 fixtures cover the first three; the last two need a running cluster.

## Key source references

Happier (`happier-dev/happier`):
- Machine: `apps/cli/src/api/apiMachine.ts`, `apps/cli/src/api/machine/rpcHandlers.ts`, `packages/protocol/src/rpc.ts`, `packages/protocol/src/spawnSession.ts`, `packages/protocol/src/capabilities.ts`, `apps/ui/sources/sync/ops/machines.ts`.
- Session: `apps/cli/src/api/api.ts:414-492`, `apps/cli/src/api/session/sessionClient.ts`, `packages/protocol/src/sessionMessages/transcriptRawRecordV1.ts`, `apps/cli/src/api/session/acpMessageEnvelope.ts`, `packages/protocol/src/sessions/turns/sessionTurnMutationV1.ts`, `packages/protocol/src/tools/v2/`.
- Crypto: `docs/encryption.md`, `apps/cli/src/api/encryption.ts`, `packages/protocol/src/crypto/`.
- Rules: `docs/protocol.md`, `docs/compatibility.md`, `docs/pending-delivery.md`, `docs/tool-normalization.md`.

kagent (`kagent-dev/kagent` @ 68b2d19):
- `docs/architecture/a2a-gateway.md`, `a2a-transports.md`, `human-in-the-loop.md`, `runtime-and-lifecycle.md`, `sandboxes.md`.
- `proto/kagent/api/v1/sessions.proto`.
- `go/harness/claude/internal/driver/parser.go`, `go/harness/runtime/a2a/executor.go`, `go/api/a2a/tool_activity.go`.
- Relevant PRs and issues: #3345 (git workspace), #3307 (usage), #3759/#3760 (long turns), #3467 (images).
