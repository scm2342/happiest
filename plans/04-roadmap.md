# 04 – Roadmap

The target changed on 2026-12-01 from podman on one host (ADR-0007) to k3s on dc1 (ADR-0008).

## Phase 0 – Spikes

| Step | Content | Status |
|------|---------|--------|
| S0-1 | The adapter `claude-agent-acp` on the host: CLAUDE.md, skills, writes, resume, loopback MCP, stdin EOF | Done 2026-11-25 (`spikes/claude-agent-acp-host.md`) |
| S0-2 | The life cycle of a session under gVisor (podman, stub agent): mounts, isolation, MCP, resume, cleanup | Done 2026-12-01 (`spikes/sandbox-vm.md`) |
| K0-1 | The Happier daemon in a pod on dc1: Happier from `nixpackages`, interactive login onto the PVC, machine identity after a restart, `happiest-launch` as a custom ACP backend (with the stub agent) | Done 2026-12-01 (`spikes/happier-on-dc1.md`) |
| K0-2 | `happiest-launch`, `acp-bridge` and `happiest-proxy` (MCP route): a session pod under gVisor, ACP over TCP, cleanup, reap. VM test with k3s and a stub agent | Done 2026-12-01 (`spikes/k3s-vm.md`) |
| K0-3 | The session image from Nix (`claude-code` + `claude-agent-acp`) with the session token as `CLAUDE_CODE_OAUTH_TOKEN` and `happiest-proxy` with the setup token (`happiest login claude`); which paths Claude Code calls; model, resume (ADR-0011) | Done 2026-12-01: tested in the VM with a fake upstream; on dc1 a real session from the web app works, also the MCP tools of Happier (after fix `91e280d`). Open: check the proxy log for refused paths |
| S0-3 | `container-test` (podman, real Claude) | Dropped: the podman backend was deleted (question 15) |

Exit: K0-1 to K0-3 pass. Then ADR-0008 and ADR-0012 can become Accepted.

## Phase 1 – happiest on dc1

- Done 2026-12-02: `lib.mkK3sManifest` and the images; the addon `happiest.nix` in `~/nixos-config`.
- Done 2026-12-02 in the VM tests, not on dc1 yet: the onboarding without cluster access (ADR-0014: the portal, the
  tokens from Happier saved secrets; 02, "Users"). `happiest setup` and `happiest login claude` stay for the admin
  until the portal works on dc1.
- Done 2026-12-02 in the VM test `k3s`: git through `happiest-proxy` (02, "Git"; questions 35 to 37): the hosts
  from Nix, the tokens from saved secrets, the push filter for `happiest/…`; a local git host in the VM.
- Done 2026-12-02 in the VM test `k3s`: environments (02, "Environments"; questions 33 and 34): the `.envrc` of
  the workspace through direnv and `CLAUDE_ENV_FILE`, one Nix store for each user with a builder pod. Later: a
  binary cache (IDEA-0009).
- Done 2026-12-02: metrics of `happiest-proxy` for the VictoriaMetrics of dc1 (02, "Monitoring"). No reaper
  CronJob: the reaper in the proxy is sufficient (02, "Monitoring"). Logs: `kubectl logs` (dc1 has no log store).
- Open, on dc1 (the user): a real session from the phone and the laptop: a prompt, a permission request, an abort,
  a resume after a restart of the daemon pod, the MCP tools of Happier; a `use flake` environment with the network;
  a push to GitLab or GitHub; the proxy log for refused model paths (K0-3).

## Phase 2 – Daily use

- Done 2026-12-03 in the VM test `k3s`: the Claude configuration (02, "Claude configuration"): the manifest option
  `claudeConfig` and `happiest mirror-claude-config` (devshell: `mirror-claude-config`).
