---
name: chezmoi-help
description: >-
  Locate, edit, and verify chezmoi-managed dotfiles. Use for
  source-to-destination path mapping, templates, ignore rules, and deployment
  diffs.
metadata:
  version: 2026.12.1
---

# chezmoi

## Daily commands

| Command                         | Task                                                                               |
| ------------------------------- | ---------------------------------------------------------------------------------- |
| `chezmoi status [target]`       | Summarize changes.                                                                 |
| `chezmoi edit <target>`         | Edit the source of a managed file.                                                 |
| `chezmoi edit --apply <target>` | Edit and apply a single managed file.                                              |
| `chezmoi re-add <target>`       | Capture direct edits to a managed file. The command skips templates and externals. |
| `chezmoi add <target>`          | Start managing an existing file.                                                   |
| `chezmoi diff [target]`         | Preview changes before applying.                                                   |
| `chezmoi apply [target]`        | Apply the reviewed changes.                                                        |
| `chezmoi verify [target]`       | Verify the destination after applying.                                             |
| `chezmoi cd`                    | Open a shell in the source repository to run Git commands.                         |
| `chezmoi update`                | Pull and apply changes from the source repository.                                 |

With no target, `chezmoi re-add` captures all modified eligible files.
To review pulled changes before applying them, run `chezmoi update --apply=false`, then run `chezmoi diff`.

## Quick lookup

| Command                        | Need                                               |
| ------------------------------ | -------------------------------------------------- |
| `chezmoi source-path [target]` | Find the source directory or a file's source path. |
| `chezmoi managed`              | List managed destination paths.                    |
| `chezmoi cat <target>`         | Inspect rendered contents.                         |

Pass a destination path as the target.
To list the flags for the installed version, run `chezmoi <command> --help`.

## Common decisions

- `.chezmoiroot` selects a source subdirectory in the working tree.
  The `dot_` prefix becomes a leading dot in the destination file name.
- For environment differences, reuse existing profile values from `[data]`.
  If file contents differ, use `.tmpl`. If deployment differs, use `.chezmoiignore`.
  Write ignore patterns relative to the destination directory.
- After you change deployment conditions, check each affected profile.
  Use `chezmoi managed` to confirm expected paths and `chezmoi ignored` to confirm excluded paths.

## References

Read only the references relevant to the task.

| Reference                                                                                                                                                                                                                                   | Read when                                                                                                                                                              |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [Source attributes](https://www.chezmoi.io/reference/source-state-attributes/), [`.chezmoiroot`](https://www.chezmoi.io/reference/special-files/chezmoiroot/)                                                                               | Decode source names or locate the source root.                                                                                                                         |
| [`.chezmoiignore`](https://www.chezmoi.io/reference/special-files/chezmoiignore/)                                                                                                                                                           | Diagnose a skipped destination.                                                                                                                                        |
| [Template variables](https://www.chezmoi.io/reference/templates/variables/), [Functions](https://www.chezmoi.io/reference/templates/functions/), [Shared templates](https://www.chezmoi.io/reference/special-directories/chezmoitemplates/) | Debug rendered content.                                                                                                                                                |
| [`.chezmoiexternal`](https://www.chezmoi.io/reference/special-files/chezmoiexternal-format/)                                                                                                                                                | Deploy upstream files or archives. Keep tools with their existing package manager. For `exact = true` archives, run `chezmoi diff` to review removals before applying. |
| [chezmoi reference](https://www.chezmoi.io/reference/)                                                                                                                                                                                      | Look up command details or other features.                                                                                                                             |
| [Tom Payne's dotfiles](https://github.com/twpayne/dotfiles)                                                                                                                                                                                 | See minimal, native layouts in the chezmoi author's dotfiles.                                                                                                          |
