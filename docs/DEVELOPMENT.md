# Development

## Setup

Use Go 1.27.5 or later, as specified in [go.mod](../go.mod). The full test suite also requires Git, chezmoi, and Betterleaks on your PATH.

If you use mise, run `mise install` from the repository root to install the [development tools](../mise.toml). Install Git separately.

## Build and test

Use the integration tests to exercise writes. Running `go run . sync --apply` directly can modify files in both your home directory and your chezmoi source checkout.

| Command | Purpose |
| --- | --- |
| `go run . --help` | Check that the CLI starts and prints help. |
| `go test -short ./...` | Run unit and local component tests without invoking external commands. |
| `go test -count=1 ./...` | Run all four levels without cached results. The full suite fails if a required tool is missing. |
| `go tool gofumpt -w .` | Format Go source files. |
| `go fix -diff ./...` | Preview suggested Go code changes. |
| `go vet ./...` | Run static analysis. |
| `go tool govulncheck ./...` | Check for calls to functions with known vulnerabilities. |
| `go build -trimpath .` | Build the executable for the current platform. |

## Test levels

Use the lowest level that can observe the failure. Keep a separate end-to-end check for behavior that depends on command defaults, process exit codes, or the order of external writes.

| Level | Scope | Examples |
| --- | --- | --- |
| Unit | One rule or formatter with explicit inputs | [Sync direction](../internal/syncer/plan_test.go), [request validation](../internal/syncer/component_test.go), [report formatting](../internal/cli/cli_test.go) |
| Component | Collaborating functions with local files or in-memory streams | [Unsafe destinations, missing parents and symlinks](../internal/syncer/component_test.go), CLI argument rejection without installed tools |
| Integration | Go client with real external tools and an explicit temporary configuration | [Bidirectional sync, scan failures, stale plans, Git conflicts](../internal/syncer/integration_test.go) |
| End-to-end | Built executable with an isolated home and default config discovery | [Preview, selection, verified paths, partial failure, pull and selective apply](../e2e_test.go) |

The [CLI sandbox](../sandbox_test.go) uses synthetic homes and local Git branches. The [probe](../probe_test.go) can record calls, fail verification or save a file during the real `re-add --dry-run` preflight. Coverage profiles exclude the separately built CLI. External download tests use a loopback server. Unix permissions and shell tests are platform-specific. Symlink checks require permission to create links.

### Regression tests

The default suite includes all three end-to-end groups. Use these commands to isolate failures.

| Command | What it exercises |
| --- | --- |
| `go test -count=1 -run '^TestE2E$' .` | [Everyday commands](../e2e_test.go), selection, scanner errors, updates and partial failures |
| `go test -count=1 -run '^TestSyncContracts$' .` | [Sync safeguards](../contracts_test.go) including permission changes, external commands and concurrent saves |
| `go test -count=1 -run '^TestSyncPolicies$' .` | [Both scan paths and final verification](../policy_test.go) when later writes change template output |

For example, `go test -count=1 -run '^TestSyncContracts$/^C5' .` checks unchanged selections. When fixing a defect, reproduce it first and keep the regression case in the default suite.

### Write boundary

The CLI checks a file with Betterleaks and revalidates its content digest before writing. It uses chezmoi for rendering, conflict checks, directory creation and verification. Calling `apply` or `re-add` to write a live file would allow a second render or a different home edit to replace the checked content.

[File installation](../internal/syncer/publish.go) stages the checked bytes in the parent directory. An existing file moves aside for a content and mode check. A hard link publishes the new file only if the name is still available. Another writer can create the name in that interval. Keep any displaced original if restoring it would overwrite the new file. This protects against replacement saves but does not lock out programs writing through an already open file descriptor.

After each file write, [sync](../internal/syncer/sync.go) records the file type, mode and digest using `chezmoi state set` in the same `entryState` bucket used by the planner. When upgrading chezmoi, check this format and exercise a second sync in both directions. Verify each write and repeat verification of earlier paths after later writes, including after partial failure.

## Development tools

Use `go tool` to run the tools listed in `go.mod`. Format Go templates with `go tool gotmplfmt`. After changing tool versions, run `go mod tidy` and review the changes to `go.mod` and `go.sum` together.

## Code layout

- [main.go](../main.go) is the entry point.
- [internal/cli](../internal/cli) handles argument parsing and output.
- [internal/syncer](../internal/syncer) determines which files changed and runs external commands.

Keep tests in the same package as the code they cover.
