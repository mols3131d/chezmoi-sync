# Development

## Setup

Use Go 1.27.5 or later, as specified in [go.mod](../go.mod). The full test suite also requires Git, chezmoi, and Betterleaks on your PATH.

Install Git and mise. Run `mise install` to install the [development tools](../mise.toml), then run `mise run setup` to download Go modules and install Git hooks.

Without mise, install the version of golangci-lint listed in [mise.toml](../mise.toml) to run the same lint checks as CI.

## Build and test

Run these from the repository root:

- `mise run check` checks formatting, runs `go vet`, and runs the short suite. The pre-push hook runs the same task.

- `mise run test` (or `go run ./mise-tasks/test.go`) runs the suite in short mode.
- `go run ./mise-tasks/test/all.go` runs the full suite without cached test results, as in [CI](../.github/workflows/ci.yml). Missing tools fail the suite.
- `go tool gofumpt -w .` formats Go source.
- `golangci-lint run ./...` runs the [enabled linters](../.golangci.yml) on Go packages and tests.
- `go build -trimpath .` builds the CLI.

Both scripts accept Go test flags such as `-json` for machine-readable results. To test a single package, call Go directly. For example, `go test ./tests/e2e -run '^TestSyncContracts$/^C5'` checks unchanged selections.

Exercise writes in the isolated tests. Running `go run . sync --apply` directly can modify both your home directory and your chezmoi source checkout.

## Where to add tests

Use the lowest level that can reproduce the failure. Keep regressions in the default suite.

- **Unit and component:** Put tests next to the code they cover. Use [testenv](../internal/testenv) for tests that need external tools and must skip in short mode.
- **Integration:** Use [tests/integration](../tests/integration) to exercise the Go client with real tools and an explicit temporary configuration.
- **End-to-end:** Use [tests/e2e](../tests/e2e) for command defaults, exit codes and the order of external writes. The built CLI runs in isolated homes, and Go coverage profiles do not include it. Some permission and replacement cases are platform-specific.

## Sync internals

### Write boundary

See [pre-sync snapshots](PRE_SYNC_SNAPSHOTS.md) for the write sequence, inventory and restore guarantees.

The CLI checks every selected source mapping during preflight, checks each file with Betterleaks and revalidates its content digest and mapping before writing. The CLI uses chezmoi for rendering, conflict checks and verification. Each installation uses a private one-file source to avoid a second render or capture of a different home edit.

The plan records the identity and mode of existing parent directories, including the destination or checkout root, and the intended modes of missing parents. After chezmoi checks for deletion conflicts, the CLI creates each missing directory exclusively through its parent handle and records its directory baseline. If another program creates the name first, the CLI stops and leaves that entry and its permissions alone. Files in one batch can share a directory created by that batch while its identity and mode still match. The CLI checks the opened directories against these records before staging and checks the path again before publishing.

A static `.chezmoiignore` rule can select a file while excluding its parent directories. If both the planned and current dumps omit a parent, sync can reuse an existing directory only when a static rule explains the omission. On Unix it must grant no group or other permissions. On Windows the mode check covers only the read-only attribute. Sync never creates an excluded parent or changes its permissions.

[Configuration checks](../internal/syncer/config_targets.go) protect the active chezmoi configuration and its symlink target in both directions. Deploying a new config file in an XDG search directory can also change the next command. A file occupying the name of a search directory or its ancestor can prevent discovery altogether. The checks follow directory aliases even when their targets are missing. A sample config outside the search path can still be synced.

[External discovery](../internal/syncer/selection.go) applies [static directory exclusions](../internal/syncer/ignore.go) before reading manifests. It uses the same glob matcher as chezmoi 2.75. A templated ignore rule can depend on the command, so preflight keeps checking manifests when it cannot establish a static exclusion. Config lookup and manifest parsing use an empty temporary source directory to keep chezmoi's template loader out of ignored trees.

If a `create_` target cannot be read as a file, chezmoi 2.75 can report success with an incomplete managed list. Before trusting a full listing, the CLI checks that every discovered `create_` entry appears or is excluded by a static rule. A different command can interpret a dynamic ignore rule differently. An explicit selection may still be previewed, but a write requires a complete local inventory.

For a full request, the CLI compares changes from the managed paths with an independent full status. Removal rules can depend on the command, and templates can depend on path arguments. A mismatch needs review. The CLI avoids an unrestricted status when modifiers, external directories or unfinished paths would make it unsafe. A static exclusion can keep a modifier or external directory out of the listing. If a full check is unsafe, the CLI defers templates for review and requires an explicit selection if dynamic ignore rules or removal files could hide entries. A nested ignore rule leaves static exclusions in unrelated sibling directories intact.

