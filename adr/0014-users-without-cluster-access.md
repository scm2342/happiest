# ADR-0014: Users without cluster access

- Status: Proposed
- Date: 2026-12-02

## Context

Before this ADR, all users share the namespace `happiest` and one Role `happier-daemon`. The Role permits the daemon
of each user to create, read and delete all pods in the namespace. The onboarding (`happiest setup`) needs kubectl
with the rights of an admin: `exec` into the daemon pod, Secrets, a patch of PVs.

The user wants users that have no access to the cluster, and a secure solution for more than one user.

Facts from Happier 0.2.24 (the source of the CLI, 2026-12-02):

- The owner of the Happier account can run commands in the daemon pod: the machine terminal (on by default,
  `HAPPIER_DAEMON_TERMINAL_ENABLED`) and the bash RPC (no switch). Thus the user can read all that the daemon pod
  has: the ServiceAccount token, the files of the proxy, the decrypted secrets.
- A pairing link (or its public key) is a bearer secret. The first account that approves it gets the daemon.
- The account settings have "saved secrets", encrypted end to end. A custom ACP backend can bind a saved secret to an
  environment variable. The daemon decrypts it and gives it to the backend command when a session starts
  (`materializeConfiguredAcpEnvironment`). The "Connected Services" of Happier do not apply to custom backends.
- Keycloak runs on dc1 (`dc1.example.org/kc`, with the operator).

## Decision

1. **The daemon pod belongs to its user. The boundary between users is a namespace.** Each user gets the namespace
   `happiest-<user>` with an own Role, a ResourceQuota and the NetworkPolicies. An admission policy permits the
   daemon to create only session pods: `runtimeClassName: gvisor`, the session ServiceAccount, the session image, no
   Secret volumes, only the PVCs of the namespace.
2. **Identity: Keycloak.** A realm `happiest` with the groups `happiest-users` and `happiest-admins`. The Keycloak
   user name is the happiest user name.
3. **The Claude token and the git credentials come through Happier.** The user saves them as saved secrets in the
   app and binds them to environment variables of the custom backend `happiest`. `happiest-launch` gives them to
   `happiest-proxy` when it registers the session. The session pod does not get them. There are no Secrets
   `claude-oauth-<user>` and `git-<user>`.
4. **A small portal for the first Happier login.** A read-only web page behind Keycloak shows the logged-in user only
   the pairing link (and a QR code) of the own daemon, and the status. It stores no token and has no write access.
   It reads the link from the daemon over the network of the cluster, not with `exec`.
5. **The admin** adds a user (Keycloak and the Nix list; for the instance `happiest-next`, Keycloak only:
   ADR-0019), removes a user (`happiest remove`) and debugs with kubectl. A StorageClass with the reclaim policy `Retain` replaces the patch of the PVs.

The user needs no kubeconfig, no kubectl and no network access to the API of the cluster.

## Consequences

- Good: a user cannot get the data or the tokens of another user, also with a shell in the own daemon pod.
- Good: the admin does not touch the tokens of a user. The tokens go end to end encrypted from the app to the daemon.
- Good: fewer parts in the cluster: no Secrets for each user, no `happiest login claude`.
- Bad: a new component (the portal) and a Keycloak realm.
- Bad: the proxy knows the tokens only after the first session start after a restart of the daemon pod. That is
  sufficient: only sessions use the tokens.
- The delivery of saved secrets to a custom backend works (VM test `happier-secrets`, 2026-12-02). The daemon
  starts the backend command at the first message of a session, not when the session is made; then the variable is
  there. The secret is not in plain text in the logs of Happier or in the data of the server.
- Risk: the Happier server stores the saved secrets (encrypted). The root user of dc1 can read all data of all users.
- The `happiest` CLI becomes a tool of the admin: `status` and `remove` stay; `setup` and `login claude` go away.
- `happiest setup` and the data protection with the patch of the PVs (questions 18 to 22) are superseded.

## Related ideas

- IDEA-0001 (kagent as the runtime): no change. The namespace for each user is also good for kagent.
- IDEA-0003 (egress allowlist): easier. Each namespace can get its own egress policy.
- IDEA-0006 (merge requests through the proxy): no change. The git credentials come from the saved secrets.
- IDEA-0012 (shared grants and token exchange): more difficult. The credentials are personal here; a grant is new.
- IDEA-0014 (OCI images of users): more difficult. The admission policy permits only the session image.
- IDEA-0013 (the inbox in the Happier app): a write path in the portal changes item 4 of the decision.
