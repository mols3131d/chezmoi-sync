# Development

## Setup

Use Go 1.27.5 or later, as specified in [go.mod](../go.mod). Integration tests also require Git, chezmoi, and Betterleaks.

If you use mise, run `mise install` from the repository root to install the [development tools](../mise.toml). Install Git separately.

## Build and test

Use the integration tests to exercise writes. Running `go run . sync --apply` directly can modify files in both your home directory and your chezmoi source checkout.

| Command | Purpose |
| --- | --- |
| `go run . --help` | Check that the CLI starts and prints help. |
| `go test -short ./...` | Run unit tests without invoking external commands. |
| `go test -count=1 ./...` | Run the full suite without cached results. Integration tests use temporary home directories and local Git repositories. |
| `go tool gofumpt -w .` | Format Go source files. |
| `go fix -diff ./...` | Preview suggested Go code changes. |
| `go vet ./...` | Run static analysis. |
| `go tool govulncheck ./...` | Check for calls to functions with known vulnerabilities. |
| `go build -trimpath .` | Build the executable for the current platform. |

## Development tools

Use `go tool` to run the tools listed in `go.mod`. Format Go templates with `go tool gotmplfmt`. After changing tool versions, run `go mod tidy` and review the changes to `go.mod` and `go.sum` together.

## Code layout

- [main.go](../main.go) is the entry point.
- [internal/cli](../internal/cli) handles argument parsing and output.
- [internal/syncer](../internal/syncer) determines which files changed and runs external commands.

Keep tests in the same package as the code they cover.
