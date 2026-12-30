---
name: chezmoi-sync-help
description: >-
  Choose chezmoi-sync commands and options to inspect, preview, sync, or restore
  managed files.
---

# chezmoi-sync

## Daily commands

| Command                                  | Task                                                  |
| ---------------------------------------- | ----------------------------------------------------- |
| `chezmoi-sync status`                    | Check which side changed.                             |
| `chezmoi-sync update`                    | Pull the source checkout without changing home files. |
| `chezmoi-sync sync --dry-run [path ...]` | Check selected changes without writing files.         |
| `chezmoi-sync sync --apply [path ...]`   | Write and verify the reviewed changes.                |
| `chezmoi-sync snapshot list`             | List snapshots without planning file changes.         |
| `chezmoi-sync snapshot restore 1`        | Preview restoring the latest full snapshot.           |
| `chezmoi-sync restore --apply ID`        | Apply the preview using the reported snapshot ID.     |
| `chezmoi-sync recover path`              | Check one unfinished write without changing anything. |
| `chezmoi-sync recover --apply path`      | Confirm or repair the recorded baseline after review. |

## Flags and targets

Sync and restore preview by default. Omitting paths on `sync` selects all pending changes. The following previews run the same checks.

```sh
chezmoi-sync sync -n ~/.gitconfig
chezmoi-sync sync ~/.gitconfig -n
chezmoi-sync -n sync ~/.gitconfig
```

- Use `-n` / `--dry-run` only with sync or restore. A restore preview saves a confirmation. Use `-h` / `--help` for command help.
- Use `-v` / `--verbose` for reasons, review steps, cached Git details and snapshots. A clean `status` with no warnings is silent. Each change shows both status characters, the path and the action. A `review` row includes a reason. Select one file for its review steps. Check Git conflicts, a checkout behind upstream and recovery warnings even in compact output.
- Use `-p` / `--path-style` with `relative` (default) or `absolute` for human-readable destination paths. Selection and JSON stay the same. Use absolute or destination-relative paths even outside home. Quote spaces, as in `chezmoi-sync status ".config/My App/settings" -p absolute`. This CLI does not support chezmoi's `--source-path`.
- Common flags can precede the command or appear on either side of a target. Long options require two dashes. Place `--apply` and restore's `--force` after the command. Everything after `--` is literal. For example, `chezmoi-sync sync -- --apply` previews the file named `--apply`.
- Use `--json` for a report on stdout even on request or execution failure (exit 1). Success exits 0. Flag parsing and help usage errors go to stderr and exit 2.

The commands `snapshot restore` and `restore` share selectors, previews and confirmation. Run `chezmoi-sync completion bash` to print a completion script for Bash, or substitute `zsh`, `fish` or `powershell`.

## Quick lookup

| Command                                 | Task                                                    |
| --------------------------------------- | ------------------------------------------------------- |
| `chezmoi-sync --help`                   | List commands.                                          |
| `chezmoi-sync help <command>`           | Show options and examples for one command.              |
| `chezmoi-sync status -v` or `--verbose` | Show review steps, Git details and available snapshots. |
| `chezmoi-sync status <path>`            | Inspect one managed file.                               |
| `chezmoi-sync status --json`            | Read the change plan as JSON.                           |
| `chezmoi-sync sync --dry-run --json`    | Read the preview and check results as JSON.             |

## Selection and recovery

- `status` accepts unchanged managed files and lists only pending changes. An explicit sync rejects the selection if any named file has no change. Both commands reject invalid and unmanaged paths.
- `??` marks an entry left for manual review, including unfinished writes, modifiers, encrypted files, external files and files inside `external_` directories. Select ordinary files explicitly. External archives and templated external manifests can trigger downloads during discovery, so they block the whole plan.
- A full status or sync flags disagreements between a full listing and checks with path arguments. With modifiers, external directories or unfinished writes, it defers templates for review and can require explicit paths if there are dynamic ignore rules or removal files. Use `status PATH` to inspect a file and `recover PATH` to inspect an unfinished write.
- Sync checks the full text with Betterleaks under both slash-separated paths relative to home and to the Git working tree. Resolve conflicts, unsafe directory permissions and changes to the active chezmoi configuration separately.
- If a static `.chezmoiignore` rule selects a file but excludes its parent directories, create those directories before deploying the file. On Unix, keep the excluded directories private to the owner.
- When recording a home edit, sync applies chezmoi's effective umask without widening existing source permissions. On Linux, handle files with special permissions, user extended attributes or a different replacement owner or group manually.
- Review a blank home edit before capturing it. An ordinary source containing only whitespace tells chezmoi to remove the destination. Use the `empty_` attribute on the source if you intend to keep the file.
- In a sync report, `checked` indicates preflight success. `applied` lists verified writes. `unverified` lists writes needing inspection, including templates invalidated by later writes. `failed` identifies an attempted file that was not installed. `skipped` lists later paths that were never attempted.
- After writing, a full sync checks for additional changes such as a previously clean template with a changed input. It lists these in `remaining` and exits with an error so you can review them. An explicit selection stays within its original scope. If the final status check fails, the report moves writes to `unverified` and retains any other pending changes already observed. Inspect the paths again after resolving the error.

