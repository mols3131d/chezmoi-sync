# Contributing to chezmoi-sync

Contributions to this personal project are welcome.

## Issues

- Check existing [problems](https://github.com/mols3131d/chezmoi-sync/labels/problem) and [proposals](https://github.com/mols3131d/chezmoi-sync/labels/proposal) before opening an issue.
- Use [Problem](.github/ISSUE_TEMPLATE/problem.md) to report unexpected behavior or [Proposal](.github/ISSUE_TEMPLATE/proposal.md) to suggest a change.
- Open a blank issue if neither fits.
- For substantial changes, open or update an issue before you start.
- Record decisions in the issue and link any design documents.

Apply `no-human-intervention` only to issues and PRs created without human direction or review. Remove it once a human explicitly approves the issue or PR.

## Branches

- Start from the latest upstream `main`. Fork the repository if you need push access.
- Use one branch per change and a descriptive name such as `fix/restore-preview`.

## Commits

- Group related changes and their tests in the same commit.
- Write a short commit subject that explains what changed and why.

## Push

- Review the diff and run the [relevant checks](docs/DEVELOPMENT.md).
- Push to your working branch. Avoid direct pushes to `main` and force pushes to shared branches.

## Pull Requests

- Use the [pull request template](.github/pull_request_template.md) to open a PR against `main`.
- Link related work in context. Use `Closes` only if merging the PR resolves the issue.

## Reviews

- Check the changes against the acceptance criteria. Flag regressions and missing tests.
- Address feedback and failed checks, then push fixes to the same branch.

## Merge

- Leave merging to the maintainer once checks pass and review concerns are resolved.
- After the merge, update your local `main` and delete the merged branch.
