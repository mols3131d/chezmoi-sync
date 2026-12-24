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

Run end-to-end scenarios alone with `go test -count=1 -run '^TestE2E$' .`. Each scenario uses a [temporary sandbox](../sandbox_test.go) with synthetic files and local Git branches. A [test executable](../probe_test.go) can record calls, fail the second verification, or save a file just before a real re-add. The normal workflow runs the real commands directly. Package coverage profiles do not include statements executed by the separately built binary.

### Open contracts and policy diagnostics

The `contracts` build tag adds two separate suites. Neither is included in the default CI command.

| Command | Meaning |
| --- | --- |
| `go test -count=1 -tags=contracts -run '^TestOpenContracts$' .` | [Accepted requirements](../contracts_test.go) that the current implementation still violates. Expect a nonzero exit until those defects are fixed. |
| `go test -count=1 -tags=contracts -v -run '^TestPolicyDiagnostics$' .` | [Observations](../policy_test.go) for path-dependent scanning and templates invalidated by later writes. Read the logged outcomes before choosing the policy. |

For example, `go test -count=1 -tags=contracts -run '^TestOpenContracts$/^C5'` checks unchanged selections. A managed file with no pending changes should yield a successful empty status. Mixed status requests should return just the changed paths. An explicit sync must reject the entire selection if any selected file is unchanged. All commands must reject invalid and unmanaged file paths.

When fixing a defect, reproduce it first and move its test into the default suite with the fix. Keep the assertions intact. The external download test uses a loopback server. Unix permission and shell cases are platform-specific, and symlink checks require permission to create links.

## Development tools

Use `go tool` to run the tools listed in `go.mod`. Format Go templates with `go tool gotmplfmt`. After changing tool versions, run `go mod tidy` and review the changes to `go.mod` and `go.sum` together.

## Code layout

- [main.go](../main.go) is the entry point.
- [internal/cli](../internal/cli) handles argument parsing and output.
- [internal/syncer](../internal/syncer) determines which files changed and runs external commands.

Keep tests in the same package as the code they cover.
