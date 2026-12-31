# Contributing to chezmoi-sync

## Issues

[Search existing issues](https://github.com/mols3131d/chezmoi-sync/issues?q=is%3Aissue) first. For substantial changes, open or update an issue before you start. Record decisions there and link any design documents.

Choose a template to set the GitHub issue type.

| Type                                                                                            | When to use it                                                                     |
| ----------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| [Bug](https://github.com/mols3131d/chezmoi-sync/issues/new?template=bug.md)                     | Report a command or tool that fails or behaves incorrectly.                        |
| [Feature](https://github.com/mols3131d/chezmoi-sync/issues/new?template=feature.md)             | Request a new capability for users.                                                |
| [Improvement](https://github.com/mols3131d/chezmoi-sync/issues/new?template=improvement.md)     | Change or remove existing behavior, or improve performance, code, tests, or tools. |
| [Investigation](https://github.com/mols3131d/chezmoi-sync/issues/new?template=investigation.md) | Answer a question or test an idea before deciding what to change.                  |
| [Maintenance](https://github.com/mols3131d/chezmoi-sync/issues/new?template=maintenance.md)     | Update dependencies, maintain compatibility, or prevent breakage.                  |
| [Documentation](https://github.com/mols3131d/chezmoi-sync/issues/new?template=documentation.md) | Add, correct, or clarify guides, examples, or instructions.                        |
| [Chore](https://github.com/mols3131d/chezmoi-sync/issues/new?template=chore.md)                 | Manage issues and labels, organize project records, or coordinate a release.       |

If no template fits, open a blank issue. To report a bug from the command line, run `gh issue create --type Bug`.

Use a temporary home and synthetic files for reproductions. Never share private dotfiles. Redact secrets from commands, paths, and output.

Apply `no-human-intervention` only to issues and PRs created without human direction or review. Remove it once a human explicitly approves the issue or PR.

## Development setup

Install Git and mise. From the repository root, run:

```sh
mise install
mise run setup
```

Keep the [project tools](mise.toml) on the PATH Git uses. Without mise, use the tool versions in that config and the Go version in [go.mod](go.mod).

## Testing

### Run tests

Run from the repository root:

- Quick check: `mise run test`. The short suite skips tests that need external tools.
- Changes to real tool interactions or CLI behavior: `mise run test:all`. Keep Git, chezmoi, and Betterleaks on your PATH.
- Reproduce one failure: run its package with `-run`, for example `mise exec -- go test ./tests/e2e -run '^TestSyncContracts$/^C5'` for an unchanged selection.

Pass Go test flags after `--`: `mise run test -- -json`. Without mise, use `go run ./scripts/test.go` or `go run ./scripts/test-all.go`.

### Add tests

Use the lowest level that reproduces the failure. Keep regression tests in the default suite.

- Unit and component: Test package behavior next to the code.
- Integration: Test the Go client with real tools and a temporary config in [tests/integration](tests/integration). Reuse [testenv](internal/testenv) for external-tool fixtures that skip in short mode.
- End-to-end: Test CLI defaults, exit codes, and external write order in [tests/e2e](tests/e2e). Go test coverage excludes the CLI subprocess.

Run platform-specific permission and replacement tests on the affected OS. Use isolated fixtures for write tests: `go run . sync --apply` can modify your home directory and chezmoi source checkout.

## Pull requests

1. Branch from the latest upstream `main`. Fork if needed. Use one descriptive branch per change, such as `fix/restore-preview`.
2. Commit related changes and tests together. Write a short subject explaining what changed and why.
3. Review the diff and run `mise run check` from the repository root. Push to your branch. Avoid direct pushes to `main` and force pushes to shared branches.
4. Open a PR against `main` using the [PR template](.github/pull_request_template.md). Summarize the change and verification results. Link related work and use `Closes` only when the PR resolves the issue.

## Review and merge

Reviewers check the acceptance criteria and flag regressions or missing tests. Address feedback and failed checks on the same branch.

The maintainer merges once checks pass and review concerns are resolved. After the merge, update your local `main` and delete the merged branch.
