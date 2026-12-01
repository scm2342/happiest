# ADR-0013: Design priorities

- Status: Accepted
- Date: 2026-12-01

## Context

happiest exists to isolate coding agents (01), but it must also be easy to use from more than one device. The two
can conflict, for example with open egress (question 13) or git push from a session (question 12). Question 9
asked for a default order.

## Decision

The user decided (2026-12-01): isolation and security, and ease of use, have equal priority. There is no default
order.

- When a design step finds a conflict between them, the agent does not decide it. It writes the conflict into
  `plans/05-open-questions.md`, with the options, the risk of each option and a recommendation, and asks the user.
- Each decision of such a conflict is recorded with its risk (in the plans, or in an ADR if it is important).
- Small technical defaults without such a conflict stay with the agent (AGENTS.md, "Open questions").

## Consequences

- More questions to the user; no silent trade-off in either direction.
- The decisions of 2026-12-01 that weaken the sandbox (question 13: open egress) or add ease of use (question 12:
  push) are already decided by the user in this way.

## Related ideas

None.
