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

- `chezmoi-sync status`: See which files have pending changes.
- `chezmoi-sync sync --dry-run -- PATH`: Preview the change for one destination path.
- `chezmoi-sync sync --apply -- PATH`: Apply the previewed selection after checking [Before applying](#before-applying).

## Before applying

Preview the exact paths you intend to change. Omitting paths selects all pending changes. Back up home and source changes you want to keep before using `--apply`; sync does not create backups or roll back writes. Check home edits for secrets before capturing them into the source. Account for any hooks or Git automation enabled in your chezmoi settings.

## Quick lookup

- Need the reason a file was marked `review`? Run `chezmoi-sync status -v -- PATH`.
- No output, a rejected path, or a blank home edit? See [Selection and review](references/selection-review.md).
- Edited the rendered output of a template? See [Template review](references/template-review.md).
- Apply failed or was interrupted? See [Stopped sync](references/stopped-sync.md) before retrying.
