# IDEA-0004: The container image from Nix

- Status: Promoted to ADR-0008
- Date: 2026-12-01
- Related ADRs: ADR-0003 (makes it easier), ADR-0004 (makes it easier), ADR-0007 (makes it easier), ADR-0008
  (promoted: k3s on dc1 preloads images from Nix; agentbot builds `claude-code` with the pinned SDK manifest)

## Idea

Build the image with `dockerTools` and `buildNpmPackage` (the adapter with its `package-lock.json`) instead of
`image/Containerfile`.

## Reason

A reproducible image with pinned versions. The VM tests could use the real image (without Claude turns).

## Notes

- The Agent SDK package has a native binary of approximately 400 MB for each platform.
- The wrapper mounts the `/nix/store` of the host over the `/nix/store` of the image (spike `sandbox-vm`). Thus,
  an image from Nix needs an other mount (only the closures that the session needs) or files outside the store.
- The adapter has a new release almost each day. An update procedure must change the lock file and the hash.
