# Contributing to chezmoi-sync

## Issues

[Search existing issues](https://github.com/mols3131d/chezmoi-sync/issues?q=is%3Aissue) before [opening one](https://github.com/mols3131d/chezmoi-sync/issues/new/choose). For substantial changes, open or update an issue before starting. Record decisions there.

Use a temporary home and synthetic files for reproductions. Never share private dotfiles. Redact secrets from commands, paths, and output.

Apply `no-human-intervention` only to issues and PRs created without human direction or review. Remove it once a human explicitly approves the issue or PR.

## Development setup

Install Git and mise. From the repository root, run:

```sh
mise install
mise run setup
```

Setup installs the Git hooks. Keep `mise` on the PATH of the terminal or app that runs Git. The hooks run [mise tasks](mise.toml), which load the project tools.

## Testing

### Run tests

From the repository root, run the short suite after changing code:

```sh
mise run test
```

If CLI behavior or interactions with external tools change, include integration and end-to-end tests:

```sh
mise run test:all
```

Run platform-specific cases on the affected OS. Check that the relevant cases ran, and report skips or unrun tests in the PR.

### Add tests

Test regressions at the lowest level that reproduces the failure:

- Package behavior: next to the code.
- Go client with real tools: `tests/integration`.
- CLI behavior and write order: `tests/e2e`.

Use isolated fixtures for write tests. Running `sync --apply` against your own setup can change both your home files and your chezmoi checkout.

## Pull requests

Open a PR against `main` using the [PR template](.github/pull_request_template.md). Avoid direct pushes to `main` and force pushes to shared branches.

If the pre-push hook is unavailable, run this check from the repository root before pushing:

```sh
mise run check
```

Maintainers merge after checks pass and review concerns are resolved.
