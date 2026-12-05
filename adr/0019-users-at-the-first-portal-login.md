# ADR-0019: The parts of a user come at the first portal login (instance happiest-next)

- Status: Proposed
- Date: 2026-12-05

## Context

ADR-0014 (Proposed): the admin adds a user to Keycloak and to the Nix list, and deploys; the user then connects the
daemon in the portal. The user wants to add a user only in Keycloak, with the groups, and without a deploy
(questions 77 to 79). The instance `happiest-next` (02, "Delivery") has no portal yet.

## Decision

- For the instance `happiest-next`, the Keycloak group is the list of users. A member of `happiest-users` gets the
  parts of happiest (the namespace, the daemon, the Nix builder, the volumes, the role, the quota, the network
  policies) at the first login in the portal of the instance. No deploy and no Nix list for a new user.
- A **provisioner** makes the parts. It is its own component in the namespace of the portal, with the only
  ServiceAccount that can make namespaces and role bindings of the instance. An admission policy limits it to the
  objects of happiest of the shape that the manifest describes.
- The provisioner makes the objects from a template that Nix renders with the manifest, for a placeholder user.
  Thus one definition of the parts of a user stays: `lib.mkK3sManifest`.
- The portal gives the provisioner the access token of the login. The provisioner checks the token itself (the
  signature, the issuer, the expiry, the group) and makes only the parts of the user of the token.
- No deprovisioning for now: the admin removes a user (`happiest remove`). The removal comes with SCIM
  (IDEA-0015): then a user that leaves the group stops at once, and the data stays until `happiest remove`
  (question 78).
- The instance `happiest` does not change: its users stay in the Nix list.

## Consequences

- The admin adds a user in Keycloak (group `happiest-users`). The user opens the portal of `happiest-next`, waits
  for the daemon, and approves its pairing link.
- A new component with high rights: the provisioner. The admission policy and the check of the token are its
  limits. A fault in it can make objects of happiest for a member of the group, not more.
- The portal of `happiest-next` needs its Keycloak client (made once by the admin) and its route.
- A user removed from Keycloak keeps a running daemon until the admin runs `happiest remove` (no deprovisioning).
- The monitoring addon gets its targets from the Nix list: users of the provisioner are not scraped yet.

## Related ideas

- IDEA-0015 (SCIM provisioning): adds the deprovisioning and the provisioning without a login.
