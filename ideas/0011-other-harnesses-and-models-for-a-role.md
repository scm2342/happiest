# IDEA-0011: Other harnesses and models for a role

- Status: New
- Date: 2026-12-05
- Related ADRs: ADR-0017 (prevents it now: only Claude Code; it supersedes ADR-0011), ADR-0012 (makes it easier:
  the proxy holds the credentials), ADR-0016 (a role can get a field for the harness)

## Idea

Let a role of the work funnel (06) use a harness other than Claude Code, and a model of another provider: for
example a verifier on OpenCode or Pi with a model from OpenRouter, and a fallback role for the implementer.

- A second session image, or a second adapter in the session image, for a harness that speaks ACP.
- A second upstream for the route `/model` of `happiest-proxy`, with the key of the user from a saved secret.
- A second backend entry in Happier for the role.

## Reason

- A verifier with another model finds other errors than the model that wrote the code.
- The work continues when the user reaches the weekly limit of the Claude subscription.
- The funnel specification (06) wants a second harness as the proof that the design is neutral.

## Notes

- ADR-0017 is Accepted: this needs a new ADR that supersedes it.
- The hooks of 06 are hooks of Claude Code. Another harness needs its own stop event, or the dispatcher (06).
- Until a new ADR replaces ADR-0017, a verifier can be Claude Code with another model of Anthropic and its own
  brief.
- Question 56 of 05.
