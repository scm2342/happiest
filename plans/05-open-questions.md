# 05 – Open questions

Questions 1 to 9 are from 2026-11-25 (ADR-0007); 10 to 16 are for ADR-0008. The user answered questions 1, 2, 4, 5,
6 and 9 to 17 on 2026-12-01. Questions 50 to 72 are for the work funnel (06, ADR-0016; 2026-12-05). The user
answered 38, 39 and 50 to 82 on 2026-12-05 and 2026-12-06. Questions 84 to 88 are from the practice of Magrathea on
2026-12-19 (07). Questions 89 to 96 are the decisions of 2026-12-20 (08, 09). The user answered 84 to 96 on
2026-12-20. Open: 46 and 47 (after one month with the build gate).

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
    **Changed by question 81 (user, 2026-12-06):** the daemon makes the entry; the manual entry is the fallback.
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
    **Changed by question 38 (user, 2026-12-05):** a session pod still mounts only its workspace. But a session
    without a role can start a session in another workspace with the MCP tools of Happier, if the settings permit
    it.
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
38. ~~**Which MCP tools of Happier may an agent call?**~~ (02, "MCP"; ADR-0015)
    The MCP server of Happier (0.2.24) has no file tools, but some tools reach outside the session: `session_spawn_new`
    starts a session in any directory, `session_message_send` sends a prompt to another session,
    `session_transcript_get` and similar tools read other sessions, `execution_run_*` starts runs on the daemon.
    Thus an agent can reach another workspace (against question 26). The default now: happiest-proxy permits only
    `change_title` (manifest option `mcpAllowTools`). Options:
    - A. Only `change_title` (now). The agent cannot start or control other sessions. Risk: the agent features of
      Happier for sub-sessions do not work in happiest.
    - B. Also the read tools of the own session (status, usage). Small gain; each tool must be checked first.
    - C. All tools (`mcpAllowTools = null`), and the account setting `sessionAgentSpawnPolicyV1` of Happier for
      the directories. Risk: the isolation of the workspaces depends on a setting in the app.
    Recommendation: A. Add a tool only after a check of what it can reach.
    **Decision (user, 2026-12-05):** C, as a setting, with a limit for the work funnel. A session without a role of
    the work funnel (06) gets all tools by default (`mcpAllowTools = null`). A session with a role gets only a short
    list by default (a second option, default `change_title`). The proxy refuses a call that starts a session with
    the backend of a role, or that sends a message or an answer to a session with a role, from each session. Both
    lists are settings. Rejected: A and B (the agent features of Happier do not work). Question 69 adds the checks
    of the proxy. Consequences, added by the agent: the decision of question 26 has a new limit (refer to the note
    there): a session without a role can start a session
    in another workspace, and the limit is then the account setting `sessionAgentSpawnPolicyV1` of Happier. The tool
    `action_execute` can run each action: the proxy must check its action too, else the tool stays refused. To
    build: 04, phase 2.
