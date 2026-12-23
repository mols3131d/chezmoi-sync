---
name: chezmoi-sync-help
description: >-
  Choose a chezmoi-sync command, interpret a sync plan, and recover
  from blocked or partial writes.
---
# chezmoi-sync

## Daily commands

| Command | Task |
| --- | --- |
| `chezmoi-sync status` | Check which side changed. |
| `chezmoi-sync update` | Pull the source checkout without changing home files. |
| `chezmoi-sync sync --dry-run [path ...]` | Preview changes and run Betterleaks. |
| `chezmoi-sync sync --apply [path ...]` | Write and verify the reviewed changes. |

Omitting paths selects all pending changes. See `chezmoi-sync <command> --help` for options and examples.

## Quick lookup

| Signal | What to check |
| --- | --- |
| `re-add` | Home → source. Confirm the edit belongs in shared settings. |
| `apply` | Source → home. Check `git log -- <source>` if a rollback is possible. |
| `review` | Inspect `chezmoi diff <target>`. Merge ordinary files if both edits matter. |
| Edited template output | Find the template with `chezmoi source-path <target>` and edit it or its data. |
| Missing home file | Confirm whether deletion was intentional before restoring it. |
| `behind` or blocked update | Inspect `git status -sb` in the source checkout. Preserve local work before pulling. |
| Betterleaks finding | Report only the path and rule ID if known. Keep secret values private. |
| Partial write | Recheck `chezmoi-sync status` and `git diff` in the source checkout. Preview remaining paths before retrying. |
