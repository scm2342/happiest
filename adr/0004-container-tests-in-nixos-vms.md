# ADR-0004: Container tests in NixOS VMs

- Status: Accepted
- Date: 2026-12-01

## Context

The wrapper needs rootless podman, user namespaces and gVisor. An AI agent in a sandbox (for example, nono)
cannot use them without a weaker sandbox. On 2026-11-25, podman failed in the nono session of the agent: no
access to `/etc/containers`, `/run/user/1000` and `~/.local/share/containers`.

The Nix daemon runs outside the sandbox. It has the features `kvm` and `nixos-test`. magrathea (ADR-0032 there)
runs its network tests in NixOS VMs from a sandboxed session.

## Decision

- All tests that need containers, user namespaces or root run in NixOS VM tests (`nix/tests/`), as a part of
  `check`.
- We do not weaken the sandbox of agents for tests.
- A VM test has no internet access. It uses a stub ACP agent. Tests with the real Claude run on the host:
  `smoke-host` (no container, also in the sandbox) and `container-test` (the user, outside the sandbox).

## Consequences

- Agents can test the container part of the wrapper.
- A VM test does not prove that Claude Code operates under gVisor. `container-test` must prove it.
- The test log is the only output of a VM test. Tests must print enough diagnostic data.

## Related ideas

- IDEA-0004 (image from Nix): makes it easier. A VM test could then use the real image.