39. ~~**Can a build of one workspace reach another workspace of the same user?**~~ (02, "Workspaces" and
    "Environments"; questions 26 and 33; ADR-0015)
    Now yes. One Nix builder and one store for each user (question 33). The builder runs builds without the sandbox
    of Nix (`sandbox = false` under gVisor), as one user, and sees all workspaces read-only (the GC roots of
    nix-direnv). A build runs code of the `.envrc` of a workspace. Thus a build of workspace A can read the files of
    workspace B, and change store paths that the environment of B uses. Options:
    - A. Accept: all workspaces of one user are one trust domain for environments. The agent in a session still sees
      only its workspace. Risk: a bad `.envrc` (for example from a cloned repository) reaches all workspaces of the
      user.
    - B. The builder does not mount the workspaces; the GC roots go to a directory of each workspace on the store PVC.
      Closes the read of B; the change of the store stays.
    - C. The sandbox of Nix in the builder (user namespaces under gVisor; a spike first). Closes both, if it works.
    - D. One store and one builder for each workspace. Closes both; more disk and more pods.
    Recommendation: A now, with a spike for C. Then decide between C and D.
    **Decision (user, 2026-12-05):** A now, with a spike for C (the sandbox of Nix in the builder under gVisor). All
    workspaces of one user are one trust domain for builds. After the spike: a new decision between C and D.
    Consequence for the work funnel: a build can change files in the store, also the hook program and the managed
    settings; the hooks are not a boundary (06).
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
50. ~~**Which model credential do the sessions of the work funnel use?**~~ (06, "The model credential";
    ADR-0011; question 10)
    The work funnel (06) gives tasks to sessions that have a role. A hook of Claude Code (the Stop hook) gives such
    a session its next task at the end of a turn, without the user. A program (the dispatcher) starts sessions
    (question 55).
    The user said (2026-12-05): `claude-agent-acp` is acceptable if the rules of Anthropic for the subscription
    permit it. Read on 2026-12-05 (the text, not legal advice):
    - Permitted: the own subscription with the unmodified Claude Code binary (code.claude.com, "Legal and
      compliance"); `claude setup-token` "for CI pipelines, scripts" (question 10). The adapter starts this binary.
    - Against: Consumer Terms, section 3: no access "through automated or non-human means", except with an API key
      "or where we otherwise explicitly permit it". "Legal and compliance": developers who use the Agent SDK "should
      use API key authentication".
    - Not documented: some sessions at the same time, unattended runs of hours, a coordinator that gives the next
      task, `claude-agent-acp`.
    Options:
    - A. The subscription only for sessions without a role (as today). Each session with a role uses an API key of
      the user. Risk: API cost for all work of the funnel.
    - B. The subscription for sessions that the user starts, also when the Stop hook continues them. An API key for
      sessions that the dispatcher starts. Risk: Anthropic can see a run of hours without the user as automated
      access.
    - C. The subscription for all sessions. Risk: as B, and larger; Anthropic can limit the account.
    - D. Ask Anthropic for a written statement. No run without the user on the subscription until the answer.
      Risk: no answer comes, and then A, B or C is necessary.
    The API key in A and B is new work, and needs a new ADR that supersedes ADR-0011 (06). A replacement of the
    adapter by `claude -p` does not change the question, and Happier needs ACP.
    Recommendation: D. The first steps of 04 use a stub agent and a small number of attended turns. Thus the
    answer is necessary only before the first use with Magrathea.
    **Decision (user, 2026-12-05, first answer; superseded):** B as the default, and the credential is a setting
    (ADR-0017).
    **Decision (user, 2026-12-05, second answer):** C as the default. The subscription is the default for all
    sessions, also for sessions that the dispatcher starts. The credential stays a setting: each role, and each of
    the two ways to start a session, can use `subscription` or `api-key` (ADR-0018, which supersedes ADR-0017; 06,
    "The model credential"). The user accepts the risk of C. Reason: no document says that this use is against the
    rules; the texts against it are about other cases. Rejected: A (API cost for all work of the funnel), B as the
    default, D (the work does not wait for an answer of Anthropic).
51. ~~**Where are the ADRs and the ideas of a project that the funnel manages?**~~ (06, "Work items"; 07)
    The funnel specification (06) puts ADRs and ideas into the state repository of the service, and copies them
    into the project at a release. Magrathea and happiest have them in the project repository, in one history with
    the code; plans cite them by number. Plans stay files of the project in each option.
    - A. In the state repository. An import for existing projects. Risk: two histories; a decision and its code are
      not in one commit; much work for Magrathea (77 ADRs, 39 ideas, aliases).
    - B. In the project repository, as today. A task of the role `spec` changes them on its branch. The state
      repository has only tasks, questions, sessions and the configuration. The Definition of Ready reads the
      status of an ADR from the integration branch, thus it needs option A or C of question 53; a session reports
      the status, because the service reads no workspace (question 61). Risk: an agent can report a wrong status,
      and can change an ADR file on its branch; only the verifier sees it.
    - C. Build both; each project selects. Risk: two code paths for the Definition of Ready and the publish step;
      only B has a user now.
    Recommendation: B. Add A when a new project needs it.
    **Decision (user, 2026-12-05):** B. ADRs, ideas and plans stay in the project repository. The state repository
    has tasks, questions, sessions and the configuration (ADR-0016). Rejected: the state repository for all (two
    histories, an import), and both ways (two code paths).
52. ~~**How much does a task see of the other tasks of its project?**~~ (06, "Code"; ADR-0015; ADR-0013)
    A session pod mounts one workspace (ADR-0015). A project of the work funnel is one workspace.
    - A. One git worktree for each task, in the workspace of the project. Each session of the project sees all
      worktrees and the one `.git` directory. Advantage: no restart; one session can do some tasks in sequence.
      Risk: an implementer can read and change the worktree of another task and of the verifier, and can move each
      branch.
    - B. One clone for each task in a directory of the workspace PVC, mounted with `subPath`: a session sees only
      its task. Risk: one session for each task, thus a program must start each session (the dispatcher of 06);
      more disk (Magrathea: 1 GB of caches for each clone).
    - C. One workspace PVC for each task. Risk: as B, and a restart of the daemon pod for each task (question 29);
      each task must be on `buildWorkspaces`.
    Recommendation: A. The implementer and the verifier are sessions of one user in one workspace, and a workspace
    is the unit of isolation (question 26, ADR-0015). The risk stays; thus the verifier is a check of quality, not
    a security boundary.
    **Decision (user, 2026-12-05):** A. One worktree for each task in the workspace of the project. The verifier is
    a check of quality, not a security boundary (ADR-0016). Rejected: a clone or a PVC for each task (one session
    for each task, more disk, restarts).
53. ~~**What happens to the code when the verifier approves a task?**~~ (06, "Code"; question 37)
    This is an open question of the funnel specification: "Does merging stay manual, or does `approve` merge to
    main?"
    - A. The approved commit goes onto a branch `happiest/integration` in the workspace. New tasks start there. The
      user merges this branch into `main`. Risk: wrong work is the base of later tasks before the user sees it.
    - B. Nothing. The user merges each task branch. Risk: the user is the bottleneck (Magrathea: 67 commits each
      day); a task that depends on another task waits for the merge.
    - C. As A, and a merge request for the integration branch through the proxy (IDEA-0006). Risk: code for each
      git host.
    - D. `approve` merges into `main` and pushes. Risk: against question 37 ("the agent pushes branches; a person
      merges them"); no person sees the code before `main`.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. The approved commit goes onto `happiest/integration`; the user merges this
    branch into `main` (ADR-0016; question 37 stays). Rejected: a merge of each task by the user (a bottleneck), a
    merge request now (IDEA-0006 stays an idea), a merge into `main` by `approve`.
54. ~~**How does the user answer questions?**~~ (06, "The inbox"; "Use Happier as it is")
    Happier has no list for the questions of the work funnel.
    - A. The user talks to a session with the role `inbox` in the Happier app. The session records each answer with
      a tool. The terminal of the daemon pod is a second way. Risk: each batch of answers uses model turns. Risk:
      the session is an agent, and can record an answer that the user did not give (today an agent writes the
      decisions into the questions file; the trust is the same).
    - B. As A, but an answer of the session is a proposal. The user confirms a batch with one command in the
      terminal of the daemon pod, which no agent can reach. Risk: a second step for each batch, on a phone too.
    - C. Only the terminal of the daemon pod. Risk: slow on a phone; no dialogue about a question.
    - D. A page with a write path in the portal. Risk: changes ADR-0014 (the portal is read-only); a second
      frontend.
    Recommendation: A; B if the user wants the control. D or IDEA-0013 later, when A is too slow.
    **Decision (user, 2026-12-05):** A. A session with the role `inbox` in the Happier app records the answers; the
    terminal of the daemon pod is a second way. The user accepts that this session is an agent (ADR-0016). Rejected
    for now: a confirmation in the terminal, the terminal only, a write page in the portal (IDEA-0013 stays).
55. ~~**Who starts the sessions of the funnel, and who starts them again?**~~ (06, "Who starts a session"; question 38)
    - A. The user starts each session in Happier. A hook of Claude Code (the Stop hook, 06) gives the session its
      next task when a turn ends. When each task waits for an answer, the session stops. Risk: no work runs then
      until the user sends a message, and no notification tells the user about a new question.
    - B. A program in the daemon pod (the dispatcher, 06) starts sessions and sends messages to stopped sessions
      with the Happier CLI. Risk: trusted code uses the Happier credential of the user without an action of the
      user; question 50.
    Recommendation: A first (as v1 of the funnel specification), then B after spike F0-3 and the answer to
    question 50.
    **Decision (user, 2026-12-05):** B. The first version has the dispatcher. It starts the sessions and starts
    them again. The user can also start a session. Rejected: only the user (no work after a stop, no
    notification). The credential of these sessions is the subject of question 50. Consequence, added by the agent:
    spike F0-3 and the dispatcher (step F3) come before the hooks (step F4) in 04.
56. ~~**A second harness or another model for the verifier?**~~ (IDEA-0011; ADR-0011; question 4)
    - A. Later. The verifier is Claude Code with its own brief and, if the user wants, another model of Anthropic.
      Risk: the model that wrote the code also verifies it, and can make the same error; the work stops at the
      weekly limit of the subscription.
    - B. Now: OpenCode or Pi with a model from OpenRouter. Risk: a new ADR in place of ADR-0011, a second image, a
      second upstream of the proxy, before the first use of the funnel.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. Later (IDEA-0011). The verifier is Claude Code with its own brief; the user
    can set another model of Anthropic for the role. Rejected for now: a second harness before the first use of the
    funnel.
57. ~~**Where does `happiest-funnel` run?**~~ (06, "The service"; ADR-0014)
    The service holds the coordination state. It mounts no workspace (question 61).
    - A. A container in the daemon pod of the user, the state on its own PVC, a Unix socket to the proxy. Risk: the
      user has a shell in this pod and can change the state by hand; each new workspace restarts the daemon pod, and
      thus the service and all sessions (question 29).
    - B. An own pod for each user. Advantage: it runs on during a restart of the daemon pod. Risk: one more pod, a
      network path from the proxy with its own authentication, one more NetworkPolicy.
    - C. One service for all users. Risk: against the namespace boundary (ADR-0014).
    Recommendation: A. B later, if the restarts are a problem.
    **Decision (user, 2026-12-05):** A. A container in the daemon pod of the user, the state on its own PVC
    (ADR-0016). Rejected: an own pod (more parts; possible later), one service for all users (ADR-0014).
58. ~~**What does the publish step write into the project repository?**~~ (06, "Publishing")
    The publish step copies the work items from the state repository of the funnel into the project repository at
    a release. This is an open question of the funnel specification.
    - A. Only the state at the release, in one commit, without private items and without the configuration. Risk:
      the history of the process (who asked, who answered, when) is not public.
    - B. The full history of the state repository too (for example `git subtree`). Risk: private items and the
      configuration stay in the history.
    Recommendation: A. With option B of question 51 the published part is small: tasks and answered questions.
    **Decision (user, 2026-12-05):** A. Only the state at the release, in one commit, without private items and
    without the configuration. Rejected: the full history (private items stay in it).
59. ~~**Does the funnel service store credentials, and can an admin share a credential?**~~ (06; IDEA-0012; ADR-0014)
    The funnel specification has a credential store for each user in the service, and shared grants with a log.
    - A. No store. The credentials stay Happier saved secrets, and `happiest-proxy` puts them in. Shared grants and
      token exchange are IDEA-0012. Risk: a team cannot share a credential.
    - B. A store in the service, encrypted at rest. Risk: a second place for secrets.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. No store in the service. The credentials stay Happier saved secrets, and
    `happiest-proxy` puts them in. Shared grants and token exchange stay IDEA-0012.
60. ~~**Do users bring their own OCI images as environments?**~~ (06; 02, "Environments"; ADR-0008)
    The funnel specification has environments with an image of the user, local MCP servers and plugins.
    - A. No. The environment is the `.envrc` of the workspace with Nix, the Claude configuration (02) and the MCP
      servers that Happier gives. All sessions use the session image from Nix. Risk: a project without Nix must add
      a `.envrc`; a local MCP server must be in the environment of the workspace.
    - B. Images of users. Risk: a registry, a change of the admission policy, images with unknown content.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A for now. The environment is the `.envrc` of the workspace; all sessions use
    the session image from Nix. Images of users can come later (IDEA-0014).
61. ~~**Where does the git work on a task run: the worktree, and the integration of an approved commit?**~~ (06, "The
    service" and "Code"; ADR-0013)
    An agent can write `.git/config` and `.git/hooks` of its workspace. A git command there can run the code of
    an agent.
    - A. In the session pods. The service mounts no workspace; it records branch names and commit IDs that the
      sessions report. Risk: an agent does the integration, and can report a wrong commit ID; the full check and
      the merge of the user into `main` are the controls.
    - B. In the container of the service (trusted, outside gVisor), with the hooks and the configuration of the
      repository off. Risk: one missed setting gives an agent the coordination state and the daemon pod.
    - C. The service has its own bare clone on its PVC, fetches the approved commit from the workspace, and
      integrates there. Risk: the fetch reads data of an agent in trusted code; the workspace needs the result back.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. The sessions do the git work. The service mounts no workspace and records
    the branch names and the commit IDs (ADR-0016). Rejected: git in the trusted service, and a clone of the
    service.
62. ~~**Who decides that a question blocks its task?**~~ (06, "Questions")
    A question that does not block lets the agent continue with its own recommendation, until the user answers.
    - A. The agent, for each question. Risk: the agent works on a guess for a decision that is for the user (a
      conflict of ADR-0013, a core concept).
    - B. The agent; but the service makes a question blocking when it refers to an ADR, a requirement, or a subject
      on a list of the project. Risk: more parked tasks.
    - C. Each question blocks; the recommendation is only a help for the user. Risk: a session has no ready task
      sooner.
    Recommendation: B.
    **Decision (user, 2026-12-05):** B. The agent decides; the service makes a question blocking when it refers to
    an ADR, a requirement, or a subject on a list of the project (06, "Questions"). Rejected: the agent always (work
    on a guess for a decision of the user), each question blocks (the sessions stop sooner).
63. ~~**Do the registers of Magrathea move into the funnel?**~~ (07, "Changes in the Magrathea repository")
    Magrathea has a questions file (390 questions) and a findings list (plan 30, 195 findings). Its AGENTS.md and
    its two review skills tell an agent to write there, and to commit on `main`. Many task branches that change
    these files cause conflicts.
    - A. New questions and findings are items of the funnel. The two files stop at their last number and stay as
      history. AGENTS.md, the skills and `release/README.md` of Magrathea change. Risk: the registers are not in the
      repository between two publish steps.
    - B. As A, and the publish step writes the two files again in their old format. Risk: more code; the format is
      of one project.
    - C. The files stay the registers; only tasks are items. Risk: conflicts at the integration; the rule of the
      brief ("use `ask`") and the rule of AGENTS.md ("put it into the file") are different.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. New questions and findings of Magrathea are items of the funnel. The
    questions file and plan 30 stop at their last number and stay as history. AGENTS.md, the two review skills and
    `release/README.md` of Magrathea change (07; step F7 of 04). Rejected: files written again by the publish step
    (code for one project), the files as the registers (conflicts, two rules).
64. ~~**Does happiest get a way to a Mac of the user?**~~ (07, gap 12; 02, "Build gate"; question 45)
    The plan of Magrathea for release 0.39 uses a Mac of the user as a Nix builder (`aarch64-darwin`) and as a test
    host over SSH. The build gate has machines only for `kvm`, and a session has no SSH.
    - A. Not now. The work on macOS runs on the laptop of the user, outside happiest, or as tasks of the role
      `human`. Risk: an agent in happiest cannot test the macOS code.
    - B. The Mac as a build machine of the gate, for the system `aarch64-darwin`. Risk: a machine in the home of the
      user behind the gate; question 45 wants machines without secrets.
    - C. As B, and a route of the proxy for commands on a test account of the Mac. Risk: a new way out of the
      sandbox to a machine of the user.
    Recommendation: A until release 0.38 of Magrathea is done; then decide between A and B.
    **Decision (user, 2026-12-05):** A. Not now. The work on macOS runs outside happiest, or as tasks of the role
    `human`. Decide again when release 0.38 of Magrathea is done.
65. ~~**Are releases items of the work funnel?**~~ (06, "Releases and the roadmap")
    The work funnel (06) gives tasks to agent sessions. Today a release is a section of a roadmap file, a file
    `VERSION` and a tag.
    - A. Yes. A release (or a milestone) is an item: a name, a place in the order, a target branch, a state. A task
      names its release. The roadmap stays a plan file in prose. Risk: the roadmap file and the release items can
      disagree; a session with the role `spec` must keep them equal.
    - B. Only a field `release` of a task (a text). Risk: no order between releases, no state, no check that a
      release is complete.
    - C. No. Releases stay in the files of the project. Risk: the service cannot show what a release contains, and
      cannot put the work in an order.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. A release (or a milestone) is an item of the funnel; a task names its
    release. The roadmap stays a plan file in prose (06). Rejected: only a field of a task (no order, no state),
    files only.
66. ~~**Who sets the order of the work?**~~ (06, "Releases and the roadmap")
    A program starts sessions when tasks are ready (the dispatcher, 06). Thus the order of the ready tasks decides
    what the agents build first.
    - A. The user, directly or through a session with the role `spec`: the order of the releases and a priority of
      each task. The service gives the tasks in this order. Risk: work for the user; a wrong priority delays a
      release.
    - B. As A, but an agent with the role `spec` can change the order and the priorities without the user. Risk: an
      agent decides what is important.
    - C. No order: the oldest ready task first. Risk: a release waits for one task while the agents work on a later
      release.
    Recommendation: A. The inbox shows a change of the order that a `spec` session proposes.
    **Decision (user, 2026-12-05):** A. The user sets the order of the releases and the priority of a task, directly
    or through a session with the role `spec`. A `spec` session can propose a change of the order; the inbox shows
    it. Rejected: a change by an agent without the user, no order.
67. ~~**Who says that a release is ready?**~~ (06, "Releases and the roadmap")
    - A. The service. It checks a Definition of Done (each task done, no open blocking question, the full check
      passed on the newest commit, the tests of the user done) and then makes the release task for the user. Risk:
      a release is "ready" by the rules while the user wants to wait; the user can leave the task open.
    - B. The user says it; the service only shows the state of each check. Risk: the user must look.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. The service checks the Definition of Done of a release and then makes the
    release task for the user. The user can leave the task open. Rejected: only the user says it.
68. ~~**How many actions of the user does one release need?**~~ (06, "Releases and the roadmap"; question 53)
    Only the user merges into `main`, makes a tag, signs and pushes (questions 37 and 53). Magrathea made 49 tags in
    14 days.
    - A. One task of the user for each release: the merge of the target branch, the tag, the signature and the push
      together, with the commit ID that the service names. Risk: the user is necessary for each release; many
      small releases each day are many visits.
    - B. Separate tasks: the merge of the integration branch when the user wants, and a release task. Risk: more
      tasks; the integration branch and `main` are different for a longer time.
    - C. As A, and a command for the laptop of the user that does the four steps for a ready release. Risk: one more
      tool; it needs the keys of the user on the laptop (they are there for the signature already).
    Recommendation: A, and C when the visits are too many.
    **Decision (user, 2026-12-05):** A. One task of the user for each release: the merge, the tag, the signature and
    the push together. A command for the laptop can come later, when the visits are too many. Rejected: separate
    tasks for the merge and the release.
69. ~~**How does the proxy keep an agent from a role, when a session without a role has all MCP tools of
    Happier?**~~ (06, "How a session reaches the service"; 02, "MCP"; questions 38 and 26)
    Found on 2026-12-05 in the source of Happier 0.2.24 (not run): the tool that starts a session takes environment
    variables of the caller. The launcher reads the role of the work funnel, and other values that it trusts, from
    its environment. Other tools start an agent with a backend, or control another session.
    - A. A table in the proxy: each tool of Happier with a class and a check. The proxy removes the environment
      variables of the caller, permits only a backend without a role as the target, and refuses a tool that is not
      in the table. Risk: a new tool of Happier does not operate until it is in the table; "all tools" of question
      38 becomes "all tools of the table".
    - B. As A, and the role does not come from an environment variable: the dispatcher tells the service about
      each session before the start, and a session of the user gets its role by a command in the terminal. Risk:
      one more step for the user.
    - C. Back to the short list of question 38, option A. Risk: the agent features of Happier do not work.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. Rejected: the role by a ticket (more steps), the short list.
    Built 2026-12-06 (02, "MCP"), with the rule of question 80: the proxy refuses a spawn into a project.
70. ~~**Which permission mode has a session that the dispatcher starts?**~~ (06, "The dispatcher")
    A session without the user waits at its first permission request (a command, a change of a file, a tool) and
    holds its task.
    - A. The mode of Happier that approves each request, for the worker roles, as a setting of each role. The
      boundaries are the sandbox, the proxy and the list of tools of the role. Risk: no person sees a tool call of
      these sessions.
    - B. The default mode, and a notification for each request. Risk: the work stops at almost each step.
    - C. A list of permitted tools for each role; each other call waits for the user. Risk: more configuration;
      the sessions stop at each call that is not on the list.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. Rejected: the default mode, a list for each role.
71. ~~**How does a release get only its own work?**~~ (06, "Releases and the roadmap"; question 65)
    All approved work goes onto one integration branch. When each task of the current release is claimed or parked,
    a session takes a task of a later release. The commit of release 0.38 then has work of release 0.39.
    - A. While a release is active, the sessions get no task of a later release or of the backlog for the same
      target branch. Risk: the sessions have no work when each task of the active release waits for an answer.
    - B. One branch for each active release; only its tasks go there. Risk: the branches become different; more
      merges and conflicts.
    - C. Accept it: a release has all work that is on the branch. Risk: a release has work that the user planned
      for later.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. Rejected: a branch for each release, mixed releases.
72. ~~**Who says that the full check of a release passed?**~~ (06, "Releases and the roadmap"; question 61)
    The service mounts no workspace (question 61). Thus the result of a check and each commit ID are reports of
    agent sessions.
    - A. A session with the role `verifier` runs the check and reports the commit and the result; not the session
      that did the last integration. The task of the user for the release names the commit ID. The user runs the
      own check before the push (the pre-push hook of Magrathea runs the full check). Risk: a false report costs
      one failed run of the user.
    - B. A job outside the sessions runs the check on the commit, through the build gate, and the service reads
      its result. Risk: new parts, after the build gate.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. Rejected for now: a job outside the sessions.
73. ~~**How does a session with the role `inbox` change the order of the work?**~~ (06, "Releases and the roadmap";
    question 66; found in step F1)
    The first build made each change of the order from an agent a proposal, also from the role `inbox`. That
    session then accepted its own proposal with `answer`. The second step protects nothing, because the same agent
    does both.
    - A. A session with the role `inbox` changes the order directly, as the user in the terminal. The service records
      the session. Only a session with the role `spec` makes proposals. Risk: as for each answer of the inbox, the
      agent can make a change that the user did not ask for.
    - B. Keep the proposal for each agent. Risk: two calls for each change, no gain.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. Rejected: the proposal step for the role `inbox`.
74. ~~**What happens to a release whose tasks integrated no code?**~~ (06, "Releases and the roadmap"; found in step
    F1)
    The Definition of Done needs a full check on the commit of the last integration. A release with only tasks of
    the role `human`, or only cancelled tasks, has no such commit, thus it cannot become `complete`.
    - A. The service makes the check task for the head of the target branch; the verifier reports the commit.
      Risk: CPU hours for a check of code that an earlier release checked already.
    - B. No check for such a release; the release task names the head of the branch. Risk: the check of an earlier
      release is the only proof.
    - C. Not permitted: the release stays `active` until the user cancels it or adds a task. Risk: work for the user.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. Rejected: no check, not permitted.
75. ~~**Do the template tasks after a tag count for the next release?**~~ (06, "Releases and the roadmap"; found in
    step F1)
    The service makes some template tasks after the tag (for Magrathea: the new upgrade test). They belong to the
    next release.
    - A. They count for the Definition of Done of the next release. Risk: the next release waits for them.
    - B. They count for no release (the first build). Risk: nobody does them.
    Recommendation: A. The upgrade test of Magrathea must change before the next tag.
    **Decision (user, 2026-12-05):** A. Rejected: they count for no release.
76. ~~**Does a finding that the service makes need the user?**~~ (06, "Questions" and "Checks"; found in step F1)
    The service makes a task of the kind `finding` when a full check fails, or when an answer is against the guess of
    a task that is `done`.
    - A. The finding is `ready` at once for the role `implementer`, in the release of the task. The user sees it in
      the roadmap. Risk: an agent works on a finding that the user does not want.
    - B. The finding is a draft in the inbox; the user marks it ready. Risk: a failed check stops the release until
      the user acts.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A. Rejected: a draft that the user confirms.
77. ~~**How does a new user get the parts of happiest without a deploy?**~~ (02, "Provisioning at the first login";
    ADR-0019; ADR-0014)
    Today the admin adds a user to Keycloak and to the Nix list, and deploys. The user wants to add a user only in
    Keycloak.
    - A. A provisioner reads the members of the Keycloak group every minute (a read-only client), and makes and
      removes the parts of each user. Risk: a component with rights to make namespaces and role bindings; one more
      credential.
    - B. The provisioner makes the parts of a user at the first login of the user in the portal. Risk: as A for the
      rights; a user that leaves the group keeps a running daemon until a removal comes.
    - C. Keep the Nix list. Risk: a deploy for each user.
    Recommendation: A.
    **Decision (user, 2026-12-05):** B, for the instance `happiest-next`. No deprovisioning for now: it comes with
    SCIM (IDEA-0015). Rejected: the poll of Keycloak, the Nix list (for `happiest-next`). The instance `happiest`
    keeps its Nix list.
78. ~~**What happens when a user leaves the Keycloak group?**~~ (IDEA-0015)
    - A. The daemon stops at once (zero replicas, the session pods go); the data stays until `happiest remove`.
      Risk: data piles up.
    - B. As A, and a deletion after the trash time. Risk: data goes without a decision of the admin.
    - C. Nothing automatic. Risk: a removed user keeps a running daemon.
    Recommendation: A.
    **Decision (user, 2026-12-05):** A, as the behaviour of the deprovisioning that comes with SCIM (IDEA-0015).
    Until then nothing is automatic: the admin removes a user (`happiest remove --namespace-prefix happiest-next`;
    confirmed by the user, 2026-12-05).
79. ~~**How do the Keycloak groups map to the two instances?**~~ (02, "Delivery" and "Provisioning at the first
    login")
    - A. One group for each instance (`happiest-users`, `happiest-next-users`). Risk: one more group.
    - B. One group for both: `happiest-users` gives a user both instances. Risk: each tester can also use the
      instance with the work funnel.
    Recommendation: A.
    **Decision (user, 2026-12-05):** B. `happiest-admins` stays the group of the admins.
80. ~~**Where does the role of a session come from?**~~ (06, "How a session reaches the service"; questions 54, 55
    and 69)
    Until now the user made five backend entries in the Happier app: `happiest` and one for each role, each with the
    same secrets. This is much manual work.
    - A. One backend entry `happiest`. The dispatcher gets a ticket from the service for each session that it
      starts, and passes it with `--env`; the service binds the role of the ticket. A session that the user starts
      in the workspace of a project gets the role `inbox`. Risk: a session that a tool of Happier starts in a
      project must not get `inbox` (the proxy refuses such a call).
    - B. Keep five entries. Risk: the manual work stays.
    Recommendation: A.
    **Decision (user, 2026-12-06):** A. Rejected: five entries. Consequence, added by the agent: the role `inbox`
    is also the place where the user writes specifications; the role `spec` stays for the sessions of the
    dispatcher.
81. ~~**Does the daemon make the backend entry itself?**~~ (06, "How a session reaches the service"; question 20)
    Question 20 rejected this (2026-12-01): Happier has no command for it, and its internal code can change.
    - A. After its Happier login, the daemon makes the entry `happiest` if it is not there, and binds the saved
      secrets whose names begin with `HAPPIEST_`. It uses internal functions of the pinned Happier; a VM test catches
      a change. Risk: an update of Happier can break it; then the user makes the entry manually.
    - B. The user makes the entry. Risk: manual work, mistakes in the variable names.
    Recommendation: A.
    **Decision (user, 2026-12-06):** A; the manual entry stays the fallback. This changes question 20 for the
    instance of the work funnel.
82. ~~**Which permission mode has a session that the user starts?**~~ (06, "The dispatcher"; question 70; spikes,
    `claude-hooks.md`)
    Seen on dc1 on 2026-12-06: the adapter `claude-agent-acp` 0.112.0 starts Claude Code with
    `--permission-mode=auto`; Happier shows the mode `default`. A check at Anthropic approves or refuses each tool
    call; the user is not asked (a command that wrote a file ran without a question). The check passes through
    `happiest-proxy`. The instance `happiest` has the same adapter.
    - A. Keep `auto`. The sandbox, the proxy and the tool lists are the limits. Risk: a wrong command that the check
      permits runs before the user sees it.
    - B. The default mode of Claude Code in the managed settings: a command that changes something waits for the
      approval of the user. Risk: each write asks; a session without the user stops.
    - C. The mode that Happier shows becomes the real one. Risk: more work; it depends on the adapter.
    Recommendation: A.
    **Decision (user, 2026-12-06):** A. Rejected: the default mode, the mode of Happier.

83. ~~**Where are the worktrees of the tasks?**~~ (06, "Code"; spikes, `worktree-env.md`; 07, gap 7)
    Found on 2026-12-06 by spike F0-5: the devshell of Magrathea makes the Unix sockets of its tests below
    `$PRJ_ROOT/.cache/go-tmp`. In `/workspaces/magrathea/.worktrees/T-0002` the socket path of the test
    `TestReloadWhenNebulaAnswers` has 104 bytes; Magrathea refuses more than 103. The test fails in each worktree,
    not in the main checkout (86 bytes). The session pod mounts only its workspace: a worktree must be in it.
    - A. A shorter directory: `/workspaces/<project>/.w/<task ID>` (96 bytes for this test). Risk: a long project
      name or task ID makes the path too long again.
    - B. Magrathea makes the sockets of its tests in a short directory (a task of step F7, question 63). Risk: other
      projects have the same problem; the path of 06 stays long.
    - C. A and B.
    Recommendation: C.
    **Decision (user, 2026-12-06):** C. The worktrees are in `/workspaces/<project>/.w/<task ID>`, and Magrathea
    makes the sockets of its tests in a short directory (step F7).

84. ~~**When does the `integration` check of a project run?**~~ (06, "Checks"; 07, "The practice on 2026-12-19")
    06 runs it after a number of integrations, once each day, and for a release. The rule of the user for Magrathea
    and Hotblack is: the full check runs only before a release. One full check of Magrathea is 1517 builds.
    - A. A key of the project configuration with a list of triggers (`count`, `daily`, `release`). The default is
      `release` only. Risk: a defect stays hidden until the release, and the release goes back to `active`.
    - B. Keep the three triggers for each project. Risk: the cost of the build machines; it is against the rule of
      the user.
    Recommendation: A.
    **Decision (user, 2026-12-20):** A. The default is `release` only.
85. ~~**What does a `check` task do with a test that fails under load?**~~ (06, "Checks"; 07, "The practice on
    2026-12-19")
    The full check of Magrathea sometimes fails because of the load, not because of a defect.
    - A. The session of the `check` task runs each failed check again, alone, one time. If it passes, the result is
      "passed", the report names the check, and the service makes a finding "flaky test" with a low priority. If it
      fails again, the result is "failed". Risk: a real race passes at the second run.
    - B. A failed check is "failed". Risk: a release waits for a new full check (84 minutes) for no defect.
    - C. The agent decides between "load" and "bug" without a rule. Risk: no two sessions decide the same.
    Recommendation: A.
    **Decision (user, 2026-12-20):** A. Rejected: no second run; a judgment of the agent without a rule.
86. ~~**Does the funnel get an auto mode for questions?**~~ (06, "Questions" and "Risks"; 07, "The practice on
    2026-12-19")
    In 06, a small decision of an agent is a question that does not block, with a guess. The work continues, but
    the question stays in the inbox until the user answers. Magrathea went the other way: in auto mode the agent
    decides by written rules and records the decision.
    - A. A key of the project configuration: the subjects that an agent decides itself, each with its rule (a file
      of the project). The agent records the decision as an answered question with the mark "decided by the agent".
      The inbox lists these questions apart, and the user can open one again; this flags the task for the verifier,
      as an answer against a guess. Risk: a wrong rule makes many wrong decisions before the user reads the list.
    - B. No auto mode. Risk: the inbox grows; the user answers many questions whose guess was correct.
    - C. Auto mode as a setting of a session. Risk: the dispatcher starts the sessions, not the user.
    Recommendation: A.
    **Decision (user, 2026-12-20):** A. Rejected: no auto mode; auto mode as a setting of a session.
87. ~~**Does the integration keep the commits of a task branch?**~~ (06, "Code"; 07, "The practice on 2026-12-19" and
    gap 8)
    06 says "rebase, one commit for each task" for Magrathea, and `happiest-task` makes a squash. The rule of
    Magrathea and Hotblack is one commit for each finding or logical change, and a patch release needs these
    commits for a cherry-pick.
    - A. Three methods: `rebase` keeps each commit of the branch on the target, `squash` makes one commit (the
      behaviour of today), `merge` makes a merge commit. A project selects one. With `rebase`, the verifier also
      checks the message of each commit. Magrathea and Hotblack use `rebase`. Risk: a branch with "fix the fix"
      commits reaches the target; the brief must tell the implementer to clean the branch before `submit`.
    - B. Only the squash, and one task for each finding. Risk: a review round with 30 findings makes 30 tasks, 30
      reviews and 30 integrations.
    Recommendation: A.
    **Decision (user, 2026-12-20):** A. Hotblack and Magrathea use `rebase`. This corrects 06, "Code": the method
    `rebase` keeps the commits; the behaviour of `happiest-task` until now gets the name `squash`.
88. ~~**Which model do the sub-agents of a session with a role use?**~~ (06, "One backend entry and the role from the
    service"; 07, gap 9)
    The review skills of Magrathea start sub-agents with a named model. A role has one model in the configuration.
    - A. A role has a list of permitted models; the first is the model of the session. A sub-agent can use each
      model of the list. The limits of the model requests (02, "Limits") count all of them. Risk: a session uses the
      most expensive model of the list for all sub-agents.
    - B. One model for each role; a skill that names another model changes. Risk: a change in each project.
    Recommendation: A.
    **Decision (user, 2026-12-20):** A. Rejected: one model for each role.
89. ~~**How does happiest become open source?**~~ (01; ADR-0005)
    The first development used a cluster and a configuration repository of a company. The company agreed: the user
    takes happiest private and makes it open source.
    **Decision (user, 2026-12-20):** rewrite the git history before the publication (the author address, the names
    of the company in the commit messages). happiest stays usable for the company: the parts for a cluster with
    many users stay as options (the portal, Keycloak, the provisioning at the first login, a second instance). The
    names of the company and of its hosts go out of the tree. The steps are in 04, "Publication".
90. ~~**Which project is the first project of the work funnel?**~~ (07; 08)
    **Decision (user, 2026-12-20):** Hotblack, from its Phase 1 (08). Magrathea is more
    complex; it comes later (07; 04, step F7).
91. ~~**Where do the builds of the single-host instance run?**~~ (09; 02, "Build gate"; nixda)
    **Decision (user, 2026-12-20):** on the host of the instance first, with an overflow to EC2 through nixda (the
    hybrid mode of nixda with a new rule "local first").
92. ~~**Which builds of a session go through the build gate on the single-host instance?**~~ (09; questions 39 and 48)
    Question 48 sends only the derivations that need `kvm`. nixda refuses an input that the client built itself,
    and the Nix builder of a user builds without the sandbox of Nix (question 39).
    - A. All builds go through the gate to the Nix daemon of the host; the builder of the user builds nothing.
    - B. Only `kvm` builds; nixda trusts the key of the builder. Risk: it trusts builds without a sandbox.
    Recommendation: A.
    **Decision (user, 2026-12-20):** A, as an option of the manifest. Question 48 stays the default for other
    instances.
93. ~~**Which license has happiest?**~~
    **Decision (user, 2026-12-20):** MIT or Apache-2.0, at the choice of the user of the software, as Hotblack
    (`LICENSE-MIT`, `LICENSE-APACHE`).
94. ~~**Does the host of the instance upload its builds to a binary cache of the operator?**~~ (09, "Risk: code of
    an agent builds on the host")
    The Nix daemon of the host also builds derivations that a session wrote. An operator can have a cache that
    all hosts of the operator write to and trust.
    - A. No upload from this host; it still substitutes.
    - B. Upload, as the other hosts. Risk: the other hosts trust each path that this host builds.
    Recommendation: A.
    **Decision (user, 2026-12-20):** A.
95. ~~**Where does the public package of Happier come from?**~~ (04, "Publication", step P3)
    The flake input `mypackages` is a private repository of the user.
    - A. The package of Happier in the flake of happiest. Risk: two places with the package.
    - B. The user makes the repository of the packages public. Risk: all of it must be fit for a publication.
    Recommendation: A.
    **Decision (user, 2026-12-20):** A.
96. ~~**Where does the copy of the funnel state of a single-host instance go?**~~ (09, "Data on one host")
    - A. A timer pushes the state repository to a private git repository of the operator.
    - B. A timer copies it to another host of the user.
    - C. No copy for now.
    Recommendation: A.
    **Decision (user, 2026-12-20):** A, one time each day.
97. ~~**Can a session look into the sessions of the agents?**~~ (02, "MCP"; 06, "Configuration"; question 69)
    The proxy refused each read of a session with a role, and a session with a role had only `change_title`. The
    user wants to read the sessions of the agents from the session of the user, to learn from them.
    - A. The role `inbox` gets the read tools of Happier; the target is a session with a role in the same project.
      Risk: the text of a worker session reaches the session that records the answers of the user.
    - B. Each session without a role can read each session. Risk: a session outside a project reads the work of
      all projects.
    - C. No change: the user reads the sessions in the Happier app.
    Recommendation: A.
    **Decision (user, 2026-12-22):** the user asked for the function; built as A, the smallest of the options.
98. ~~**Does a project get a budget of tokens?** (06, "Configuration", "The budget")~~
    Built on 2026-12-22: a stop of the agents at a percent of a usage window of the subscription. The user also
    asked for a budget "per workspace per token increment". The proxy can count the tokens of each session from
    the model answers, and the service knows the project of each session.
    - A. A budget of tokens for each project. The agents of the project stop when it is used; the user gives the
      next amount (`happiest-funnel budget tokens +5M`). Risk: tokens of different kinds have different costs (a
      cached input token is cheap, an output token is expensive); the count needs weights to mean something.
    - B. As A, but the unit is the cost at the list prices of the provider (a number of dollars), also with a
      subscription. Risk: a table of prices in happiest that becomes old.
    - C. Only the count: `happiest-funnel budget` shows the tokens of each project and each task; no stop.
    - D. No token budget; the percent of the usage windows is sufficient.
    Recommendation: B with the count of C; the weights of A are the same table as the prices of B.
    **Decision (user, 2026-12-23):** B with the count of C. Built: 06, "Configuration", "The cost of a project".
99. ~~**What happens to a question that does not block when its task is done?** (06, "The third run", "Questions")~~
    The agent continued on its guess, and the task is integrated. The question stays open and goes before newer
    questions. In the third run a late answer against the guess made a finding task that started at once; the user
    did not want that work. 23 of 27 answers were the recommendation.
    - A. When the task is done, the service closes its open questions that do not block, with the guess as the
      answer and the mark "not confirmed by the user". The inbox shows them in a list "decided by the agent"; the
      user can open one again, and that makes a finding task in `draft`. Risk: a decision that the user never saw
      stays in the code until the user reads the list.
    - B. The questions stay open, but the inbox shows them last and in one line each, and a late answer against the
      guess makes the finding task in `draft` (the user starts it). Risk: the list of open questions grows.
    - C. No change.
    Recommendation: A.
    **Decision (user, 2026-12-23):** A. Built: 06, "The third run", "The decisions of 2026-12-23".
100. ~~**Can the session of the user change the repository itself?** (06, "The third run"; 08)~~
    The session of the user wrote skill files for the user and put them onto the target branch with
    `git update-ref`, without a check and without a review, from an old main checkout; it then made a second commit
    to correct the first one.
    - A. No. The brief says: never move a branch; a change that the user dictates becomes a task (role spec or
      implementer), with the review. Risk: slower for a small change.
    - B. A command for the session of the user: it commits on a branch `happiest/…` and makes a task in review, so
      that a verifier integrates it. Risk: new code; the author is the session of the user.
    - C. No change: the session can commit on the target branch. Risk: changes without a review and without the
      checks on the branch that all agents build on.
    Recommendation: A.
    **Decision (user, 2026-12-23):** A. Built (the brief of the role `inbox`): 06, "The third run".
101. ~~**Which question does the service make blocking?** (06, "Questions"; question 62)~~
    The rule of question 62 makes a question blocking when its text or its refs name an ADR or a requirement. In
    the third run a question that only cited an ADR as its reason parked a task for a night; the answers were the
    recommendations.
    - A. Only the refs count, not the text. The tool says: put an ADR into refs only when an option changes it.
      Risk: an agent leaves the ref out, and works on its guess for a decision of the user.
    - B. The rule stays, but the task is not parked: the agent continues, and `submit` is refused while such a
      question is open. Risk: a larger change; work on a guess that the user then changes.
    - C. No change.
    Recommendation: A.
    **Decision (user, 2026-12-23):** A. Built: 06, "The third run", "The decisions of 2026-12-23".
102. ~~**Does a task whose integration failed get the target for itself?** (06, "The third run", "Code")~~
    One task failed the integration 4 times: while its implementer made the rebase, verifiers integrated other
    tasks. Built on 2026-12-23: the rebase before `submit`, and the test of the integration before the review.
    - A. A reservation: after `integration_failed` of a task, no other task with the same target is integrated
      until this task is integrated or rejected, or 15 minutes are over. Risk: the other tasks wait.
    - B. No reservation; look at the next run with the two changes of 2026-12-23.
    Recommendation: B.
    **Decision (user, 2026-12-23):** B. No reservation; examine the next run.
103. ~~**Can a session clone a public repository of a configured git host without a token?** (02, "git"; ADR-0012)~~
    The proxy refuses each git request for a host without a token of the user, also the fetch of a public
    repository. The session of the user then read the files of a public repository with HTTPS requests, which
    are permitted.
    - A. Without a token the proxy forwards a fetch (`git-upload-pack`) with no credential; the host gives public
      repositories and refuses private ones. A push stays refused. Risk: a small change of what the gateway lets
      through; no more data than the HTTPS access gives.
    - B. No change.
    Recommendation: A.
    **Decision (user, 2026-12-23):** A. Built: 02, "git".
104. ~~**Who pushes the target branch to the remote?** (06, "Code"; question 53)~~
    The service pushed nothing, and no brief told a session to push. The release task told the user to fetch a commit
    that was only in the workspace. A task "push the branch" could not start, because the release was `complete`.
    **Decision (user, 2026-12-30):** `happiest-task integrate` pushes the target branch after each integration. The
    check of a release passes only with the commit on the remote. The release task has the exact commands. Built: 06,
    "Code".
105. ~~**Can the session of the user push a branch `happiest/…`?** (06, "The third run"; question 100)~~
    **Decision (user, 2026-12-30):** yes, a branch that exists, when the user asks. This changes question 100 for the
    push only: the session still makes no commit and moves no branch. Built (the brief of the role `inbox`).
106. ~~**Which SSH URLs of a git host go to the proxy?** (02, "Git"; 07 and 08, gap 1)~~
    **Decision (user, 2026-12-30):** also the URLs with the SSH user of the host: `sshUser` in `gitHosts`. Built.
107. ~~**How do commits of the user on `main` reach the agents?** (06, "Code")~~
    **Decision (user, 2026-12-30):** before new work, `happiest-task worktree` fetches and puts the new commits of the
    release branch into the target branch. The next task resolves a conflict, with its review. Built: 06, "Code".
108. ~~**Does a release that waits for the user hold back the next one?** (06, "Releases and the roadmap"; question
     71)~~
    **Decision (user, 2026-12-30):** no. Only an `active` release counts for the rule of question 71. Risk: the next
    release builds on work that the user did not accept yet. Built.
109. ~~**Can the user approve the push of a release to `main` in the inbox session?** (ADR-0020; questions 37, 68, 72)~~
    **Decision (user, 2026-12-30):** yes, one push of the checked commit for each approval. Agent default: a setting of
    the project (`release_push`), off until the user turns it on in the terminal. Built: ADR-0020.
110. ~~**How does the user remove a release?** (06, "Releases and the roadmap")~~
    The user moved the tasks of six releases into one. The five empty releases could not be removed.
    **Decision (user, 2026-12-30):** `cancel` also ends a release. Agent default: only without open tasks. Built.
111. ~~**Who activates the next release?** (06, "Releases and the roadmap"; questions 71 and 108)~~
    After a release, no session started, because no release was active, and nothing told the user.
    **Decision (user, 2026-12-30):** the inbox session offers it with a button. A project can set `release_auto`: the
    service then activates it. Off by default. Risk: the agents build on releases that the user did not see yet. Built.
112. ~~**What occurs with results of the builder that the build machine refuses?** (09, "One store, more than one
     workspace"; questions 44 and 92)~~
    A VM test of a workspace did not start, because an input was built before the workspace came onto the list.
    **Decision (user, 2026-12-30):** `"*"` in `buildWorkspaces` for all workspaces of a user, and the builder deletes
    results without a signature at its start. Built: 09.
113. ~~**How does the user see that a ready task waits, and when does a template task start?** (06, "Releases and the
     roadmap"; question 75)~~
    A ready task with an open dependency looked free: the inbox session said that an agent could take it. The slides
    task of a release was ready, without a dependency, before the work of the release started.
    **Decision (user, 2026-12-30):** the answers show `waits_for`, and a template can have `last`: its task waits for
    the other tasks of the release. Built: 06.
114. ~~**Which settings can the inbox session change?** (06, "Configuration"; ADR-0020)~~
    The user asked the inbox session if the next release starts by itself. The session could not see `release_auto`, and
    its guess was wrong. Most settings needed the terminal.
    **Decision (user, 2026-12-31):** the tool `settings` shows the settings and changes the keys that weaken no control.
    `release_push`, the checks, the permission mode, the credential and the branches stay with the terminal. Built: 06.
115. ~~**What does the user hear while the work runs?** (06, "What happiest tells the user by itself"; question 111)~~
    With auto mode a release started, and the user did not hear of it.
    **Decision (user, 2026-12-31):** a message to the inbox session when auto mode started a release, and a regular
    progress report, each 5 minutes by default, only to an idle session. Agent default: no report when nothing changed,
    because each report is a turn of the model. Built: 06.
116. ~~**How does the user hold a ready task back?** (06, "Task states")~~
    A ready task could only be cancelled. The answer "park the task until …" made the task ready again at once.
    `mark_ready` did not say that the release of the task was not active, and a new dependency of a running task gave no
    sign that the work continues.
    **Decision (user, 2026-12-31):** a ready task can go back to draft, `answer` has `park`, and the answers have a note
    in the two other cases. Built: 06.
117. ~~**How does the user see what a session of an agent works on?** (06, "The service in the cluster")~~
    A session of an implementer made 12 tool calls and wrote no text. Its title was "Funnel implementer: next task".
    **Decision (user, 2026-12-31):** the sessions of all roles describe their work. Agent default: at each new step, not
    at each tool call, because the text uses tokens. Each title starts with the type of the session, and an agent cannot
    change its title. Built: 06.
118. ~~**How does the user see that happiest stopped an agent, and why?** (06, "What happiest tells the user by itself")~~
    The usage reached the budget, and the dispatcher stopped a session in the middle of its turn. The app showed
    "Provider reported an error", and the user took it for a fault. No log had the reason.
    **Decision (user, 2026-12-31):** a message to the inbox session at the stop and at the end of the stop, the reason in
    the answers of `sessions` and `progress`, and the reason in the log. Built: 06.
119. ~~**Where do the progress reports go?** (06, "What happiest tells the user by itself"; question 115)~~
    The reports are good when the user wants to watch, and a disturbance in the inbox session when not. Happier 0.2.28
    cannot switch off the notifications of one session.
    **Decision (user, 2027-01-01):** a separate session of the type `updates` gets the reports and the done tasks.
    Without one there are no reports. Agent default: the user starts a session in the project and writes `updates`; the
    tool `start_updates` changes the role one time, and the role can only read the work funnel. A patch of Happier for
    the notifications is not built. Built: 06.
