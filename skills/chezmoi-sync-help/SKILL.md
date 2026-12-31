---
name: chezmoi-sync-help
description: >-
  Use only for chezmoi-sync workflows that need judgment beyond CLI help:
  reviewing pending changes, deciding whether to apply, or inspecting a failed
  or interrupted sync. Skip command and flag lookups, native chezmoi, and
  general dotfile management.
---

# chezmoi-sync

For commands, options, and syntax, use `chezmoi-sync --help` or the relevant subcommand's `--help`.

## Daily commands

- `chezmoi-sync status [--json] [path ...]`: Inspect pending changes.
- `chezmoi-sync sync [--dry-run | --apply] [--json] [path ...]`: Preview by default. With `--apply`, recompute the plan and write eligible changes. Check [Before applying](#before-applying) first.

Brackets mark optional arguments. Use at most one of `--dry-run` and `--apply`. `[path ...]` accepts zero or more destination paths, such as `.gitconfig`. Omit paths to select all pending changes. Templated ignore rules and removal rules require explicit paths.

## Before applying

Preview the exact paths you intend to change. Back up home and source changes you want to keep before using `--apply`; sync does not create backups or roll back writes. Check home edits for secrets before capturing them into the source. Account for any hooks or Git automation enabled in your chezmoi settings.

## Quick lookup

- Need the reason a file was marked `review`? Run `chezmoi-sync status -v` or narrow it to one file, for example `chezmoi-sync status -v -- .gitconfig`.
- No output, a rejected path, or a blank home edit? See [Selection and review](references/selection-review.md).
- Edited the rendered output of a template? See [Template review](references/template-review.md).
- Apply failed or was interrupted? See [Stopped sync](references/stopped-sync.md) before retrying.
