# `chezmoi-sync` Architecture

**chezmoi-sync decides what to do. chezmoi does the writing.** chezmoi also owns the source-to-home mapping, the rendered target, and the last recorded state. See [Intent](./INTENT.md) for scope.

```mermaid
flowchart TD
    Read["Read home, target, and baseline"] --> Plan["Choose an action per file"]
    Plan -->|"Preview"| Preview["Show plan only"]
    Plan -->|"sync --apply"| Pick["Skip files marked review"]
    Pick --> Run["Recheck, run chezmoi, and verify each file"]
    Run --> Report["Report results"]
```

`status` and `sync` without `--apply` take the preview path.

## Decide per file

[The planner](../internal/syncer/plan.go) compares the home file with the **target** (what chezmoi would write) and the **baseline** (what chezmoi last recorded for that file).

| Action   | Direction     | When                                                       |
| -------- | ------------- | ---------------------------------------------------------- |
| `apply`  | Source → home | Only the target changed, or a new target has no home file. |
| `re-add` | Home → source | Only the home file changed.                                |
| `review` | No write      | Both sides changed, or the file needs manual review.       |

Manual review covers cases such as templates, deletions, and a `re-add` under an `exact_` directory that could capture other files.

Discovery starts from chezmoi's managed-file list and queries status only for exact paths. Templated ignore rules and removal rules require explicit paths. Repositories with external manifests or external directories are rejected before discovery because even a native listing can fetch an archive.

## Run the chosen commands

[The executor](../internal/syncer/sync.go) runs only with `sync --apply`. It skips `review` entries and processes the rest one file at a time:

1. **Recheck** the configured directories, file mapping, and file state against the plan.
2. **Run** `chezmoi apply` or `chezmoi re-add` with the user's existing settings, without recursion. An `apply` can also create the file's missing parent directories.
3. **Verify** the result. At the end, recheck earlier results in case a later command or hook changed them.

If any step fails, stop further writes and report the partial result. Earlier writes are not rolled back. There is no separate sync state, snapshot, or journal.

## Code boundaries

**CLI → Syncer → chezmoi adapter → chezmoi**

- [`internal/cli`](../internal/cli/): Parse requests and report plans, results, and exit codes.
- [`internal/syncer`](../internal/syncer/): Decide each action and coordinate execution and verification.
- [`internal/chezmoi`](../internal/chezmoi/): Read file state, query chezmoi, and invoke its commands. It does not choose actions.
