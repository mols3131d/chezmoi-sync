# chezmoi-sync

chezmoi-sync compares your home files and rendered source files with the last version chezmoi wrote. It shows which way to sync each file and flags changes that need review.

## Installation

Install with Go 1.27.5 or later.

```sh
go install github.com/mols3131d/chezmoi-sync@latest
```

## Usage

Make sure Git, chezmoi, and Betterleaks are on your `PATH`. Use a trusted chezmoi source in file mode with hooks and Git automation disabled. The tested versions are chezmoi 2.75.0 and Betterleaks 2.0.3.

Run `chezmoi-sync` or `chezmoi-sync status` to see pending changes. A clean status with no warnings prints nothing. Each row keeps both chezmoi status characters, including spaces, followed by the destination path and action. For example, `MM` can indicate a home edit to capture (`re-add`) or a conflict to resolve (`review`).

Use `status -v` for reasons, review steps, Git details and snapshots. Selecting one file also shows its review steps. Git conflicts, a checkout behind its cached upstream and unfinished writes remain visible in compact output.

Sync previews by default. These commands explicitly preview the same selection. Replace `-n` with `--apply` to write, as in `chezmoi-sync sync .gitconfig --apply`.

```sh
chezmoi-sync sync -n ~/.gitconfig
chezmoi-sync sync ~/.gitconfig -n
chezmoi-sync -n sync ~/.gitconfig
```

Use `-n` / `--dry-run` for sync and restore previews, `-v` / `--verbose` for details and `-h` / `--help` for help. Common options can precede the command or appear before or after a target. Keep `--apply` and `--force` after the command. Long options require two dashes.

Pass absolute or destination-relative paths from any directory. Quote spaces and use `--` before a literal name starting with a dash. For example, `chezmoi-sync status -p absolute -- "-my file"` displays the full destination path. The `-p` / `--path-style` setting (`relative` by default or `absolute`) affects only human-readable paths. It preserves selection and `--json` output. Source paths via `--source-path` are unsupported.

Run `chezmoi-sync completion bash` to print a completion script. You can also use `zsh`, `fish` or `powershell`. For shell-specific setup, run `chezmoi-sync completion bash --help` with your shell name.

Close programs writing to the files first. Prefer local storage. Linux read leases are used where available. On filesystems without leases, a concurrent save can be lost between the final check and installation.

On Linux, a file with special permission bits, user extended attributes, a POSIX access ACL or file capabilities requires manual review before replacement. The sync tool cannot transfer these settings to a new file.

## Restore a snapshot

Every write sync saves the entire local managed inventory, even if you select just one file. Snapshots can contain plaintext secrets. Each destination has its own [retention limit](docs/PRE_SYNC_SNAPSHOTS.md#snapshot-retention), which defaults to three completed snapshots. Keep the destination’s private `.chezmoi-sync` directory out of version control and restrict access to your account.

Run `chezmoi-sync snapshot list` to list snapshots without planning file changes. Use `chezmoi-sync snapshot restore 1` to preview the newest completed snapshot. Check **both** home and source changes, including edits to unselected files. To confirm, use `chezmoi-sync snapshot restore ID --apply` with the ID from the preview. The shorter `chezmoi-sync restore` command accepts the same selectors and flags. If the preview warns about later edits, save anything you want to keep before adding `--force`. Changes since the preview require a new preview.

If a sync stops, earlier files may already be updated. Run `chezmoi-sync status` and inspect any unfinished path with `chezmoi-sync recover PATH`. After reviewing both files and any retained original, use `chezmoi-sync recover --apply PATH` to confirm or repair the baseline. Recovery leaves file contents untouched.

See the [command reference](skills/chezmoi-sync-help/SKILL.md) for common tasks or run `chezmoi-sync --help` for commands and options.
