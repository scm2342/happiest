# IDEA-0014: OCI images of users as environments

- Status: New
- Date: 2026-12-05
- Related ADRs: ADR-0008 (prevents it now: images only from Nix, nothing from a registry), ADR-0014 (the admission
  policy permits only the session image), ADR-0016 (the work funnel uses the `.envrc` of the workspace)

## Idea

Let a user bring an OCI image as the environment of a role or of a workspace, as the funnel specification (06)
describes it: the tools in the image, local MCP servers as commands in the image, plugins and skills as
directories. happiest adds the harness, `acp-bridge` and the hook program if the image does not have them.

## Reason

A project without Nix has its tools in an image already. A `.envrc` is then more work for the user.

## Notes

- The user decided (question 60, 2026-12-05): not now; possibly later.
- It needs a registry or an import of images, a change of the admission policy `happiest-session-pods`, and a rule
  for images with unknown content (ADR-0013: a question for the user).
- An image must have no secret. The credentials stay in `happiest-proxy`.
