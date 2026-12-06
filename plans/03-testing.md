# 03 – Testing

## Test levels

| Level | Command | Where | Proves |
|-------|---------|-------|--------|
| Static | `check` (`gofmt`, `golangci-lint`, `shellcheck`) | Nix sandbox | Format and lint (configuration `.golangci.yml`, as magrathea) |
| Unit | `check` (`go-test`: `go vet` and `go test` in the package) | Nix sandbox | Session names, the ACP rewrite, the k8s runtime with a fake API, the proxy (registry, MCP route and its tool list, reaper, git route and push filter, model limits), the metrics, the workspaces (names, the volume of a directory, the PVC and the patches), the Claude configuration (ConfigMap, copy), the Nix forwarder, the bridge, the launcher (git configuration, the Nix store only with the marker) |
| VM (k3s) | `check`, `vm-test k3s` (`nix/tests/k3s.nix`, plan 04 K0-2) | NixOS VM with k3s, its airgap images (CoreDNS, local-path) and the gVisor RuntimeClass | The real manifest (`lib.mkK3sManifest`, test images, the daemon container idles); session pods under gVisor; ACP over TCP; the MCP route; the NetworkPolicies; resume; probes; cleanup on SIGTERM; reap after SIGKILL and after a new daemon pod; `Retain` (StorageClass) and `happiest remove`; two users: a namespace for each user, the admission policy refuses pods of the daemon without gVisor, with a Secret volume, another image, another PVC or a token; no access of the daemon to Secrets or to the namespace of another user (ADR-0014); the Claude token from the registration; the portal (without Envoy and Keycloak): it reaches only the pairing port, nothing else reaches the pairing port or the portal, 401 without token; environments: the Nix builder fills the store of the user with the closure of the session image, a session pod mounts it read-only (the policy refuses it read-write), a `.envrc` builds a tool through the builder and a Bash command gets it through `CLAUDE_ENV_FILE`, a `.envrc` that fails and a workspace without `.envrc` do not stop the session; git: a clone and a push to `happiest/…` through the proxy with the token of a saved secret, the push filter refuses `main` and a tag, a clear message without a token, the token is not in the session pod; the metrics; only the session pods reach the builder, only `monitoring` the metrics port; MCP: a tool that is not in the list is refused and not listed; the Claude configuration of Nix (a skill) in the session; the limit of model requests of a session; workspaces: `happiest-workspace new` makes the PVC, the daemon pod and the builder mount it, a session sees only its workspace (also a directory of the old PVC), the policy refuses wrong PVCs and wrong changes of the Deployments, a new apply of the manifest keeps the volume, `happiest remove` deletes the workspace too; Syncthing: a laptop (Syncthing on the VM) gets the files of a shared workspace without `.git`, and its files come back; the portal port shows the device ID; other pods cannot reach Syncthing |
| VM (Happier saved secrets) | `check`, `vm-test happier-secrets` (`nix/tests/happier-secrets.nix`) | NixOS VM with the self-hosted Happier server 0.2.25 (light, SQLite; `nix/happier-server.nix`, unpatched Bun binaries through nix-ld), the CLI 0.2.24; `setup.mjs` makes the account and the settings without the app | A saved secret reaches a custom ACP backend as an environment variable (a hash only); the secret is not in plain text in the logs, the Happier home and the data of the server (ADR-0014); the start script of a new daemon publishes only the pairing links and starts after the approval |
| VM (k3s auto-deploy) | `check`, `vm-test k3s-prune` (`nix/tests/k3s-prune.nix`) | NixOS VM with k3s, manifests in the auto-deploy directory (as dc1) | Records (no failure) what k3s does with objects that go away from a manifest file (2026-12-01: deleted, also PVCs) and with a file that goes away (not deleted) |
| Manifest | `check` (`manifest`) | Nix sandbox | The kinds of the objects, no Secret, no token value, `imagePullPolicy: Never`, `runtimeClassName: gvisor` for session pods (as in agentbot) |
| dc1 | manual (plan 04, Phase 1) | dc1 | The real gateway, Claude, the Happier relay |
| Host smoke | `smoke-host` | Host, also in nono | The real adapter with the login of the user: CLAUDE.md, skills, writes, MCP, resume. Uses Claude turns |
| Happier | manual (plan 04, Phase 1) | Host with the Happier daemon | A real session: approvals, abort, resume after a daemon restart |

## Tests in a sandbox (AI agents)

An agent can run in a sandbox (for example, nono) that does not permit podman, user namespaces or `/dev/kvm`. Do
not weaken the sandbox for tests (ADR-0004). The Nix daemon runs outside the sandbox and runs the VM tests.

A VM test cannot reach the internet. Thus, it uses a stub ACP agent, not Claude. The real adapter is tested by
`smoke-host` (no container) and on dc1 (K0-3).

## Test tools

Go programs in `cmd/` (ADR-0010), in the test images and in `.cache/bin` (`smoke-host` builds them):

- `acp-smoke`: a minimal ACP client. It sends `initialize`, `session/new` or `session/load`, and the prompts. It
  answers permission requests (`--allow`) and prints one JSON summary. It stops at once when the agent exits.
- `stub-agent`: an ACP agent without a model. Each prompt is a command (`echo`, `read`, `write`, `ls`, `kernel`,
  `id`, `env`, `connect`, `mcp`, `history`); the reply is the result. It keeps its sessions in
  `$CLAUDE_CONFIG_DIR`, as Claude Code does.
- `mcp-test-server`: an MCP server (HTTP, JSON responses) with the tools `get_host_word` (not a tool of Happier: the
  proxy refuses it), `session_status_get` and `session_spawn_new` (it returns its arguments: the VM test sees which
  fields the proxy removed). It is a stand-in for the MCP server of Happier.
- `fake-anthropic`: a stand-in for `api.anthropic.com` in the VM test. It answers 200 only for the expected setup
  token. The stub agent has the command `model [PATH]`, which calls `$ANTHROPIC_BASE_URL` as Claude Code does.
- `test/smoke-host.sh`: the host smoke test with the real adapter.

The Node versions of the first three were deleted on 2026-12-01 (ADR-0010).

## Commit messages

Write the tests that ran into the commit message, for example `Tested: check, smoke-host.`
