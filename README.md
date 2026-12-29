# chezmoi-sync

chezmoi-sync compares your home files and rendered source files with the last version chezmoi wrote. It shows which way to sync each file and flags changes that need review.

## Installation

Install with Go 1.27.5 or later.

```sh
go install github.com/mols3131d/chezmoi-sync@latest
```

## Usage

Make sure Git, chezmoi, and Betterleaks are on your `PATH`. Use a trusted chezmoi source in file mode with hooks and Git automation disabled. The tested versions are chezmoi 2.75.0 and Betterleaks 2.0.3.

Use `chezmoi-sync status` to see pending changes and `chezmoi-sync sync` to preview the sync. Add `--apply` to write changes.

Close programs writing to the files first. Prefer local storage. Linux read leases are used where available. On filesystems without leases, a concurrent save can be lost between the final check and installation.

On Linux, a file with special permission bits, user extended attributes, a POSIX access ACL or file capabilities requires manual review before replacement. The sync tool cannot transfer these settings to a new file.

## Restore a snapshot

Every write sync saves the entire local managed inventory, even if you select just one file. Snapshots can contain plaintext secrets. Each destination has its own [retention limit](docs/PRE_SYNC_SNAPSHOTS.md#snapshot-retention), which defaults to three completed snapshots. Keep the destination’s private `.chezmoi-sync` directory out of version control and restrict access to your account.

Run `chezmoi-sync status -v` to list snapshots and `chezmoi-sync restore 1` to preview the newest one. Check **both** home and source changes, including edits to unselected files. To confirm, use `chezmoi-sync restore --apply 1`. If the preview warns about later edits, save anything you want to keep before adding `--force`. Changes since the preview require a new preview.

If a sync stops, earlier files may already be updated. Run `chezmoi-sync status` and inspect any unfinished path with `chezmoi-sync recover PATH`. After reviewing both files and any retained original, use `chezmoi-sync recover --apply PATH` to confirm or repair the baseline. Recovery leaves file contents untouched.

See the [command reference](skills/chezmoi-sync-help/SKILL.md) for common tasks or run `chezmoi-sync --help` for commands and options.
