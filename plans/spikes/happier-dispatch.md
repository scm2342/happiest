# Spike: happier-dispatch (F0-3)

- Date: 2026-12-05
- Versions: Happier CLI 0.2.24 and the self-hosted Happier server (light flavor) of the flake; the stub agent of
  this repository
- Test: `nix build -L .#checks.x86_64-linux.happier-dispatch` (`nix/tests/happier-dispatch.nix`)

## Question

Can the dispatcher of the work funnel (06, "The dispatcher") start, address, wake and notify sessions with the
Happier CLI, and does the role of a backend entry reach the backend?

## Method

- A NixOS VM runs the Happier server and the Happier daemon of one account. The script `setup.mjs` of the VM test
  `happier-secrets` makes the account and the settings without the app. It writes one custom ACP backend
  `roletest`: the literal variable `HAPPIEST_FUNNEL_ROLE=implementer`, a saved secret, and "Supports session
  resume" on (as the entry `happiest` on dc1, 02).
- The backend command writes one line for each start to a log: the PID, `HAPPIER_SESSION_ID`, the role, the
  variable `HAPPIEST_FUNNEL_STARTER`, and a hash of the secret. Then it runs the stub agent.
- The stub agent got two additions: a trace of each ACP message (`STUB_AGENT_TRACE`), and a command `permit` that
  sends `session/request_permission` and records the answer.
- The test runs the CLI commands of the dispatcher and prints one line `RESULT Qn` for each question.
- No phone, no app, no dc1. The push of `happier notify` cannot be seen in a VM.

## Result

| # | Question | Result |
|---|----------|--------|
| 1 | A fixed variable of a backend entry reaches the backend | Yes. The catalog has literal values (`{"t": "literal", "v": "…"}`) beside saved secrets. The backend got `role=implementer` and the saved secret, also in a session that the CLI started |
| 2 | The ID of a backend entry from the CLI | No CLI command lists the custom ACP backends. `happier session actions execute <session> agents.backends.list` lists only the built-in agents. The ID is a field of the account settings (`acpCatalogSettingsV1`); `--backend acpBackend:<ID>` selects the entry |
| 3 | `--env` of `session create` | A variable that the entry does not set reaches the backend (`HAPPIEST_FUNNEL_STARTER=dispatcher`). A variable that the entry sets is not changed: `--env HAPPIEST_FUNNEL_ROLE=verifier` gave `role=implementer` |
| 4 | `--tag` | `send <tag>` and `wait <tag>` operate. Tags are not unique: a second session with the same tag was made. Then `send <tag>` refused with exit code 1, and no session got the message |
| 5 | `--permission-mode yolo` | The permission request of the backend was approved without a person (`PERMIT allow`). In the default mode nobody answered; the stub agent stopped waiting after 20 s, and Happier withdrew the request (`inactive_turn`) |
| 6 | `send` to a session whose turn ended | Yes. The same backend process got the prompt |
| 7 | A backend that stopped | See below |
| 8 | `session wait` | Returns with exit code 0 when the turn ends (1.4 s for the stub agent) |
| 9 | `happier notify -t T -p P` | Exit code 0 ("Push notification sent successfully"). The push itself cannot be seen in a VM |

Question 7 in detail (the backend process ends while Happier runs the session, as when a session pod ends):

- Happier does not see that the backend ended. The session stays `active`.
- A `send` succeeds, but no backend gets the message. The message stays in the queue as "blocked".
- `happier resume <id> --background` answers "Session is running in the background" and does nothing.
- After `happier session stop <id>` the session is `active: false`. A `send` then starts a new runner and a new
  backend. The backend gets `initialize`, `session/load` with the same ACP session ID, and `session/prompt`.
- Without "Supports session resume" in the entry, this fails: "Resume is not supported for configured ACP backend".
- A message that was sent while the backend was gone can block the queue after the restart: the new runner
  delivered one message and deferred the next one (`waiting_for_predecessor`).
- The clean sequence operates (case Q7b): the backend ends, the dispatcher runs `session stop` at once and sends
  nothing before it. Then a `send` starts a new backend with `session/load`, and a second `send` also arrives.

## Decision

- The design of 06 for the role holds: the entry of a role sets `HAPPIEST_FUNNEL_ROLE`, and neither `--env` nor
  (by the same code path, not tested) the environment of a spawn call can change it.
- `HAPPIEST_FUNNEL_STARTER` with `--env` operates, as 06 says.
- The permission mode `yolo` operates for the sessions of the dispatcher (question 70).
- `notify`, `send`, `wait` and tags operate. The dispatcher must not use a tag as the only address: tags are not
  unique. It uses the session ID from the output of `session create --json`.
- Open points, decided by the agent on 2026-12-05 as technical defaults and written into 06, "The dispatcher":
  1. **The ID of a backend entry.** No CLI command gives it. The user must copy it into the configuration of the
     project, or the dispatcher reads the account settings with internal functions of the Happier CLI (as
     `setup.mjs` does; such functions change with each Happier version). Also not verified: whether the app shows
     the ID.
  2. **A session pod that ends.** Happier does not notice it. 06 says that the dispatcher "sends a message to a
     registered session that stopped". That does not wake a session whose backend ended. The sequence that
     operates: `happier session stop <id>` first, then `send`; nothing is sent to the session before the stop. The
     dispatcher learns from the proxy that the registration of the session went away (06, "Leases"). Also to
     examine: the launcher could end in a way that Happier sees.
  Decisions: 1. the user selects the ID when the user makes the entry (02, "Onboarding"); thus a fixed pattern
  `happiest-<role>`, no reading of the account settings. 2. the dispatcher runs `session stop` when the proxy
  reports that the registration went away, then `send`. 3. the entry `happiest` sets the variable to an empty
  value (to check in step F2).
  3. **A defence in depth for question 69.** An entry that sets a variable protects it from `--env`. The entry
     `happiest` (no role) could set `HAPPIEST_FUNNEL_ROLE` to an empty value. Then a caller cannot set it, also
     if the proxy does not remove the variables. To check: an empty literal is valid in the catalog.

## Effect on ADRs and ideas

- ADR-0016 (Proposed): the spike F0-3 passes for the questions 1, 3, 4 (with the note on tags), 5, 6, 7 (with the
  sequence stop, then send), 8 and 9. Question 2 and the sequence of question 7 changed 06 (above).
- No idea changes.
