# ADR-0003: Nix flake with flake-parts and devshell

- Status: Accepted
- Date: 2026-12-01

## Context

The project needs the same tools for each developer and each agent: Node, shellcheck, gVisor, the checks and the
VM tests. The host runs NixOS.

## Decision

- Use a Nix flake with flake-parts and numtide/devshell. Linux only (`x86_64-linux`).
- The devshell has the commands of the project (`check`, `vm-test`, `smoke-host`, …).
- The caches of the tools are in `.cache/` (ignored by git). Thus, the tools operate in an agent sandbox that
  does not permit writes to `~/.cache` or `~/.npm`.

## Consequences

- One command gives all tools: `nix develop` or direnv.
- Nix sees only the files that git tracks. New files need `git add` before `check`.

## Related ideas

- IDEA-0004 (image from Nix): makes it easier.
