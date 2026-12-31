---
name: chezmoi-sync-help
description: >-
  Choose chezmoi-sync commands and options to inspect, preview, or sync managed
  files, and check the result if sync stops.
---

# chezmoi-sync

## Daily commands

| Command                                  | Task                                         |
| ---------------------------------------- | -------------------------------------------- |
| `chezmoi-sync status`                    | Check which side changed.                    |
| `chezmoi-sync sync --dry-run [path ...]` | Preview selected changes without writing.    |
| `chezmoi-sync sync --apply [path ...]`   | Run chezmoi and verify the selected changes. |

Check the preview and back up home and source changes you want to keep before using `--apply`. Check home edits for secrets before capturing them into the source. Sync uses your existing chezmoi settings. It does not create backups or roll back writes.

## Flags and targets

Sync previews by default. Omitting paths on `sync` selects all pending changes. The following previews run the same checks.

```sh
chezmoi-sync sync -n ~/.gitconfig
chezmoi-sync sync ~/.gitconfig -n
chezmoi-sync -n sync ~/.gitconfig
```

- Use `-n` / `--dry-run` with sync. Use `-h` / `--help` for command help.
- Use `-v` / `--verbose` for reasons and available review steps. A clean `status` without `-v` is silent. Each change shows both status characters, the path and the action. A `review` row includes a reason. Select one file to see its available review steps.
- Use `-p` / `--path-style` with `relative` (default) or `absolute` for human-readable destination paths. Selection and JSON stay the same. Use absolute or destination-relative paths even outside home. Quote spaces, as in `chezmoi-sync status ".config/My App/settings" -p absolute`. This CLI does not support chezmoi's `--source-path`.
- Common flags can precede the command or appear on either side of a target. Long options require two dashes. Place `--apply` after `sync`. Everything after `--` is literal. For example, `chezmoi-sync sync -- --apply` previews the file named `--apply`.
- Use `--json` for a report on stdout even on request or execution failure (exit 1). Success exits 0. Flag parsing and help usage errors go to stderr and exit 2.

Run `chezmoi-sync completion bash` to print a completion script for Bash, or substitute `zsh`, `fish` or `powershell`.

## Quick lookup

| Command                              | Task                           |
| ------------------------------------ | ------------------------------ |
| `chezmoi-sync --help`                | List commands.                 |
| `chezmoi-sync help <command>`        | Show usage for one command.    |
| `chezmoi-sync status -v`             | Show reasons and review steps. |
| `chezmoi-sync status <path>`         | Inspect one managed file.      |
| `chezmoi-sync status --json`         | Read the change plan as JSON.  |
| `chezmoi-sync sync --dry-run --json` | Read the sync preview as JSON. |

## Selection and manual review

- `status` accepts unchanged managed files and lists only pending changes. An explicit sync rejects the selection if any named file has no change. Both commands reject invalid and unmanaged paths.
- `sync --apply` skips files marked `review`, including conflicts, templates and deletions. Run `chezmoi-sync status PATH` to inspect a file.
- Specify exact paths when the source uses templated ignore rules or removal rules. For a source with externals, use chezmoi directly.
- Review a blank home edit before capturing it. An ordinary source containing only whitespace tells chezmoi to remove the destination. Use the `empty_` attribute on the source if you intend to keep the file.

## Review a home edit to a rendered template

When `status` reports a home edit to a template, sync leaves the home file, source template and baseline unchanged. The `MM` code alone can also indicate a conflict. Check the review reason first.

Use `chezmoi-sync status -v` or select one file with `chezmoi-sync status PATH`. When the mapping and rendering can be confirmed, the review steps show the template path relative to the working tree and commands for the home file. The commands use POSIX quoting on Unix and PowerShell quoting on Windows. Otherwise, inspect the template manually.

To preview a different pending change, select just that file. For example, if `.bashrc` is marked `apply` or `re-add`, run `chezmoi-sync sync --dry-run -- .bashrc` to check it separately.

For example, if you edited `~/.gitconfig` in a POSIX shell, use the home path for each command.

1. Find the template with `chezmoi source-path -- ~/.gitconfig`.
2. Run `chezmoi diff --reverse -- ~/.gitconfig` to see your edits against the rendered output.
3. To keep an edit, use `chezmoi edit --apply=false --watch=false -- ~/.gitconfig` to update the template without applying it on save or exit. Run the diff again to check the result.

## Check a stopped sync

Sync stops attempting writes when a check, write, or verification fails. Earlier writes can remain in place. A process interruption may leave no report.

1. If you have a report, `applied` lists verified writes. Inspect both the home and source files for each `failed` or `unverified` path before retrying. Human-readable output labels unverified paths `written, recheck`. `skipped` includes paths marked `review` and later paths that sync did not attempt. If there is no report, inspect both sides for the paths you selected.
2. Resolve the error and reconcile any partial changes. Use your own backups if you need to undo a write.
3. Run `chezmoi-sync status -v`. Run `chezmoi-sync sync --dry-run -- PATH` for a remaining path, then review the new plan before applying it.
