# IDEA-0015: Users from Keycloak through SCIM

- Status: New
- Date: 2026-12-05
- Related ADRs: ADR-0019 (makes it easier: the provisioner and the template of the parts of a user), ADR-0014 (the
  users are in Keycloak)

## Idea

Keycloak sends the changes of the users and groups to happiest through SCIM 2.0. The provisioner of ADR-0019 gets a
SCIM endpoint:

- A new member of the group: the provisioner makes the parts of the user at once, also without a portal login.
- A user that leaves the group, or is deactivated: the daemon stops at once (zero replicas, the session pods go);
  the data stays until the admin runs `happiest remove` (question 78).

## Reason

The user plans SCIM (2026-12-05). Without deprovisioning, a user that leaves keeps a running daemon that the
Happier account of the user controls.

## Notes

- Keycloak has no SCIM client in the core; an extension or a SCIM bridge is necessary. The Keycloak of dc1 has an
  outbound SCIM extension already (seen 2026-12-06: the options `spi-scim-outbound--default--*`, now permitted only
  for the host `floci`, a stand-in of AWS IAM Identity Center for a test of the work of the user). The provisioner
  could be one more target of it.
- The SCIM endpoint needs its own authentication (a token of Keycloak), and must stay inside the cluster or behind
  the gateway.
- The same deprovisioning can later apply to the instance `happiest`.
