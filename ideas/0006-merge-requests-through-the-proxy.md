# IDEA-0006: Merge requests and pull requests from a session

- Status: New
- Date: 2026-12-01
- Related ADRs: ADR-0008, ADR-0012 (makes it easier: `happiest-proxy` holds the credentials of the hosts), ADR-0016
  (makes it more useful: a request for the integration branch of the work funnel, question 53)

## Idea

Let a session open a merge request (GitLab), a pull request (GitHub, Gitea) or a draft of it, for its pushed
`happiest/…` branch. `happiest-proxy` gets an API route for each host with a small allowlist of API calls, or an
MCP server with one tool "open a request for this branch".

## Reason

Git push is the same on all hosts (02, "Git"); a merge request is not. Today the user opens it in the web
interface.

## Notes

- This is the first part that needs code for each host (three APIs).
- The allowlist must not permit a merge, a change of settings or a change of protected branches.
