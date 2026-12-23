# chezmoi-sync

chezmoi-sync compares your home files and rendered source files with the last version chezmoi wrote. It shows which way to sync each file and flags changes that need review.

## Installation

Install with Go 1.27.5 or later.

```sh
go install github.com/mols3131d/chezmoi-sync@latest
```

## Usage

Make sure Git, chezmoi, and Betterleaks are on your `PATH`. Use chezmoi in file mode with hooks and Git automation disabled.

Use `chezmoi-sync status` to see pending changes and `chezmoi-sync sync` to preview the sync. Add `--apply` to write changes.

If a file needs review or a sync fails, run `chezmoi-sync status` again before retrying. Earlier writes may have succeeded.

See the [command reference](skills/chezmoi-sync-help/SKILL.md) for common tasks or run `chezmoi-sync --help` for commands and options.
