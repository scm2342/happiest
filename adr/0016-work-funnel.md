# ADR-0016: A work funnel: agents do not wait for answers

- Status: Proposed
- Date: 2026-12-05

## Context

The user wants to write specifications while some agents implement and verify (the document "Agent work funnel:
build spec v1", 2026-12-05; 06 calls it the funnel specification). Today an agent stops at the end of each turn,
and when it has a question. The user must then tell each session to continue.

The funnel specification describes a service on one machine. happiest runs the sessions in pods on k3s, and only
Happier starts a session (ADR-0008). The session pod has no secret and reaches the model, git and MCP only through
`happiest-proxy` (ADR-0012).

## Decision

- happiest gets a coordination service, `happiest-funnel`: tasks and questions as work items, roles, leases and a
  Definition of Ready (06).
- A question parks one task. The agent takes the next task that is ready.
- The service is the only writer of the coordination state. The state is a git repository on a volume that no
  session pod mounts. Git is not the channel between the agents.
- A session reaches the service only through routes of `happiest-proxy`: an MCP server and the hooks of Claude
  Code. The proxy sets the identity, the role and the project of the session. A session does not select its role.
- The service is the only place of enforcement. The hooks and the settings in a session pod are not a boundary.
- The harness stays Claude Code through `claude-agent-acp` (ADR-0018). The hooks SessionStart and Stop replace the
  "please continue" of the user.
- The service starts no sandbox. Only the launcher knows the runtime (ADR-0009).
- The push filter stays (question 37): task branches are `happiest/<task ID>`.
- Happier stays as it is.
- ADRs, ideas and plans of a project stay in the project repository. The state has tasks, questions, sessions and
  the configuration (question 51).
- The service mounts no workspace and runs no git command on the files of a project. The sessions do the git work;
  the service records branch names and commit IDs (question 61).
- An approved commit goes onto the branch `happiest/integration`. The user merges it into `main` (question 53).
- The model credential of a session is a setting (ADR-0018; question 50).
- One service for each user, a container in the daemon pod (question 57).
- One worktree for each task in the workspace of the project. The verifier is a check of quality, not a security
  boundary (question 52).
- The user answers through a session with the role `inbox` in Happier, and in the terminal of the daemon pod. This
  session is an agent (question 54).
- A dispatcher in the daemon pod starts the sessions and starts them again, with the Happier CLI (question 55).

- The service stores no credential (question 59). The environment of a session is the `.envrc` of its workspace
  (question 60).
- The agent decides if a question blocks its task. The service makes a question blocking when it refers to an ADR,
  a requirement, or a subject on a list of the project (question 62).
- The publish step writes only the state at a release (question 58).
- A release is an item with an order, a target branch and a Definition of Done. The user sets the order of the
  work. The service says when a release is ready, and makes one release task for the user (questions 65 to 68).

The user answered questions 50 to 68 on 2026-12-05 (05). This ADR stays Proposed until the spikes F0-1 to F0-5 pass
and the exit test of 07 passes on dc1 (04, phase 3).

## Consequences

- A new part with state: a container and a PVC for each user, two routes of the proxy, a hook program and managed
  settings in the session image.
- The rule of ADR-0005 "commit on `main`" does not apply to a project that the funnel manages: a task has a branch.
  ADR-0005 stays valid for happiest itself until the user decides to manage happiest with the funnel.
- A project that the funnel manages must change its own rules for agents (07: the AGENTS.md of Magrathea).
- Some sessions run at the same time: more load on the quota, the Nix builder and the limits of the subscription.
- The rules of the subscription for unattended sessions are not clear. ADR-0018 makes the credential a setting.
- A role has a `may` list that the service enforces. This is a second boundary beside the sandbox.
- A project has one user. A project that some users share is not possible with one service for each user.
- New rows in the table "kagent fit" (02).

## Related ideas

- IDEA-0001 (kagent as the runtime): no change of the seam. The hooks and the MCP server must operate in the
  sandbox of kagent.
- IDEA-0006 (merge requests through the proxy): makes it more useful. A request for the integration branch.
- IDEA-0010 (build machines): the funnel depends on it for the checks of Magrathea, and raises the load.
- IDEA-0011 (other harnesses and models for a role): a role can get a field for the harness; ADR-0018 prevents it
  now.
- IDEA-0012 (shared grants and token exchange): the part of the funnel specification that this decision does not
  take.
- IDEA-0013 (the inbox in the Happier app): replaces the session with the role `inbox`, if Happier gets an
  extension point.
- IDEA-0014 (OCI images of users as environments): not taken now; the roles do not prevent it.
