# Contributing to chezmoi-sync

Contributions to this personal project are welcome.

## Issues

- Use the [bug report](.github/ISSUE_TEMPLATE/bug.md) for unexpected behavior.
- Use the [change proposal](.github/ISSUE_TEMPLATE/change.md) for features and improvements.
- For substantial changes, open or update an issue before you start.
- Record decisions in the issue and link any design documents.

Reserve the `no-human-intervention` label for issues and pull requests created without human direction or review.

## Branches

- Start from the latest upstream `main`. Fork the repository if you need push access.
- Use one branch per change and a descriptive name such as `fix/restore-preview`.

## Commits

- Group related changes and their tests in the same commit.
- Follow the [commit message template](.gitmessage). To load it in your Git editor, run `git config --local commit.template .gitmessage` once per clone.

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
