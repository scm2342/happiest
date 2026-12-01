# Spike: the launcher, the bridge and the proxy on k3s with gVisor

- Date: 2026-12-01
- Versions: nixpkgs nixos-26.05 (k3s 1.35.10+k3s1 with its airgap images, gVisor 20251110.0), Go 1.26.10
- Test: `vm-test k3s` (`nix/tests/k3s.nix`), a part of `check`

## Question

Do `happiest-launch`, `acp-bridge` and `happiest-proxy` (plan 02) operate on k3s with gVisor, with the real manifest
(`lib.mkK3sManifest`): session pods, ACP over TCP, the MCP route, the volumes, resume, the NetworkPolicies, the
cleanup? (Plan 04, K0-2.)

## Method

A NixOS VM with k3s, its airgap images (CoreDNS, local-path, pause), gVisor as a containerd runtime (as
`~/nixos-config` `gvisor.nix`) and the RuntimeClass `gvisor`. The manifest of `lib.mkK3sManifest` with test
images: the container `daemon` idles (Happier needs the network), the container `proxy` runs `happiest-proxy` (reaper
2 s, grace 5 s). The test starts `happiest-launch` in the container `daemon` through `acp-smoke`, as the Happier
daemon will; the session image runs `acp-bridge` and `stub-agent`. An "intruder" pod without the labels of
happiest checks the NetworkPolicies.

## Result

All 24 assertions passed (`check` of 2026-12-01; the VM test takes about 2.5 minutes).

| Item | Result |
|------|--------|
| PVCs through local-path | three bound |
| Session pod kernel | `Linux version 4.4.0 …` (gVisor) |
| Write into `/workspaces/p1` in the session pod | the daemon pod sees it at the same path |
| uid and gid in the session pod | `1000:1000`; no service account token |
| MCP server on `127.0.0.1` of the daemon pod, through `/mcp/<key>/<port>` of the proxy | `HOSTWORD-99` |
| `session/load` in a new pod | the history of the first pod (configuration directory on the PVC) |
| Capability probe (no session ID) | works; its pod goes |
| NetworkPolicy | an other pod reaches neither a session pod nor the proxy; the session reaches its proxy |
| SIGTERM of the launcher | the pod is gone after 0.3 to 0.6 s (Happier sends SIGKILL after about 1 s) |
| SIGKILL of the launcher | the reaper deletes the pod (the registration ends with the socket) |
| New daemon pod (`rollout restart`) | the reaper of the new pod deletes the session pods of the old one |

More facts:

- A TCP readiness probe on port 7000 would use the one connection of `acp-bridge`. The bridge serves `GET /ready` on
  port 7002 instead. For the same reason, a NetworkPolicy check on port 7000 is not possible while the launcher is
  connected; the test uses port 7002.
- The NetworkPolicy controller of k3s admits the IP of a new pod only after some time. In one run, the first
  requests of the session pod to `happiest-proxy` were refused (the run before passed). Fix: `acp-bridge` is ready
  only when `$HAPPIEST_PROXY_URL/healthz` answers once; thus the launcher connects only when the session can reach the
  proxy. A unit test covers the readiness gate.
- The kubelet makes a missing `subPath` directory as root. The launcher makes the configuration directory of the
  session first (`HAPPIEST_CLAUDE_ROOT`).

## Decision

K0-2 is done. The design of plan 02 operates on k3s with gVisor. Next: K0-1 (Happier in the daemon pod on dc1) and
K0-3 (the session image with Claude Code).

## Effect on ADRs and ideas

- ADR-0008, ADR-0012: support the decision. They stay Proposed until K0-1 and K0-3.
- ADR-0009: the runtime seam exists (`internal/runtime`, `internal/runtime/k8spod`).
