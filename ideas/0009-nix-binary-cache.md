# IDEA-0009: A Nix binary cache on dc1 (niks3 on SeaweedFS)

- Status: New
- Date: 2026-12-02
- Related ADRs: ADR-0014 (the boundary between users), ADR-0015 (workspaces)

## Idea

A Nix binary cache on dc1 for the environments of the workspaces (02, "Environments"):

- [niks3](https://github.com/Mic92/niks3): a small server in Go. It gives presigned upload URLs, keeps the
  references in PostgreSQL and does the garbage collection. Clients read the cache directly from S3, or through the
  read proxy of niks3 for a private bucket. niks3 signs with an Ed25519 key. There is a Helm chart; pods can push
  with the token of their ServiceAccount.
- SeaweedFS as the S3 store (user, 2026-12-02).
- PostgreSQL from CloudNativePG, which dc1 has already (Keycloak uses it).
- The session pods read the cache through `happiest-proxy` (for example a route `/nix-cache`), not directly. The
  `nix.conf` of the session has the substituters (the proxy route, cache.nixos.org) and the trusted keys (niks3,
  cache.nixos.org). A user cannot add a key.

## Reason

- A new environment starts faster: the paths that cache.nixos.org does not have (the closure of the session image,
  toolchains from overlays, prebuilt flakes) come from the cache, not from a build in the sandbox.
- The cache stays when the `/nix` PVC of a user is lost.
- With the restriction of egress (IDEA-0003), the proxy can also forward cache.nixos.org. Then a session needs no
  direct access to the internet for Nix.

## Notes

- Who writes is the important point. Recommendation: **A, trusted sources only** (a CI job, the admin). The users
  only read.
  - B, sessions push into a shared cache: a user can put a signed store path into the cache, and the sessions of all
    users trust it (cache poisoning). This is a conflict between isolation and ease of use (ADR-0013): the user
    decides, through `plans/05-open-questions.md`.
  - C, one niks3 and one key for each user: safe, but one server, one database and one bucket for each user. The
    `/nix` PVC of each user gives most of it already.
- SeaweedFS and niks3 are addons of dc1 in `~/nixos-config`, not parts of happiest: a cache is also good for CI
  and hosts. happiest only reads it. To decide: SeaweedFS only for the cache, or a general S3 of dc1.
- To decide: who writes in A (only a CI job, or also an admin push of the closure of a devShell on request).
- To decide: cache.nixos.org through the proxy now, or with the restriction of egress.
- The environments work without this cache: the `/nix` PVC of the user is the cache of the user.
