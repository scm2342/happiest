# ADR-0015: Workspaces: one PVC for each workspace, an agent sees only its workspace

- Status: Proposed
- Date: 2026-12-02

## Context

Before this ADR, each user has one PVC `happiest-workspaces-<user>` with one directory for each project. Each session
pod mounts the full PVC. Thus an agent in project A can read and change project B. Files come into a workspace only
through git or through the agent.

The user wants (2026-12-02):

- Work with files that is very easy, not only through git.
- Persistent workspaces for agents that live long (kagent, later).
- Data moves from one workspace to another only by the user, not by an agent. It is not a feature.
- Work in the local IDE of the laptop.

Facts from the documentation of Happier (2026-12-02): the app can browse, search, show, edit, upload (also
folders, web only) and download (also as zip) the files of a session workspace, end to end encrypted, direct or
through the relay (2 GiB by default). The handoff of a session to another machine (with the workspace files) is
only for the providers of Happier (Claude, OpenCode, Codex), not for a custom ACP backend.

## Decision

1. **A workspace is an object of its own.** It has a name, one PVC, a size and a life cycle. Sessions, and later
   kagent agents, use a workspace. The workspace stays when a session or an agent stops.
2. **One PVC for each workspace** (question 27).
3. **A session pod mounts only its workspace** (question 26). Only the user moves data from one workspace to
   another: with the file functions of the Happier app, or in the terminal of the daemon pod (which sees all
   workspaces of the user).
4. **The Happier app is the first way to work with files** (no new component).
5. **Sync with the laptop, as an option for each workspace** (question 25): Syncthing in the daemon pod syncs one
   workspace with one folder on the laptop. `.git` is not synced. The pairing uses the device ID of Syncthing (the
   portal of ADR-0014 shows it). The user needs no access to the cluster.
6. **The user deletes a workspace** (questions 40 and 42): a command in the terminal of the daemon pod. It refuses
   while a session uses the workspace. The data goes into a trash for 7 days; then a job deletes it. During this time
   the admin can restore it (02, "Deletion").

## Consequences

- Good: an agent cannot change another workspace.
- Good: each workspace has its own size, and later its own snapshot and backup (IDEA-0007).
- Good: a kagent agent can refer to the PVC of its workspace.
- Bad: more objects in the cluster. A new workspace needs a new PVC, and the daemon pod must mount it (Happier reads
  the files in the daemon pod). A new workspace: a command in the terminal of the daemon
  pod makes the PVC, then a rollout of the daemon pod (question 29). Each new workspace is a short interruption.
- Risk: with sync, the user and the agent can change the same file at the same time. Syncthing keeps a conflict
  copy; the user must merge it.
- Risk (checked on 2026-12-03, Happier 0.2.24): the MCP server of Happier has no file tools, but tools that start
  a session in any directory, send a prompt to another session, and read other sessions. happiest-proxy now
  permits only `change_title` (02, "MCP"). The user decided on 2026-12-05 (question 38): all tools for a session
  without a role of the work funnel, as a setting. Such a session can then start a session in another workspace;
  the limit is the account setting of Happier for the directories. Decision 3 stays for the mounts of a pod.
- Risk: the Nix builder of a user runs the builds of all workspaces and sees them (question 39).
- Risk: the trash needs a job with rights on the PVs of the cluster (they are not in a namespace). An admission
  policy limits it to the released workspace volumes of happiest, and to the reclaim policy.

## Related ideas

- IDEA-0001 (kagent as the runtime): easier. An agent refers to the PVC of its workspace.
- IDEA-0007 (backup of the workspaces): easier. One PVC for each workspace.
- IDEA-0008 (large data in workspaces): no change. The size of each workspace is separate.
- IDEA-0009 (a Nix binary cache on dc1): no change. The environments of the workspaces (02, "Environments") work
  without it; the cache makes them start faster.
