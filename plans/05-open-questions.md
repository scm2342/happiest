# 05 – Open questions

Questions 1 to 9 are from 2026-11-25 (ADR-0007); 10 to 16 are for ADR-0008. The user answered questions 1, 2, 4, 5,
6 and 9 to 17 on 2026-12-01. No question is open.

1. ~~**One sandbox for each session, or one for each project?**~~
   **Decision (user, 2026-12-01):** one pod for each session (ADR-0008).
2. ~~**Happier Cloud or a self-hosted Happier relay?**~~
   **Decision (user, 2026-12-01):** Happier Cloud for now (question 14).
3. ~~**Claude subscription (setup token) or API key?**~~ **Replaced by question 10** (2026-12-01, ADR-0008).
4. ~~**Only Claude Code, or also Codex and other agents?**~~
   **Decision (user, 2026-12-01):** only Claude Code until further notice; other agents later (ADR-0011).
5. ~~**One user or more users?**~~
   **Decision (user, 2026-12-01):** one user first, more users later. One daemon for each user (02, "Users").
6. ~~**Which host is the central host?**~~
   **Decision (user, 2026-12-01):** the k3s cluster on dc1 (ADR-0008).
7. ~~**Restrict the egress of the sessions?**~~ **Replaced by question 13** (2026-12-01).
8. ~~**The Happier daemon outside nono?**~~ **Obsolete (2026-12-01):** the daemon runs in the cluster (ADR-0008).
9. ~~**Design priorities?**~~ **Decision (user, 2026-12-01):** isolation and ease of use have equal priority;
   each conflict goes to the user as a question (ADR-0013).
10. ~~**Which credential does the agent gateway use for happiest, and who pays?**~~
    **Decision (user, 2026-12-01):** the Claude subscription of the user, a setup token; `happiest-proxy` injects
    it (ADR-0011, ADR-0012, spike K0-3).
    Evidence (read 2026-12-01):
    - code.claude.com/docs/en/authentication#generate-a-long-lived-token: "For CI pipelines, scripts, or other
      environments where interactive browser login isn't available, generate a one-year OAuth token with
      `claude setup-token` … This token authenticates with your Claude subscription and requires a Pro, Max, Ultra,
      Team, or Enterprise plan."
    - code.claude.com/docs/en/github-actions#manage-costs: "If you authenticate with an OAuth token, runs use your
      Claude subscription instead of API billing." The GitHub Action of Anthropic runs Claude Code unattended, "is
      built on the SDK", and takes `claude_code_oauth_token` from `claude setup-token`. Thus the note of the Agent
      SDK against claude.ai login applies to products for other people, not to one user with an own token.
    - code.claude.com/docs/en/github-actions#set-up-for-an-organization: a token "is tied to the subscription of the
      person who ran `claude setup-token`"; for a secret of more people, use an API key. Thus: one token for each
      user (question 5), never shared.
    - support.claude.com/en/articles/11145838: "These limits are shared across Claude and Claude Code" (a limit for
      five hours and a weekly limit).
    - anthropic.com/legal/consumer-terms (8 Oct 2025), section 3: no automated access "except when you are accessing
      our Services via an Anthropic API Key or where we otherwise explicitly permit it". The documentation above is
      that permission for scripts and CI. Section 2: do not share the account or its credentials.
    - Not documented: the change of the bearer token in a proxy (ADR-0012).
11. ~~**The Happier daemon in the cluster, or on the host dc1?**~~
    **Decision (user, 2026-12-01):** in the cluster (ADR-0008).
12. ~~**Workspaces and git: which repositories, and may a session push?**~~
    **Decision (user, 2026-12-01):** push from the start, for branches `happiest/…`, through `happiest-proxy`
    (02, "Git"; the agent gateway was the first plan, changed with question 17).
13. ~~**Egress of the session pods: gateway only, or more?**~~
    **Decision (user, 2026-12-01):** the open internet for now. Restrict it later, perhaps with a fetch through MCP
    (IDEA-0005). The manifest is prepared for it (02, "Egress"). This is a weaker sandbox by the choice of the user
    (AGENTS.md, design rules): a session can send its workspace to any host.
14. ~~**Happier relay: Happier Cloud, or self-hosted on dc1?**~~
    **Decision (user, 2026-12-01):** Happier Cloud for now; decide again for Phase 2.
