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
