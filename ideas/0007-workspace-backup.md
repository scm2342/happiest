# IDEA-0007: Backup of the workspaces

- Status: New
- Date: 2026-12-02
- Related ADRs: ADR-0015 (one PVC for each workspace makes a backup for each workspace possible)

## Idea

Make a backup of each workspace at regular intervals, for example with restic to the MinIO on dc1, or with
snapshots of the volumes.

## Reason

The workspaces are `local-path` volumes on one node. Data that is not in git (documents, notes, results) is lost
when the disk fails. Agents that live long (kagent) make more such data.

## Notes

- The user (2026-12-02, question 28): an idea for later.
- Open: the target of the backup, the interval, the retention, the restore by the user without access to the
  cluster.