## Review a home edit to a rendered template

When `status` reports a home edit to a template, sync leaves the home file, source template and baseline unchanged. The `MM` code alone can also indicate a conflict. Check the review reason first.

Use `chezmoi-sync status -v` or select one file with `chezmoi-sync status PATH`. A sync preview or write blocked by the edit also shows the verified template path relative to the working tree and commands for the home file. The commands use POSIX quoting on Unix and PowerShell quoting on Windows. If the mapping or rendering cannot be confirmed, inspect it manually.

To preview a different pending change, select just that file. For example, if `.bashrc` is marked `apply` or `re-add`, run `chezmoi-sync sync --dry-run -- .bashrc` to check it separately. Omitting the path would include the blocked template.

For example, if you edited `~/.gitconfig` in a POSIX shell, use the home path for each command.

1. Find the template with `chezmoi source-path -- ~/.gitconfig`.
2. Run `chezmoi diff --reverse -- ~/.gitconfig` to see your edits against the rendered output.
3. To keep an edit, use `chezmoi edit --apply=false --watch=false -- ~/.gitconfig` to update the template without applying it on save or exit. Run the diff again to check the result.

## Restore the full local inventory

1. Close other writers and run `chezmoi-sync snapshot list --json`. Completed snapshots are numbered newest first, up to the [retention limit](../../docs/PRE_SYNC_SNAPSHOTS.md#snapshot-retention) (default 3). An empty report omits `snapshots`. A preview, no-op or failed capture leaves these positions unchanged. Keep the private snapshot data outside Git. Even encrypted sources may have plaintext home copies.
2. Run `chezmoi-sync snapshot restore 1 --json` and review `restore_id`, `restore` and `later_edits`. A preview saves a confirmation record without changing managed files. Review home and source creates, replacements and removals along with baseline changes. The restore covers every recorded local entry, including unselected paths and manual-review entries. External content, newer managed paths, unmanaged files and Git history stay outside the restore.
3. To confirm, substitute the displayed ID in `chezmoi-sync restore --apply ID`. Back up any edits you want to keep first. Use `--force` with `--apply` only to discard the displayed later edits. A missing preview, changed mapping, changed snapshot or change since preview requires fresh inspection. Only the most recent preview is current.
4. Run `chezmoi-sync status` again. Restoring both sides and the saved baseline can make the original sync direction appear again. No sync runs automatically.

If restore stops, keep `.chezmoi-sync/active` intact. Preview the original ID again to retry, or preview `chezmoi-sync restore active` to return to the state immediately before the restore. Confirm the chosen preview as above. Multiple file changes are sequential and can be interrupted.

## Recover an interrupted write

1. Stop other writers. Keep the private `.chezmoi-sync` directory in the destination root intact. Run `chezmoi-sync status --json` to see `recovery` records even if both files now match. An interruption can leave several records. Inspect and confirm each path separately. An unfinished write blocks every sync and update. For a sync with an `in_progress` snapshot, you can instead preview and restore that exact ID to rewind the batch. Legacy records require the steps below.
2. Check `path`, `action`, `earlier` and `later` for the interrupted batch. The `stage` location is relative to the home directory for `apply` and the Git working tree for `re-add`. It may already be gone. For a legacy staging directory, compare `original` and `new` with both live files. Preserve any edits and move the retained directory somewhere safe outside the checkout. Never commit staged copies.
3. Run `chezmoi-sync recover path` using the home path. If a file is missing, its permissions changed or the files disagree, decide which changes to keep. Reconcile the files and any listed parents manually and verify the intended state with chezmoi before retrying recovery. A missing name might be an intentional deletion.
4. When the check passes, run `chezmoi-sync recover --apply path`. It confirms the current baseline or records the exact checked result when the previous baseline is still intact. If you have already completed a removal in chezmoi, both files, the mapping, the staging directory and the baseline must all be absent. Recovery does not copy, remove or roll back either file. It lists the confirmed path in `recovered`.
5. Run `chezmoi-sync status` again and preview the paths you still want. A new sync makes a new plan and can include edits made since the interruption.