15. ~~**Keep the podman local backend?**~~
    **Decision (user, 2026-12-01):** commit it, then delete it. The last state is in git history (02, "Local
    backend").
16. ~~**Which skills, CLAUDE.md and settings must a session have?**~~
    **Decision (user, 2026-12-01):** a list in the manifest builder (a ConfigMap from Nix); optionally a mirror of
    `~/.claude` (02, "Claude configuration").
17. ~~**Which git hosts must a session push to: only GitLab (company), or also GitHub and others?**~~
    **Decision (user, 2026-12-01):** at least Gitea (the private instance of the user), GitLab (company) and
    GitHub, on the level of the git protocol without code for a host (02, "Git").
18. ~~**Onboarding: one command or single steps?**~~
    **Decision (user, 2026-12-01):** `happiest setup --user <user>` does each missing step; `happiest status`
    shows the state; the single steps stay as `happiest login happier|claude` (02, "Onboarding").
19. ~~**How does the tool approve the Happier login of the daemon pod?**~~
    **Decision (user, 2026-12-01):** with the Happier login on the laptop (`happier auth approve`) when there is
    one; else the tool prints the web link for the approval in the app. No QR code (no Go dependency).
20. ~~**Configure the custom backend `happiest` automatically?**~~
    **Decision (user, 2026-12-01):** no. Happier has no command for it, and its internal code can change with each
    update. The tool prints the values and the path in the app.
21. ~~**What does `happiest remove` delete?**~~
    **Decision (user, 2026-12-01):** everything of the user, also the three PVCs (workspaces, Claude sessions,
    Happier home), after the user types the user name (or `--yes`). Before, a warning lists the work in
    `/workspaces` that is not pushed (02, "Onboarding").
22. ~~**The order of `happiest remove` and the removal of the user from the Nix list?**~~
    **Decision (user, 2026-12-01):** the order must not matter. Consequence (agent): k3s deletes PVCs that go away
    from the manifest (VM test `k3s-prune`); thus `happiest setup` sets the volumes to `Retain`, and `remove` finds
    the volumes by their `claimRef` (02, "Onboarding").
23. ~~**Several users: what separates them?**~~
    **Decision (user, 2026-12-02):** a namespace for each user (`happiest-<user>`) with an own Role and quota, and
    an admission policy for the pods of the daemon. Reason: the owner of the Happier account can run commands in
    the daemon pod (terminal, bash RPC), thus the daemon pod belongs to the user (ADR-0014; 02, "Users").
24. ~~**How does a user without access to the cluster do the onboarding?**~~
    **Decision (user, 2026-12-02):** Keycloak (realm `happiest`, groups `happiest-users` and `happiest-admins`); a
    small read-only portal shows the pairing link of the own daemon; the Claude token and the git credentials are
    saved secrets in Happier, given to `happiest-launch` as environment variables. The user needs no kubectl
    (ADR-0014; 02, "Users"). The VM test `happier-secrets`
    shows that a saved secret reaches a custom backend (2026-12-02).
25. ~~**How does the user work with the files of a workspace from the laptop?**~~
    **Decision (user, 2026-12-02):** sync, as an option for each workspace (Syncthing in the daemon pod, one
    workspace with one folder on the laptop, without `.git`). The Happier app stays the first way (ADR-0015).
26. ~~**What can an agent see of the workspaces?**~~
    **Decision (user, 2026-12-02):** only its own workspace. Only the user moves data from one workspace to another
    (the Happier app, the terminal of the daemon pod); it is not a feature (ADR-0015).
27. ~~**How is a workspace stored?**~~
    **Decision (user, 2026-12-02):** one PVC for each workspace (ADR-0015).
28. ~~**What is in a workspace, and is a backup necessary?**~~
    **Decision (user, 2026-12-02):** a backup and large data are ideas for later (IDEA-0007, IDEA-0008).
29. ~~**How does a new workspace start?**~~ (02, "Workspaces"; ADR-0015)
    **Decision (user, 2026-12-02):** A. A command in the terminal of the daemon pod makes the PVC, then a rollout
    of the daemon pod.
    Happier reads the files in the daemon pod, thus the daemon pod must mount the PVC of each workspace. A pod
    cannot get a new volume while it runs. The user has no access to the cluster (ADR-0014). Options:
    - A. The user makes a workspace with a command in the terminal of the daemon pod (`happiest workspace new
      <name>`). The daemon makes the PVC (its Role permits PVCs in its namespace, the admission policy limits the
      StorageClass and the size) and then a rollout of the daemon pod. Running sessions continue after the restart
      with resume. Risk: a short interruption for each new workspace.
    - B. A list of workspaces for each user in Nix (`~/nixos-config`). Simple, but only the admin can add a
      workspace.
    - C. A separate file pod for each workspace (with the PVC) serves the files to the daemon over the network (for
      example NFS or a FUSE mount in the daemon pod). No restart, but much more complex, and FUSE needs privileges.
    - D. Each user has some empty PVCs ready (a pool); a new workspace takes one of them. No restart, but a fixed
      number.
    Recommendation: A. A new workspace is rare; the restart is short; the user needs no admin.
30. ~~**Under which URL is the portal of ADR-0014?**~~
    **Decision (user, 2026-12-02):** a path on the existing listener: `https://dc1.example.org/happiest`
    (as Keycloak at `/kc`); no new DNS record or certificate (02, "Portal").
31. ~~**How is the Keycloak realm `happiest` made?**~~
    **Decision (user, 2026-12-02):** a `KeycloakRealmImport` in Nix (realm, groups, the client of the portal). The
    client secret is not in Nix: the admin makes it once as a Secret, out of band (02, "Portal").
32. ~~**How do users come into the realm?**~~
    **Decision (user, 2026-12-02):** the admin adds each user in Keycloak (user name = happiest user name, group
    `happiest-users`) and to `users` in Nix. The user sets the password at the first login (02, "Portal").
33. ~~**Where is the Nix store of the environments (02, "Environments")?**~~
    **Decision (user, 2026-12-02):** one `/nix` PVC for each user, for all workspaces of the user. Never shared
    between users.
34. ~~**What does a workspace without `.envrc` get?**~~
    **Decision (user, 2026-12-02):** nothing: the session image only. The entry point is the `.envrc` of the
    workspace (a devShell or other direnv functions).
35. ~~**Which repositories may a session reach through the git route?**~~ (02, "Git")
    **Decision (user, 2026-12-02):** no list in happiest. The scope of the token at the host is the limit (a
    fine-grained token of GitHub, a project or group token of GitLab); the push filter always applies.
36. ~~**Which git hosts exist?**~~
    **Decision (user, 2026-12-02):** a list in Nix, for all users (the admin). Each user binds one saved secret for
    each host (`HAPPIEST_GIT_TOKEN_<NAME>`); a host without a token is not available to this user.
37. ~~**Does the push filter (only `refs/heads/happiest/…`) stay for all users?**~~
    **Decision (user, 2026-12-02):** yes. The agent pushes branches; a person merges them.
38. **Which MCP tools of Happier may an agent call?** (02, "MCP"; ADR-0015)
    The MCP server of Happier (0.2.24) has no file tools, but some tools reach outside the session: `session_spawn_new`
    starts a session in any directory, `session_message_send` sends a prompt to another session, `session_transcript_get`
    and similar tools read other sessions, `execution_run_*` starts runs on the daemon. Thus an agent can reach another
    workspace (against question 26). The default now: happiest-proxy permits only `change_title` (manifest option
    `mcpAllowTools`). Options:
    - A. Only `change_title` (now). The agent cannot start or control other sessions. Risk: the agent features of
      Happier for sub-sessions do not work in happiest.
    - B. Also the read tools of the own session (status, usage). Small gain; each tool must be checked first.
    - C. All tools (`mcpAllowTools = null`), and the account setting `sessionAgentSpawnPolicyV1` of Happier for
      the directories. Risk: the isolation of the workspaces depends on a setting in the app.
    Recommendation: A. Add a tool only after a check of what it can reach.
39. **Can a build of one workspace reach another workspace of the same user?** (02, "Workspaces" and
    "Environments"; questions 26 and 33; ADR-0015)
    Now yes. One Nix builder and one store for each user (question 33). The builder runs builds without the sandbox
    of Nix (`sandbox = false` under gVisor), as one user, and sees all workspaces read-only (the GC roots of
    nix-direnv). A build runs code of the `.envrc` of a workspace. Thus a build of workspace A can read the files of
    workspace B, and change store paths that the environment of B uses. Options:
    - A. Accept: all workspaces of one user are one trust domain for environments. The agent in a session still sees
      only its workspace. Risk: a bad `.envrc` (for example from a cloned repository) reaches all workspaces of the user.
    - B. The builder does not mount the workspaces; the GC roots go to a directory of each workspace on the store PVC.
      Closes the read of B; the change of the store stays.
    - C. The sandbox of Nix in the builder (user namespaces under gVisor; a spike first). Closes both, if it works.
    - D. One store and one builder for each workspace. Closes both; more disk and more pods.
    Recommendation: A now, with a spike for C. Then decide between C and D.
40. ~~**What happens to the data of a deleted workspace?**~~ (02, "Deletion")
    **Decision (user, 2026-12-03):** a trash of 7 days (Nix option `workspaceTrashDays`). The workspace goes away at
    once; the data stays on dc1 for 7 days, then the job `happiest-trash` deletes it. During this time the admin can
    restore it. Rejected: deletion at once (no restore), and deletion only by the admin (the data piles up).
41. ~~**How is the Claude data of old sessions deleted?**~~ (02, "Deletion")
    **Decision (user, 2026-12-03):** the command `happiest-session` (`list`, `delete`, `prune --older-than`), and a
    Nix option `sessionRetention` for an automatic prune, off by default.
42. ~~**What does `happiest-workspace delete` do when a running session uses the workspace?**~~ (02, "Deletion")
    **Decision (user, 2026-12-03):** it refuses and names the sessions. No `--force`.
43. ~~**Where are the credentials of the build machines?**~~ (02, "Build gate"; IDEA-0010)
    **Decision (user, 2026-12-03):** in a build gate in `happiest-proxy`, a must of phase 2 (04). The Nix builder of
    the user runs builds without the sandbox of Nix and as one user: a key there is not safe. Rejected: a key in the
    builder pod.
44. ~~**Can the source code of a project go to nixbuild.net?**~~ (02, "Build gate"; IDEA-0010, option A)
    **Decision (user, 2026-12-03):** only for the workspaces on a list of the admin (manifest option
    `buildWorkspaces`; first magrathea), as a trial for one month with a limit of CPU hours. Rejected: all projects
    (all source code can reach a third party), none (own machines first, more work before the first VM test).
    Note: the list prevents a mistake, not an attack. A build in the builder can read all workspaces of the user
    (question 39) and can connect to the gate.
45. ~~**Do builds with KVM run on a node of the cluster or on separate machines?**~~ (IDEA-0010, options B to D)
    **Decision (user, 2026-12-03):** only on separate machines outside the k3s cluster (nixbuild.net, EC2 instances
    outside dc1, own hardware): no secrets on them, egress only to the gate, the cache and cache.nixos.org. Rejected:
    a KVM node in k3s (an escape from KVM reaches a node of the cluster).
46. **One cache key for all users, or one for each user?** (IDEA-0009, IDEA-0010)
    Build machines build the derivations of the users. Results in a shared cache with one key are trusted by the
    sessions of all users. Options:
    - A. One key for each user (or one cache for each user). Risk: more configuration; no sharing between users.
    - B. One key, but only trusted writers (a CI job, the admin), as in IDEA-0009. Risk: the results of the build
      machines do not go into the cache.
    - C. One key for all. Risk: a user can poison the cache of all users.
    Recommendation: A for the results of the build machines, B for the closures of the images.
47. **Which build machines for the long term?** (IDEA-0010)
    Options: A. nixbuild.net only. B. A pool of EC2 instances with nested virtualization (self-build). C. Own
    hardware (for example a Framework Desktop, Ryzen AI Max+ 395) for the base load, A or B for the peaks.
    Recommendation: decide after one month with nixbuild.net and the measurements of IDEA-0010.
48. ~~**Do all builds leave gVisor, or only builds that need KVM?**~~ (IDEA-0010)
    **Decision (user, 2026-12-03):** first only `kvm` (`kvm` is a mandatory feature of the entry of the gate). After
    the measurements, a new decision about all builds (`max-jobs = 0`). Rejected for now: all builds at once (cost,
    each build needs the network); only `kvm` for good (question 39 needs another solution).
49. ~~**Where does the credential for nixbuild.net come from?**~~ (02, "Build gate"; IDEA-0010)
    nixbuild.net cannot stop a build token from reading all store paths of its account.
    **Decision (user, 2026-12-03):** both. A token of the user in a Happier saved secret (`HAPPIEST_NIXBUILD_TOKEN`,
    the account of the user) has priority. Else the account of the admin (a Secret out of band, only in the
    container `proxy`). Risk, accepted: users without their own token share one store at nixbuild.net and can read
    the store paths of the other users. Rejected: only accounts of the users (each user must open an account), only
    the account of the admin (no isolation between users at nixbuild.net).
