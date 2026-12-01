# Spike: the Happier daemon in its pod on dc1

- Date: 2026-12-01
- Versions: Happier CLI 0.2.24 (`nixpackages`, input `mypackages`), happiest at `9724373`, k3s on dc1 with
  the addon `happiest` (`~/nixos-config`)
- Test: manual, with the Happier app on the phone (the login and the app need the user)

## Question

Does the Happier daemon run in the daemon pod of `lib.mkK3sManifest` on dc1: login, machine identity after a
restart, and `happiest-launch` as a custom ACP backend that a session from the app uses? (Plan 04, K0-1.)

## Method

Deploy of the addon with `~/nixos-config`. Login without a machine that is logged in: `happier auth request
--json` in the pod, approval in the Happier app on the phone (new account), `happier auth wait` in the pod. Custom
ACP backend in the app (ID and name `happiest`, command `/bin/happiest-launch`). A session from the phone in
`/workspaces/test`. A restart of the daemon pod, and a deploy with a new image.

## Result

| Item | Result |
|------|--------|
| Login onto the PVC `happier-home-sven` | Yes; the container `daemon` waited for it and then started the daemon |
| Custom ACP backend | Yes. The app needs ID, name (lower case) and title; else "ACP catalog settings are invalid". The backend shows in the agent picker as the generic custom ACP icon |
| Session from the phone | Yes: a session pod `hl-sven-…` under gVisor, the stub agent answered `hi` to `echo hi` |
| Prompt of Happier | Happier puts its own text (starts with `#`) before the message; the stub agent now uses the last line |
| Restart of the daemon pod | First failed: `DaemonStopIncompleteError` (`process_identity_unverified`); `daemon.state.json` on the PVC named PID 32, which the new daemon had in its new PID namespace. Fix `9724373`: the entry script deletes the old state. After the next deploy: 0 restarts |
| Machine identity after the restart | The same machine ID (`happier auth status`) |

Not tested here: the resume of a session through the app after a restart of the daemon (`session/load` in a new
pod is tested in the VM test `k3s`).

## Decision

K0-1 is done. Next: K0-3 (the session image with Claude Code and the model through `happiest-proxy`).

## Effect on ADRs and ideas

- ADR-0008: supports the decision. It stays Proposed until K0-3.
