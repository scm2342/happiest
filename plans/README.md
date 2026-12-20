# happiest – planning documents

happiest runs Claude Code sessions for Happier in sandboxes, one gVisor container for each session. A work funnel
(06) gives the sessions work, so that they do not wait for answers.

| Document | Subject |
|----------|---------|
| [01-concept.md](01-concept.md) | Problem, goals, non-goals, requirements |
| [02-architecture.md](02-architecture.md) | The wrapper, the container, mounts, auth, MCP, cleanup |
| [03-testing.md](03-testing.md) | Test levels, tests in a sandbox, what each test proves |
| [04-roadmap.md](04-roadmap.md) | Phases and steps |
| [05-open-questions.md](05-open-questions.md) | Decisions that are not yet made |
| [06-work-funnel.md](06-work-funnel.md) | The work funnel: work items, roles, questions that do not block, hooks |
| [07-reference-project-magrathea.md](07-reference-project-magrathea.md) | Magrathea as the second project: needs, fit, gaps |
| [08-first-project-hotblack.md](08-first-project-hotblack.md) | Hotblack as the first project: needs, fit, gaps, the first use |
| [09-single-host-instance.md](09-single-host-instance.md) | The single-host instance: one NixOS host with k3s, happiest and nixda |
| [spikes/](spikes/README.md) | The results of the spikes |

Decisions are in [`../adr/`](../adr/README.md). Ideas for a later time are in [`../ideas/`](../ideas/README.md).
Rules for agents are in [`../AGENTS.md`](../AGENTS.md).

Status: **draft** (2026-12-01).

## Writing rules

All documents in this directory use **ASD-STE100 Simplified Technical English** (ADR-0002):

- Write one topic in each sentence.
- Use a maximum of 20 words in a procedural sentence and 25 words in a descriptive sentence.
- Use the active voice.
- Use the imperative in instructions.
- Use the approved STE words with their approved meanings.
- Technical names (for example, "container", "gVisor", "ACP") and code are permitted.
