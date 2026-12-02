# IDEA-0008: Large data in workspaces

- Status: New
- Date: 2026-12-02
- Related ADRs: ADR-0015 (each workspace has its own size)

## Idea

Support workspaces with large data (data sets, large binary files, some GB): sizes for each workspace, transfer
through the sync (ADR-0015) instead of the Happier app, exclusions from the backup (IDEA-0007).

## Reason

The transfer of Happier through the relay has a limit (2 GiB by default). Large data fills the disk of dc1.

## Notes

- The user (2026-12-02, question 28): an idea for later.
