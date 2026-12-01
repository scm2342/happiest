# 05 – Open questions

Questions 1 to 9 are from 2026-11-25 (ADR-0007); 10 to 16 are for ADR-0008. The user answered questions 1, 2, 4, 5,
6 and 10 to 17 on 2026-12-01. Open: question 9.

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
9. **Design priorities?** Context: AGENTS.md "Design rules". Asked twice on 2026-12-01; no answer yet.
   Recommendation: an ADR as in magrathea: isolation and security first, then ease of use, then all other
   properties. Until the answer: the design rules of AGENTS.md apply.
10. ~~**Which credential does the agent gateway use for happiest, and who pays?**~~
    **Decision (user, 2026-12-01):** the Claude subscription of the user, a setup token; `happiest-proxy` injects
    it (ADR-0011, ADR-0012, spike K0-3).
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
