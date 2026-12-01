# ADR-0005: Local checks, and no push by agents

- Status: Accepted
- Date: 2026-12-01

## Context

The project has no remote yet and no CI server. All checks are Nix commands that run on the machine of the
developer (ADR-0004).

## Decision

- All checks run locally: `check` in the devshell (`nix flake check -L`).
- An optional pre-push hook runs the checks (devshell command `install-hooks`).
- Agents commit on `main`. Agents do not push. The user pushes.
- Commit messages follow Conventional Commits and name the tests that ran (`Tested: …`).

## Consequences

- No runner to operate. Developers and agents use the same commands.
- A check that nobody runs does not protect. Thus, agents run the relevant tests before each commit.

## Related ideas

None.
