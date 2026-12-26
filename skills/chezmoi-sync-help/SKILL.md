---
name: chezmoi-sync-help
description: >-
  Choose chezmoi-sync commands and options to inspect, preview, or sync
  managed files.
---
# chezmoi-sync

## Daily commands

| Command | Task |
| --- | --- |
| `chezmoi-sync status` | Check which side changed. |
| `chezmoi-sync update` | Pull the source checkout without changing home files. |
| `chezmoi-sync sync --dry-run [path ...]` | Check selected changes without writing files. |
| `chezmoi-sync sync --apply [path ...]` | Write and verify the reviewed changes. |
| `chezmoi-sync recover path` | Check one unfinished write without changing anything. |
| `chezmoi-sync recover --apply path` | Confirm or repair the recorded baseline after review. |

Omitting paths selects all pending changes.

## Quick lookup

| Command | Task |
| --- | --- |
| `chezmoi-sync --help` | List commands. |
| `chezmoi-sync help <command>` | Show options and examples for one command. |
| `chezmoi-sync status <path>` | Inspect one managed file. |
| `chezmoi-sync status --json` | Read the change plan as JSON. |
| `chezmoi-sync sync --dry-run --json` | Read the preview and check results as JSON. |

## Selection and recovery

- `status` accepts unchanged managed files and lists only pending changes. An explicit sync rejects the selection if any named file has no change. Both commands reject invalid and unmanaged paths.
- `??` marks an entry left for manual review, including unfinished writes, modifiers, encrypted files, external files and files inside `external_` directories. Select ordinary files explicitly. External archives and templated external manifests can trigger downloads during discovery, so they block the whole plan.
- A full status or sync flags disagreements between a full listing and checks with path arguments. With modifiers, external directories or unfinished writes, it defers templates for review and can require explicit paths if there are dynamic ignore rules or removal files. Use `status PATH` to inspect a file and `recover PATH` to inspect an unfinished write.
- Sync checks the full text with Betterleaks under both slash-separated paths relative to home and to the Git working tree. Resolve conflicts, unsafe directory permissions and changes to the active chezmoi configuration separately.
- If a static `.chezmoiignore` rule selects a file but excludes its parent directories, create those directories before deploying the file. On Unix, keep the excluded directories private to the owner.
- When recording a home edit, sync applies chezmoi's effective umask without widening existing source permissions. On Linux, handle files with special permissions, user extended attributes or a different replacement owner or group manually.
- Review a blank home edit before capturing it. An ordinary source containing only whitespace tells chezmoi to remove the destination. Use the `empty_` attribute on the source if you intend to keep the file.
- In a sync report, `checked` indicates preflight success. `applied` lists verified writes. `unverified` lists writes needing inspection, including templates invalidated by later writes. `failed` identifies an attempted file that was not installed. `skipped` lists later paths that were never attempted.
- After writing, a full sync checks for additional changes such as a previously clean template with a changed input. It lists these in `remaining` and exits with an error so you can review them. An explicit selection stays within its original scope. If the final status check fails, the report moves writes to `unverified` and retains any other pending changes already observed. Inspect the paths again after resolving the error.

## Recover an interrupted write

1. Stop other writers. Keep the private `.chezmoi-sync` directory in the destination root intact. Run `chezmoi-sync status --json` to see `recovery` records even if both files now match. An interruption can leave several records. Inspect and confirm each path separately. An unfinished path blocks a full sync, update and sync selections that include it, its ancestors or its descendants. If `parents` lists a directory whose baseline is missing, writes under it are also blocked. Unrelated paths can still be selected explicitly.
2. Check `path`, `action`, `earlier` and `later` for the interrupted batch. The `stage` location is relative to the home directory for `apply` and the Git working tree for `re-add`. It may already be gone. If present, compare `original` and `new` with both live files. Preserve any edits and move the retained directory somewhere safe outside the checkout. Never commit staged copies.
3. Run `chezmoi-sync recover path` using the home path. If a file is missing, its permissions changed or the files disagree, decide which changes to keep. Reconcile the files and any listed parents manually and verify the intended state with chezmoi before retrying recovery. A missing name might be an intentional deletion.
4. When the check passes, run `chezmoi-sync recover --apply path`. It confirms the current baseline or records the exact checked result when the previous baseline is still intact. If you have already completed a removal in chezmoi, both files, the mapping, the staging directory and the baseline must all be absent. Recovery does not copy, remove or roll back either file. It lists the confirmed path in `recovered`.
5. Run `chezmoi-sync status` again and preview the paths you still want. A new sync makes a new plan and can include edits made since the interruption.