For a home edit, the new source mode is the old source mode restricted by chezmoi's effective umask. The journal stores that installed mode for verification and recovery. Windows compares only the read-only attribute in both steps. Linux refuses to change the original owner or group and checks for inherited POSIX ACLs in the destination directory.

[File installation](../internal/syncer/delegated.go) runs `re-add` on isolated copies for a home edit and `apply` on a literal one-file source for either direction. The private database describes the original install target. An installation name ending in `.tmpl` is refused because the writer cannot treat that suffix literally. A missing target needs an explicit `{"type":"remove"}` baseline so that late creation triggers a conflict. An absent state key alone cannot protect a missing file.

On [Linux](../internal/syncer/writer_linux.go), use a read lease when available. A competing writer blocks the operation. A filesystem lacking lease support relies on content, metadata and conflict checks. [Windows](../internal/syncer/writer_windows.go) opens the original without write sharing and allows renaming it. Other operating systems currently refuse replacements. Use local storage and close concurrent editors. No mechanism here excludes every concurrent save, writable memory mapping or remote client.

After each file write, [sync](../internal/syncer/sync.go) records the file type, mode and digest using `chezmoi state set` in the same `entryState` bucket used by the planner. When upgrading chezmoi, check this format and exercise a second sync in both directions. Verify each write and repeat verification of earlier paths after later writes, including after partial failure. Templates can branch on the command name. Verification compares the installed file with the output of `cat` and `dump` and checks template status even when `verify` succeeds.

### Interruption and recovery

The [journal](../internal/syncer/journal.go) lives under `.chezmoi-sync` in the destination root. Neither the source directory nor its Git working tree may overlap that directory. If a `.chezmoiroot` subdirectory is absent, the overlap check resolves its existing ancestors. An update can bring in the first file, and recovery can inspect a completed removal.

A writing command holds an exclusive lock from before planning. Child commands that can write inherit the lock so killing the parent does not free it while a state write is still in flight. Other programs, including independent chezmoi invocations, do not participate in this lock.

Before creating any managed parent or file, [snapshot capture](../internal/syncer/snapshot.go) publishes a private copy of the full local inventory. A home path overlapping the source checkout blocks capture and restore. The sync records which directories it creates. A completed snapshot includes post-write digests. Any unfinished snapshot, active restore or per-file record blocks new syncs and updates even for unrelated selections.

Each file has its own recovery record, flushed before writing and retained through final verification. It identifies both roots, the path and direction, the staging location, earlier and later paths, the previous baseline, checked digest and modes. If the baseline becomes unreliable, the record already exists even if storage has run out. An interruption can leave several records. Review each path separately. Records contain no file contents. Snapshots, private temporary files and legacy retained originals can contain private data. Keep them out of version control.

An interrupted step remains visible even when the source has disappeared from the managed list or the live files now agree. [Recovery](../internal/syncer/recover.go) compares the live files, source mapping, permissions and stored baseline. With explicit confirmation it can record a missing baseline for the checked result. It accepts a manual resolution when the files agree with the current recorded state. Both checks within one recovery must agree on the result and source permissions before the CLI clears the record. It never deletes a staging directory or guesses whether a missing file was intentionally removed.

To confirm a completed removal, the CLI checks the managed list including directories and looks up the path with both `source-path` and `status --include=none`. Only a missing mapping in every lookup qualifies. Unlike automatic installation, confirming a manual resolution accepts a different encoding when the raw rendered bytes, installed file and current baseline agree.

The journal also lists planned parent directories. The CLI checks their baselines after creation and at final verification. If recording a new parent fails, the file remains uninstalled and the journal prevents retrying it or writing under a parent without a baseline. Recovery requires manual reconciliation of any such directory with chezmoi.

After a successful `recover --apply` on the last record of a new batch, the CLI completes its snapshot. Alternatively, [restore](../internal/syncer/restore.go) can rewind the matching interrupted snapshot by ID. A legacy record without a snapshot ID requires `recover`. An active restore must be retried or undone before per-file reconciliation.

Writes are sequential. A full sync looks for newly pending paths after any write attempt. Even creating a parent directory can change another template's output. After a successful file write, an explicit selection repeats the original grouped status checks within that selection. The tests simulate process termination on a running OS. They do not establish power-loss durability or atomic visibility across multiple files.

## Development tools

Use `go tool` to run the tools listed in `go.mod`. Format Go templates with `go tool gotmplfmt`. After changing tool versions, run `go mod tidy` and review the changes to `go.mod` and `go.sum` together.

## Code layout

- [main.go](../main.go) is the entry point.
- [internal/cli](../internal/cli) handles argument parsing and output.
- [internal/syncer](../internal/syncer) determines which files changed and runs external commands.
