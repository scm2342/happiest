<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/logo/happiest-logo-dark.svg">
    <img src="docs/logo/happiest-logo.svg" alt="happiest" width="420">
  </picture>
</p>

# happiest

> [!CAUTION]
> happiest is work in progress. It is in a "works on my machine" state.
>
> - One person tests it, on one host, with one project.
> - The configuration, the commands and the documents can change without a notice.
> - The agents run with your Claude subscription and your git tokens. A mistake in the setup can cost money or
>   change your repositories. Use tokens with a small scope.
> - The isolation of the sessions is not reviewed by a second person. Do not use it for code that you do not trust.
> - There is no warranty (refer to the [licenses](#license)).

Sandboxed Claude Code sessions for [Happier](https://happier.dev) on a k3s cluster: the Happier daemon runs in
the cluster, and each session runs in its own gVisor pod with no credential; the model, git and the MCP servers of
Happier are reached through `happiest-proxy`, which holds the credentials. You control the sessions from more than
one device. The agent continues to work when you are offline. kagent can become the runtime later.

```
daemon pod: happier ──spawn──▶ happiest-launch ──k8s API──▶ session pod (gVisor): acp-bridge ⇄ adapter ⇄ claude
            happiest-proxy ◀── model, git, MCP ────────────────┘     ▲
                  └──▶ Anthropic, git hosts      ACP over TCP ───────┘
```

## Status

**Early. Not ready for use.** The parts in the table are built and tested in NixOS VM tests (`check`). The first
development ran on a k3s cluster with more than one user; the documents name that cluster `dc1` (not its real
name), and it is not in use any more. Since 2026-12-20 happiest runs on one NixOS host with one user (plan 09): real
Claude sessions work there, also the Nix builds of a session. The work funnel (plan 06) is built, but it did not
run with a real model yet. The roadmap is `plans/04-roadmap.md`.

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
| The MCP tools of Happier for an agent, each with a check in `happiest-proxy`: no target with a role of the work funnel, a new session only with the backend `happiest`, without the environment of the caller, and not in a project (questions 38, 69 and 80) | Tested 2026-12-06 in the VM; not on dc1 |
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

There are two ways to install happiest:

- One NixOS host with k3s: the NixOS module `nixosModules.default` (the options `services.happiest`,
  `nix/module.nix`; plan 09). It adds gVisor to k3s and applies the manifest and the images.
- A cluster with its own way to apply manifests: `lib.mkK3sManifest` and the image packages (plan 02, "Delivery").

The users of an instance are a list in the settings (`users`). On a cluster with the portal (Keycloak, ADR-0014), a
new user does not need the admin on the command line: the user connects the daemon in the portal and gives the
Claude token as a Happier saved secret ([docs/user-guide.md](docs/user-guide.md)). An instance with the provisioner
(ADR-0019) makes the daemon of a user at the first login in the portal.

The `happiest` CLI is the tool of the admin. It needs `kubectl` access to the cluster, outside an agent sandbox. For
an instance with another name, give `--namespace-prefix <instance>` to each command.

```sh
nix run .#happiest -- setup --user <user>    # Happier login, Claude login, the values of the backend
nix run .#happiest -- status --user <user>   # the state of the daemon of a user
nix run .#happiest -- remove --user <user>   # everything, also the data (asks first); the only removal
nix run .#happiest -- logout --user <user>   # or: logout happier | logout claude; the data stays
```

With the portal, `happiest setup` is only a fallback (ADR-0014). Without the portal, it is the way to connect the
daemon: the Happier login, a Claude token as the Secret `claude-oauth-<user>`, the values of the backend.

The steps for the user: [docs/user-guide.md](docs/user-guide.md). The daemon makes the one backend entry `happiest`
in the Happier account itself (question 81); the work funnel gives each session its role (question 80).

## Repository

Rules for agents and humans: `AGENTS.md`. Plans: `plans/`. Decisions: `adr/`. Ideas: `ideas/`.
The logo: [docs/logo](docs/logo/README.md).

## License

happiest has the license "MIT OR Apache-2.0": you select the [MIT License](LICENSE-MIT) or the
[Apache License 2.0](LICENSE-APACHE).