- A second user (02, "Users"; ADR-0014), in this order:
  1. Done 2026-12-02: the VM test `happier-secrets` (plan 03) shows that a saved secret of Happier reaches a custom
     backend as an environment variable. It runs a self-hosted Happier server in the VM (no manual test on dc1;
     user, 2026-12-02).
  2. Done 2026-12-02 (VM test `k3s`): a namespace for each user, the admission policy, the StorageClass with
     `Retain`, the quota. Not deployed on dc1 yet.
  3. Done 2026-12-02 for the Claude token (VM test `k3s`): `HAPPIEST_CLAUDE_TOKEN` from a saved secret, through
     the launcher to `happiest-proxy`. The Secret `claude-oauth-<user>` stays as a second source until the onboarding
     without cluster access is built. The git credentials follow with the git route.
  4. Done 2026-12-02 in the VM tests, not on dc1: the Keycloak realm `happiest` and the read-only portal for the
     pairing link (02, "Portal"; questions 30 to 32). Not testable in a VM: the OIDC login through Envoy and
     Keycloak; the first test is on dc1.
- Done 2026-12-03 in the VM test `k3s`: workspaces (02, "Workspaces"; ADR-0015; question 29): one PVC for each
  workspace, `happiest-workspace new|list` in the terminal of the daemon pod, a session pod mounts only its
  workspace, the policy `happiest-daemon-changes`. The check of the MCP tools of Happier found tools that reach other
  sessions: the proxy now permits only a list (02, "MCP"; question 38). Open: question 39 (the Nix builder and the
  workspaces); on dc1: the deploy controller of k3s keeps the added volumes; a command to delete a workspace.
- Done 2026-12-03 in the VM test `k3s`: sync of a workspace with the laptop (Syncthing in the daemon pod,
  `happiest-sync`), as an option. On dc1: the connection through the relays of Syncthing.
- The restriction of egress, with web access through MCP (IDEA-0003, IDEA-0005), when the user wants it. The option
  `sessionEgress = "restricted"` exists.
- Done 2026-12-03 in the VM test `k3s`: limits of the model requests (02, "Limits"), off by default.
- Done 2026-12-03: an update procedure (02, "Updates"), the devshell command `update-adapter`.
- Planned 2026-12-03: deletion (02, "Deletion"; questions 40 to 42), in this order:
  1. `happiest-workspace delete` and the changes to the Role and to the policy `happiest-daemon-changes`.
  2. The trash: the CronJob `happiest-trash`, its policy, `happiest restore-workspace` (admin); the trash of the
     directories of the old PVC.
  3. `happiest-session` (`list`, `delete`, `prune`), the file `.happiest-session.json`, the option
     `sessionRetention`.

- Must (user, 2026-12-03): the build gate in `happiest-proxy` (02, "Build gate"; IDEA-0010; questions 43 to 45,
  48 and 49). The Nix builder of the user sends builds that need `kvm` (NixOS VM tests) to build machines outside
  the cluster. The projects need no change. In this order:
  1. The gate: port 7006 of `happiest-proxy` (the queue, the limits, the metrics), the credentials (the saved secret
     `HAPPIEST_NIXBUILD_TOKEN`, else the Secret `happiest-build-<user>`), the IP of the session pod in the registry,
     the `ssh` program of `happiest-nix` and the entry in `builders` for the workspaces of `buildWorkspaces`, the
     manifest options `buildMachines` and `buildWorkspaces`. VM test `k3s`: a second VM as the build machine with a
     test feature; a workspace on the list builds there, a workspace not on the list does not; no key in the
     builder pod; only the builder reaches port 7006; the queue at the limit.
  2. nixbuild.net as the first machine. On dc1 (the user): the account, the Secret or the saved secret, magrathea
     in `buildWorkspaces`, one full check of magrathea (time and CPU hours).
  3. After one month: questions 46 and 47, and again 48 (all builds out of gVisor).

## Phase 3 – kagent (when IDEA-0001 is promoted)

- The runtime `kagent` behind the launcher (ADR-0009), with the list "kagent fit" of 02.
