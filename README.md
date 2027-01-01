# chezmoi-sync

chezmoi-sync shows which changes to deploy from your chezmoi source, which home edits to capture, and which files need review.

## Installation

Install with Go 1.27.5 or later.

```sh
go install github.com/mols3131d/chezmoi-sync@latest
```

### Upgrading from a version with recovery

This version removes automatic snapshots, write journals, and the `snapshot`, `restore`, and `recover` commands. It does not migrate existing recovery data.

Before upgrading, use your installed version to resolve any unfinished writes with `recover` and restore any snapshot you still need. Keep the destination's `.chezmoi-sync` directory private and out of Git: snapshots can contain plaintext secrets.

## First sync

Keep chezmoi on your `PATH` and use a trusted source. Sync uses your existing chezmoi settings, including hooks and Git automation if enabled.

List pending changes, then preview a managed file, such as `.gitconfig`:

```sh
chezmoi-sync status -v
chezmoi-sync sync --dry-run .gitconfig
```

Sync previews by default. Before applying, stop other programs that write to the files and back up any home or source changes you want to keep. Sync does not create backups or undo earlier writes if a later write fails. On Linux, review files with special permission bits, user extended attributes, POSIX ACLs, or file capabilities manually. If the preview matches your intent, run:

```sh
chezmoi-sync sync --apply .gitconfig
```

Run `chezmoi-sync --help` for commands and options. See the [sync guide](skills/chezmoi-sync-help/SKILL.md) for manual review and what to check if sync stops.
