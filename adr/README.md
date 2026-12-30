# Architecture Decision Records

Each important decision has an ADR. Refer to ADR-0001 for the rules. Use `template.md` for new ADRs.

| ADR | Title | Status |
|-----|-------|--------|
| [ADR-0001](0001-record-architecture-decisions.md) | Record architecture decisions | Accepted |
| [ADR-0002](0002-asd-ste100-for-documentation.md) | ASD-STE100 for documentation | Accepted |
| [ADR-0003](0003-nix-flake-with-flake-parts-and-devshell.md) | Nix flake with flake-parts and devshell | Accepted |
| [ADR-0004](0004-container-tests-in-nixos-vms.md) | Container tests in NixOS VMs | Accepted |
| [ADR-0005](0005-local-checks-and-no-push-by-agents.md) | Local checks, and no push by agents | Accepted |
| [ADR-0006](0006-ideas-register.md) | Ideas register | Accepted |
| [ADR-0007](0007-one-gvisor-container-for-each-session-as-a-custom-acp-backend.md) | One gVisor container for each session, as a custom ACP backend | Superseded by ADR-0008 |
| [ADR-0008](0008-kubernetes-on-dc1-with-the-agent-platform-pattern.md) | Kubernetes on dc1, with the pattern of the agent platform | Proposed |
| [ADR-0009](0009-keep-the-way-to-kagent-open.md) | Keep the way to kagent open | Accepted |
| [ADR-0010](0010-go-for-the-software-of-happiest.md) | Go for the software of happiest | Accepted |
| [ADR-0011](0011-claude-code-with-the-subscription-of-the-user.md) | Claude Code with the subscription of the user | Superseded by ADR-0017 |
| [ADR-0012](0012-one-happiest-proxy-for-each-user.md) | One happiest-proxy for each user | Proposed |
| [ADR-0013](0013-design-priorities.md) | Design priorities | Accepted |
| [ADR-0014](0014-users-without-cluster-access.md) | Users without cluster access | Proposed |
| [ADR-0015](0015-workspaces.md) | Workspaces: one PVC for each workspace, an agent sees only its workspace | Proposed |
| [ADR-0016](0016-work-funnel.md) | A work funnel: agents do not wait for answers | Proposed |
| [ADR-0017](0017-the-model-credential-of-a-session.md) | The model credential of a session: the subscription or an API key | Superseded by ADR-0018 |
| [ADR-0018](0018-the-model-credential-subscription-by-default.md) | The model credential of a session: the subscription by default, an API key as a setting | Accepted |
| [ADR-0019](0019-users-at-the-first-portal-login.md) | The parts of a user come at the first portal login (instance happiest-next) | Proposed |
| [ADR-0020](0020-the-push-of-an-approved-release.md) | A session can push an approved release onto its release branch | Accepted |
