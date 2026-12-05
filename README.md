# happiest

Sandboxed Claude Code sessions for [Happier](https://happier.dev) on the k3s cluster of dc1: the Happier daemon
runs in the cluster, and each session runs in its own gVisor pod with no credential; the model, git and the MCP
servers of Happier are reached through `happiest-proxy`, which holds the credentials. You control the sessions
from more than one device. The agent continues to work when you are offline. kagent can become the runtime later.

```
daemon pod: happier ──spawn──▶ happiest-launch ──k8s API──▶ session pod (gVisor): acp-bridge ⇄ adapter ⇄ claude
            happiest-proxy ◀── model, git, MCP ────────────────┘     ▲
                  └──▶ Anthropic, git hosts      ACP over TCP ───────┘
```

## Status

**Early. Not ready for use.** Phase 1 and most of phase 2 are built and tested in VMs, not yet on dc1; refer to `plans/04-roadmap.md`. The Claude Code image and the
token handling are built and tested in a VM, but no real Claude session has run on dc1 yet.

| Part | Status |
|------|--------|
| Adapter `claude-agent-acp` 0.112.0 on the host: CLAUDE.md, skills, file writes, `session/load` in a new process, a loopback MCP server, subscription login | Tested 2026-11-25 (`plans/spikes/claude-agent-acp-host.md`) |
| Session life cycle under gVisor (mounts, isolation, loopback MCP, resume, cleanup), with podman and a stub agent | Tested 2026-12-01 in a NixOS VM (`plans/spikes/sandbox-vm.md`); the podman backend is deleted |
| Launcher, bridge, proxy (Go) and `lib.mkK3sManifest`: session pods under gVisor, ACP over TCP, MCP route, volumes, resume, NetworkPolicies, cleanup and reaper; with a stub agent | Tested 2026-12-01 in a NixOS VM with k3s (`check`, `plans/spikes/k3s-vm.md`) |
| The Happier daemon in its pod on dc1: login, custom backend, a session from the phone (stub agent), restart | Tested 2026-12-01 on dc1 (`plans/spikes/happier-on-dc1.md`) |
| Claude Code with your subscription (setup token) through `happiest-proxy`, with the MCP tools of Happier | Works on dc1 (the user, web app, 2026-12-01); the proxy log is not checked yet (K0-3) |
| A namespace for each user, an admission policy for the pods of a daemon, the StorageClass with `Retain`, quotas (ADR-0014) | Tested 2026-12-02 in the VM with two users; not deployed on dc1 |
| A saved secret of Happier reaches the launcher (the way for the tokens without cluster access, ADR-0014) | Tested 2026-12-02 in a VM with a self-hosted Happier server |
| The portal for users without cluster access (Keycloak realm `happiest`, the pairing link of the own daemon, ADR-0014) | Tested 2026-12-02 in VMs without Envoy and Keycloak; the OIDC login is not tested yet |
| Git through `happiest-proxy` (GitHub, GitLab, Gitea): the token from a saved secret, the push filter for `happiest/…` branches | Tested 2026-12-02 in the VM with a local git host; not on dc1 |
| Environments: the `.envrc` of a repository (direnv, for example a Nix devShell), one Nix store for each user with a builder pod | Tested 2026-12-02 in the VM (offline build); not on dc1 |
| Metrics of `happiest-proxy` for the VictoriaMetrics of dc1 | Tested 2026-12-02 in the VM; the scrape on dc1 is not set up |
| Workspaces: one volume for each workspace, a session sees only its workspace (`happiest-workspace new`, ADR-0015) | Tested 2026-12-03 in the VM; not on dc1 |
| Sync of a workspace with your laptop through Syncthing (`happiest-sync`) | Tested 2026-12-03 in the VM (direct connection); the relays on dc1 not yet |
| Only the safe MCP tools of Happier (`change_title`) for an agent; the others reach other sessions (question 38) | Tested 2026-12-03 in the VM |
| Your skills, agents, commands and `CLAUDE.md` in the sessions (Nix option `claudeConfig`, `happiest mirror-claude-config`) | Tested 2026-12-03 in the VM |
| Limits of model requests for each session and day (off by default) | Tested 2026-12-03 in the VM |
| `happiest setup`, `status`, `logout`, `remove` (the onboarding and the reverse, from the laptop) | Unit tests with a fake cluster; `remove` and the data protection (`Retain`) tested in the VM; **not tested on dc1** |

## Use

**New user?** Follow the step-by-step guide: [docs/user-guide.md](docs/user-guide.md) (from no Happier account to
the first session; you need no access to the cluster).

The rest of this section is for the admin and for development.

The design is in `plans/02-architecture.md`. The open decisions are in `plans/05-open-questions.md`.

```sh
nix develop            # or: direnv allow
check                  # all offline checks and VM tests
```

On dc1 (the addon `happiest` in `~/nixos-config`), after the deploy, on your laptop, outside an agent sandbox:

```sh
export KUBECONFIG=~/nixos-config/dc1.yaml
# in the devshell of this checkout: happiest setup (the same CLI, kubectl included; --user only with more users)
nix run ~/temp/happiest#happiest -- setup --user sven    # Happier login, Claude login, backend values
nix run ~/temp/happiest#happiest -- status --user sven
nix run ~/temp/happiest#happiest -- logout --user sven   # or: logout happier | logout claude; the data stays
nix run ~/temp/happiest#happiest -- remove --user sven   # everything, also the data (asks first)
```

The second instance `happiest-next` (the work funnel, plan 06; the addon `happiest-next` in `~/nixos-config`).
With provisioning (ADR-0019, the manifest option `provision.enable`), a member of the Keycloak group `happiest-users`
gets the daemon at the first login in the portal `/happiest-next`: the admin only adds the user in Keycloak. Without
it, or for a user of its Nix list: the same commands with `--namespace-prefix happiest-next`; without the flag they
act on the instance `happiest`:

```sh
nix run ~/temp/happiest#happiest -- setup  --namespace-prefix happiest-next --user sven
nix run ~/temp/happiest#happiest -- status --namespace-prefix happiest-next --user sven
nix run ~/temp/happiest#happiest -- remove --namespace-prefix happiest-next --user <user>   # no automatic removal
```

The steps for the user, also the backends of the roles: [docs/user-guide.md](docs/user-guide.md), section "The work
funnel".

## Repository

Rules for agents and humans: `AGENTS.md`. Plans: `plans/`. Decisions: `adr/`. Ideas: `ideas/`.
