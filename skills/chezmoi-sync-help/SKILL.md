---
name: chezmoi-sync-help
description: >-
  Use chezmoi-sync to identify which side changed, preview bidirectional
  dotfile sync, and troubleshoot blocked writes.
---
# chezmoi-sync

## Daily commands

| Command | Task |
| --- | --- |
| `chezmoi-sync status [path ...]` | Show planned actions relative to the last chezmoi write. |
| `chezmoi-sync update` | Pull into a clean source checkout and refresh the plan without applying it. |
| `chezmoi-sync sync --dry-run [path ...]` | Check the plan for conflicts and Betterleaks findings. |
| `chezmoi-sync sync --apply [path ...]` | Apply and verify the selected changes. |

Use exact home-relative or absolute destination paths. Omit paths to select all changes.
`sync` defaults to a dry run. Place `--json` before paths for structured output.

## Quick lookup

| Signal | Meaning |
| --- | --- |
| `re-add` | Capture a home edit in the source checkout. |
| `apply` | Write the rendered source to the home directory. |
| `review` | Sync stops before writing. Inspect the affected file with `chezmoi diff <target>`. |
| `behind` | The checkout trails its cached upstream. Update and review the new plan. |

## Common decisions

- Check Git history before treating a source change as a newer version.
- For Betterleaks findings, report the affected path without exposing secret values.
- After a partial failure, rerun `chezmoi-sync status` and inspect `git diff` in the source checkout before retrying.
