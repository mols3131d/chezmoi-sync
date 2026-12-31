# Contributing to chezmoi-sync

## Issues

[Search existing issues](https://github.com/mols3131d/chezmoi-sync/issues?q=is%3Aissue) before [opening one](https://github.com/mols3131d/chezmoi-sync/issues/new/choose). For substantial changes, open or update an issue before starting. Record decisions there.

Never share private dotfiles.

Apply `no-human-intervention` only to issues and PRs created without human direction or review. Remove it once a human explicitly approves the issue or PR.

## Development setup

Install Git and mise. From the repository root, run:

```sh
mise install
mise run setup
```

Keep `mise` on the PATH of the terminal or app that runs Git. The pre-commit hook formats and re-stages matching files.

## Testing

### Run tests

Run `mise run test` for early feedback. The pre-push hook runs the short suite automatically. If the hook is unavailable, run `mise run check` before pushing.

If CLI behavior or interactions with external tools change, run `mise run test:all`. Run platform-specific cases on the affected OS and verify that they ran.

### Add tests

Test regressions at the lowest level that reproduces the failure:

- Package behavior: next to the code.
- Go client with real tools: `tests/integration`.
- CLI behavior and write order: `tests/e2e`.

Use isolated fixtures for write tests. Running `sync --apply` against your own setup can change both your home files and your chezmoi checkout.

## Pull requests

Open a PR against `main` using the [PR template](.github/pull_request_template.md). Avoid direct pushes to `main` and force pushes to shared branches.
