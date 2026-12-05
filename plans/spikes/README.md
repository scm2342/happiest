# Spikes

A spike answers one question with a small test. Use `template.md`. Pinned versions are in each spike.

| Spike | Question | Result |
|-------|----------|--------|
| [claude-agent-acp-host](claude-agent-acp-host.md) | Does `claude-agent-acp` give the functions that ADR-0007 needs, on the host? | Yes, all six |
| [sandbox-vm](sandbox-vm.md) | Does the wrapper operate with rootless podman and gVisor? | Yes, 32 of 32 assertions |
| [k3s-vm](k3s-vm.md) | Do the launcher, the bridge and the proxy operate on k3s with gVisor? | Yes, 24 of 24 assertions |
| [happier-on-dc1](happier-on-dc1.md) | Does the Happier daemon run in its pod on dc1 with the custom backend? | Yes, after one fix (stale daemon state) |
| [happier-dispatch](happier-dispatch.md) | Can the dispatcher of the work funnel start, address, wake and notify sessions with the Happier CLI (F0-3)? | Yes, with two open points: no CLI command for the ID of a backend entry; a session whose backend ended needs `session stop`, then `send` |
| [claude-hooks](claude-hooks.md) | Do the SessionStart and Stop hooks operate under the adapter, also from the managed settings (F0-1, F0-2)? | Yes, in a VM with a fake model. Exit code 2 of a Stop hook blocks; the permission mode `auto` refuses tools behind a proxy |
