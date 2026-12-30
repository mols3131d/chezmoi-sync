# Development

## Setup

Use Go 1.27.5 or later, as specified in [go.mod](../go.mod). The full test suite also requires Git, chezmoi, and Betterleaks on your PATH.

If you use mise, run `mise install` from the repository root to install the [development tools](../mise.toml). Install Git separately.

## Build and test

Use the integration tests to exercise writes. Running `go run . sync --apply` directly can modify files in both your home directory and your chezmoi source checkout.

| Command                                     | Purpose                                                                                         |
| ------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| `go run . --help`                           | Check that the CLI starts and prints help.                                                      |
| `go test -short ./...`                      | Run unit and local component tests without invoking external commands.                          |
| `go test -count=1 ./tests/integration`      | Run the Go client against real tools in temporary directories.                                  |
| `go test -timeout 30m -count=1 ./tests/e2e` | Build the CLI and run its end-to-end tests.                                                     |
| `go test -timeout 30m -count=1 ./...`       | Run all four levels without cached results. The full suite fails if a required tool is missing. |
| `go tool gofumpt -w .`                      | Format Go source files.                                                                         |
| `go fix -diff ./...`                        | Preview suggested Go code changes.                                                              |
| `go vet ./...`                              | Run static analysis.                                                                            |
| `go tool govulncheck ./...`                 | Check for calls to functions with known vulnerabilities.                                        |
| `go build -trimpath .`                      | Build the executable for the current platform.                                                  |

## Test levels

Use the lowest level that can observe the failure. Keep a separate end-to-end check for behavior that depends on command defaults, process exit codes, or the order of external writes.

| Level       | Scope                                                                                | Examples                                                                                                                                                        |
| ----------- | ------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Unit        | One rule or formatter with explicit inputs                                           | [Sync direction](../internal/syncer/plan_test.go), [request validation](../internal/syncer/component_test.go), [report formatting](../internal/cli/cli_test.go) |
| Component   | Collaborating functions, including checks that need private package state            | [Stale plans, unsafe destinations, missing parents and symlinks](../internal/syncer/component_test.go), CLI argument rejection                                  |
| Integration | `syncer.Client.Run` with real external tools and an explicit temporary configuration | [Bidirectional sync, scan failures and Git conflicts](../tests/integration/sync_test.go), [selection](../tests/integration/selection_test.go)                   |
| End-to-end  | Built executable with an isolated home and default config discovery                  | [Preview, selection, verified paths, partial failure, pull and selective apply](../tests/e2e/e2e_test.go)                                                       |

The [CLI sandbox](../tests/e2e/sandbox_test.go) uses synthetic homes and local Git branches. The [probe](../tests/e2e/probe_test.go) can record calls, fail verification or save a file during the real `re-add --dry-run` preflight. Coverage profiles exclude the separately built CLI. External download tests use a loopback server. Unix permissions and shell tests are platform-specific. Symlink checks require permission to create links. On systems without replacement support, tests check that existing files stay intact and new files can be created. Scenarios that require a successful replacement run on Linux and Windows.

### Regression tests

The default suite includes the following regression groups. Use these commands to isolate failures.

| Command                                                                                         | What it exercises                                                                                                                                     |
| ----------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| `go test -timeout 30m -count=1 -run '^Test(Snapshot\|Restore\|Rewind\|RecoverPreserves)' ./...` | [Inventory and retention](../tests/e2e/snapshot_test.go), [full restore](../tests/e2e/restore_test.go), [interruption](../tests/e2e/recovery_test.go) |
| `go test -count=1 -run '^TestDelegated' ./internal/syncer`                                      | [Conflict baselines and guarded rollback](../internal/syncer/delegated_test.go)                                                                       |
| `go test -count=1 -run '^TestE2E$' ./tests/e2e`                                                 | [Everyday commands](../tests/e2e/e2e_test.go), selection, scanner errors, updates and partial failures                                                |
| `go test -count=1 -run '^TestSyncContracts$' ./tests/e2e`                                       | [Sync safeguards](../tests/e2e/contracts_test.go) including permission changes, external commands and concurrent saves                                |
| `go test -count=1 -run '^TestSyncPolicies$' ./tests/e2e`                                        | [Both scan paths and final verification](../tests/e2e/policy_test.go) when later writes change template output                                        |
| `go test -count=1 -run '^Test(Recovery\|InterruptedWriter)$' ./tests/e2e`                       | [Lost state writes, retries and a child that outlives the CLI](../tests/e2e/recovery_test.go)                                                         |
| `go test -count=1 -run '^TestInterruptedReplacement$' ./internal/syncer`                        | [Retained originals](../internal/syncer/journal_test.go) in both directions                                                                           |
| `go test -count=1 -run '^TestSyncRefusesOpenWriter$' ./tests/integration`                       | [Open writers](../tests/integration/writer_test.go) in both directions                                                                                |

For example, `go test -count=1 -run '^TestSyncContracts$/^C5' ./tests/e2e` checks unchanged selections. When fixing a defect, reproduce it first and keep the regression case in the default suite.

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

Keep unit tests and private component checks next to the code they cover. Put Go client integration tests in [tests/integration](../tests/integration) and executable tests in [tests/e2e](../tests/e2e). The [shared test environment](../internal/testenv) isolates component and integration tests that require external tools. These tests skip in short mode.
