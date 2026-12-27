# Contributing to chezmoi-sync

Contributions to this personal project are welcome.

## Issues

- Choose [Problem](.github/ISSUE_TEMPLATE/problem.md) when behavior differs from what you expected. You can report it without suggesting a fix.
- Choose [Proposal](.github/ISSUE_TEMPLATE/proposal.md) when you have a change in mind.
- Open a blank issue if neither fits.
- Use `bug` for defects, `enhancement` for improvements, and `documentation` for documentation changes.
- For substantial changes, open or update an issue before you start.
- Record decisions in the issue and link any design documents. Link related issues when useful.

Reserve the `no-human-intervention` label for issues and pull requests created without human direction or review.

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

- Open a pull request against `main` with code or documentation changes to review.
- Use the [pull request template](.github/pull_request_template.md).

## Reviews

- Check the changes against the acceptance criteria. Flag regressions and missing tests.
- Address feedback and failed checks, then push fixes to the same branch.

## Merge

- Leave merging to the maintainer once checks pass and review concerns are resolved.
- After the merge, update your local `main` and delete the merged branch.
