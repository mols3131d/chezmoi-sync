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
- `??` marks an entry left for manual review, including modifiers, encrypted files and external files. Select ordinary files explicitly. External archives and templated external manifests can trigger downloads during discovery, so they block the whole plan.
- Sync checks the full text with Betterleaks under both slash-separated paths relative to home and to the Git working tree. Resolve conflicts, unsafe directory permissions and changes to the active chezmoi configuration separately.
- Review a blank home edit before capturing it. An ordinary source containing only whitespace tells chezmoi to remove the destination. Use the `empty_` attribute on the source if you intend to keep the file.
- In JSON, `checked` indicates preflight success. `applied` lists verified writes. `unverified` lists writes needing inspection, including templates invalidated by later writes. Run `status` again before retrying.
- If interrupted, inspect any `.chezmoi-sync-*/original` file next to the target. Compare it with the current file before restoring an edit. Avoid running other writers during sync.
