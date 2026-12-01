# 05 – Open questions

Phase 0 and 1 (refer to 04):

1. **One sandbox for each session, or one for each project?** Context: 02, ADR-0007. A sandbox for each session
   isolates the sessions from each other. A long-lived sandbox for each project (the Happier daemon in a VM or a
   gVisor container) is simpler and uses the built-in Claude integration of Happier, but the sessions of a project
   share it. Recommendation: one for each session (the current wrapper).
2. **Happier Cloud or a self-hosted Happier relay?** Context: 01. The data is end-to-end encrypted in both cases.
   Recommendation: Happier Cloud in Phases 0 and 1; decide again for Phase 2.
3. **Claude subscription (setup token) or API key?** Context: 02 "Auth". The Anthropic documentation of the Agent
   SDK does not permit a claude.ai login for third-party products. The case "one user, own subscription, own
   tool" is not clear. Recommendation: the setup token for the tests; an API key for unattended use until the
   terms are clear.
4. **Only Claude Code, or also Codex and other agents?** Context: 01 "Non-goals". Recommendation: only Claude Code
   until Phase 2. Other ACP agents can use the same wrapper with an other image.
5. **One user or more users?** Recommendation: one user.
6. **Which host is the central host?** Context: 04 Phase 2. The goal "the agent works when I am offline" needs an
   always-on host. Recommendation: an always-on NixOS host; this laptop only in Phases 0 and 1.
7. **Restrict the egress of the sessions?** Context: IDEA-0003. Recommendation: not in Phases 0 and 1; decide for
   Phase 3.
8. **The Happier daemon outside nono?** Context: 02 "Known limits". The daemon must start podman. Recommendation:
   run the daemon outside nono; the isolation of the agent moves to gVisor. The alternative is a nono profile that
   permits podman (`/etc/containers`, `/run/user/$UID`, `~/.local/share/containers`).
9. **Design priorities?** Context: AGENTS.md "Design rules". Recommendation: an ADR as in magrathea: isolation and
   security first, then ease of use, then all other properties.
