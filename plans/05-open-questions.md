# 05 – Open questions

Phase 0 and 1 (refer to 04). Questions 1 to 9 are from 2026-11-25 (ADR-0007); 10 to 16 are for ADR-0008.

1. **One sandbox for each session, or one for each project?** Context: 02, ADR-0008. A sandbox for each session
   isolates the sessions from each other. A long-lived sandbox for each project (the Happier daemon in a VM or a
   gVisor container) is simpler and uses the built-in Claude integration of Happier, but the sessions of a project
   share it. Recommendation: one for each session (a session pod, 02).
2. **Happier Cloud or a self-hosted Happier relay?** Context: 01. The data is end-to-end encrypted in both cases.
   Recommendation: Happier Cloud in Phases 0 and 1; decide again for Phase 2.
3. ~~**Claude subscription (setup token) or API key?**~~ **Replaced by question 10** (2026-12-01, ADR-0008).
   Context: 02 "Auth" (ADR-0007). The Anthropic documentation of the Agent SDK does not permit a claude.ai login
   for third-party products. The case "one user, own subscription, own tool" is not clear. Recommendation: the
   setup token for the tests; an API key for unattended use until the terms are clear.
4. ~~**Only Claude Code, or also Codex and other agents?**~~ **Decision (user, 2026-12-01):** only Claude Code until
   further notice; other agents later (ADR-0011). Context: 01 "Non-goals". Recommendation: only Claude Code
   until Phase 2. Other ACP agents can use the same wrapper with an other image.
5. **One user or more users?** Recommendation: one user.
6. ~~**Which host is the central host?**~~ **Decision (user, 2026-12-01):** the k3s cluster on dc1 (ADR-0008).
   Context: 04 Phase 2. The goal "the agent works when I am offline" needs an always-on host. Recommendation: an
   always-on NixOS host; this laptop only in Phases 0 and 1.
7. ~~**Restrict the egress of the sessions?**~~ **Replaced by question 13** (2026-12-01).
   Context: IDEA-0003. Recommendation: not in Phases 0 and 1; decide for Phase 3.
8. ~~**The Happier daemon outside nono?**~~ **Obsolete (2026-12-01):** the daemon runs in the cluster (ADR-0008).
   Context: 02 "Known limits". The daemon must start podman. Recommendation:
   run the daemon outside nono; the isolation of the agent moves to gVisor. The alternative is a nono profile that
   permits podman (`/etc/containers`, `/run/user/$UID`, `~/.local/share/containers`).
9. **Design priorities?** Context: AGENTS.md "Design rules". Recommendation: an ADR as in magrathea: isolation and
   security first, then ease of use, then all other properties.
10. ~~**Which credential does the agent gateway use for happiest, and who pays?**~~ **Decision (user, 2026-12-01):**
    the Claude subscription of the user, a setup token; the launcher proxy injects it (ADR-0011, spike K0-3). Context: 02 "Session pod",
    ADR-0008. The gateway of dc1 injects an API key (Secret `anthropic`). A personal subscription through the
    gateway is not tested and is unclear under the Anthropic terms; kagent takes only an API key (ADR-0009).
    Recommendation: an API key through the gateway, with its own key or budget for happiest.
11. **The Happier daemon in the cluster, or on the host dc1?** Context: 02 "Happier daemon". In the cluster, it is
    an addon like the others and the launcher uses the k8s API with a service account. On the host, it needs a
    kubeconfig and is outside the delivery of the addons. Recommendation: in the cluster.
12. **Workspaces and git: which repositories, and may a session push?** Context: 02 "Storage". The git route of the
    gateway gives fetch of exactly one GitLab repository for each token. An interactive session wants to commit and
    push, often in more than one repository. Recommendation: Phase 1 with fetch through the gateway and commits in
    the workspace only (you push from a trusted place); a push route for branches with a prefix
    (`happiest/…`) on the gateway in Phase 2.
13. **Egress of the session pods: gateway only, or more?** Context: 02 "Session pod", IDEA-0003. The platform
    default is DNS and the gateway only, with the package cache for npm, Maven and PyPI. Web search and
    documentation fetches of Claude Code then do not work. Recommendation: gateway only; add routes on the gateway
    when a need is real.
14. **Happier relay: Happier Cloud, or self-hosted on dc1?** Context: question 2. dc1 has the gateway and the
    Cloudflare tunnel for a public endpoint. Recommendation: Happier Cloud in Phases 0 and 1 (end-to-end encrypted);
    decide again for Phase 2.
15. **Keep the podman local backend?** Context: 02 "Local backend". Recommendation: keep it and its VM test until
    Phase 1 runs on dc1, then delete it. Do not run S0-3.
16. **Which skills, CLAUDE.md and settings must a session have?** Context: 02 "Session pod". The pod sees no home
    directory. Recommendation: a list in the manifest builder (a ConfigMap from Nix), empty at the start.
