# Spike: the wrapper with rootless podman and gVisor

- Date: 2026-12-01
- Versions: nixpkgs nixos-26.05 (podman, gVisor 20251110.0 as packaged there), kernel of the VM 6.18.65
- Test: `vm-test sandbox` (`nix/tests/sandbox.nix`); deleted with the podman backend on 2026-12-01 (question 15),
  last state in commit `e684daa`

## Question

Does the wrapper operate with rootless podman and the runtime `runsc`: the user namespace `keep-id`, the mounts,
the MCP server on the loopback of the host, the isolation of the home directory, resume, and the cleanup?

## Method

A NixOS VM with `virtualisation.podman.extraRuntimes = [ pkgs.runc pkgs.gvisor ]` and a normal user `alice`. The
wrapper package, a stub ACP agent (`test/stub-agent.mjs`) in an image from `dockerTools`, the ACP client and the
loopback MCP server of `test/`. The same steps with `runc` (baseline) and `runsc`. A canary file in `~/.ssh`.

## Result

All 32 assertions passed with `runc` and `runsc`.

| Item | runsc |
|------|-------|
| Kernel in the container | `Linux version 4.4.0 #1 SMP Sun Jan 10 15:06:54 PST 2016` (gVisor); the host: 6.18.65 |
| Write into the workspace | Yes; the file belongs to `alice` on the host |
| `~/.ssh/id_test` of the host | `ENOENT`; `ls /home/alice` shows only `ws` (the workspace) |
| Seeded skill, API key in the environment, `id` | Yes; `1000:100` |
| MCP on `127.0.0.1` of the host (pasta `-T auto`, `runsc --network=host`) | Yes: `HOSTWORD-99` |
| `session/load` in a new container | Yes: the history of the first container |
| SIGTERM | Exit code 143 after 256 ms (runc: 377 ms); container removed |
| SIGKILL of the wrapper | The container stays while stdin is open. It goes when the pipe closes |
| `--reap` | Removes the orphan |

More facts:

- The wrapper mounts the `/nix/store` of the host over the `/nix/store` of the image. Thus, a store path in an
  image from Nix is not visible in the container. The stub is in `/app`.
- The SIGTERM time (256 to 377 ms in the VM) is close enough to the grace of Happier (approximately 1 s) to watch.

## Decision

The container part of ADR-0007 operates under gVisor. ADR-0007 stays Proposed until S0-3 (`container-test` with the
real adapter and Claude) and question 1.

## Effect on ADRs and ideas

- ADR-0007: supports the decision.
- IDEA-0004 (image from Nix): the `/nix/store` mount hides the store of the image. The idea must change the mount
  or put the files outside `/nix/store`.
