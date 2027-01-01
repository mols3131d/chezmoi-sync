# Check a stopped sync

Sync stops attempting writes when a check, write, or verification fails. Earlier writes can remain in place. A process interruption may leave no report.

1. If you have a report, `applied` lists verified writes. Inspect both the home and source files for each `failed` or `unverified` path before retrying. Human-readable output labels unverified paths `written, recheck`. `skipped` includes paths marked `review` and later paths that sync did not attempt. If there is no report, inspect both sides for the paths you selected.
2. Resolve the error and reconcile any partial changes. Use your own backups if you need to undo a write.
3. Run `chezmoi-sync status -v`. Run `chezmoi-sync sync --dry-run -- PATH` for a remaining path, then review the new plan before applying it.
