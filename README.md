# chezmoi-sync

chezmoi-sync compares your home files and rendered source files with the last version chezmoi wrote. It shows which way to sync each file and flags changes that need review.

## Installation

Install with Go 1.27.5 or later.

```sh
go install github.com/mols3131d/chezmoi-sync@latest
```

## Usage

Make sure Git, chezmoi, and Betterleaks are on your `PATH`. Use a trusted chezmoi source in file mode with hooks and Git automation disabled. The tested versions are chezmoi 2.75.0 and Betterleaks 2.0.3. File writes require hard link support.

Use `chezmoi-sync status` to see pending changes and `chezmoi-sync sync` to preview the sync. Add `--apply` to write changes.

Close programs writing to the files first. Replacing existing files requires Linux read leases on a local filesystem or Windows file sharing controls. Use the Linux filesystem inside WSL. Replacement on WSL's 9p Windows drives is refused.

On Linux, a file with special permission bits, user extended attributes, a POSIX access ACL or file capabilities requires manual review before replacement. The sync tool cannot transfer these settings to a new file.

If a sync stops, earlier files may already be updated. Run `chezmoi-sync status` and inspect any unfinished path with `chezmoi-sync recover PATH`. After reviewing both files and any retained original, use `chezmoi-sync recover --apply PATH` to confirm or repair the baseline. Recovery leaves file contents untouched. Keep the private `.chezmoi-sync` directory at the destination root out of your managed files.

See the [command reference](skills/chezmoi-sync-help/SKILL.md) for common tasks or run `chezmoi-sync --help` for commands and options.
