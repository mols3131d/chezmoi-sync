# chezmoi-sync

chezmoi-sync shows which changes to deploy from your chezmoi source, which home edits to capture, and which files need review.

## Installation

Install with Go 1.27.5 or later.

```sh
go install github.com/mols3131d/chezmoi-sync@latest
```

## First sync

Keep Git, chezmoi, and Betterleaks on your `PATH`. Use a trusted chezmoi source in file mode with hooks and Git automation disabled.

List pending changes, then preview a managed file, such as `.gitconfig`:

```sh
chezmoi-sync status -v
chezmoi-sync sync --dry-run .gitconfig
```

Sync previews by default. Before applying, close other programs writing to the files. On Linux, review files with special permission bits, user extended attributes, POSIX ACLs, or file capabilities manually. If the preview matches your intent, run:

```sh
chezmoi-sync sync --apply .gitconfig
```

Before writing, sync snapshots the full local managed inventory, even for a single file. Snapshots can contain plaintext secrets. Keep `.chezmoi-sync` private and out of Git.

See the [command guide](skills/chezmoi-sync-help/SKILL.md) for options, snapshot restore, and interrupted writes.
