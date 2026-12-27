# Contributing to chezmoi-sync

Contributions to this personal project are welcome.

## Issues

- For substantial changes, open or update an issue before you start.
- Describe the problem, scope, and acceptance criteria. Record decisions in the issue and link any design documents.

## Branches

- Create a branch from the latest upstream `main`. Fork the repository first if you need push access.
- Keep each branch focused on one change. Use a descriptive name such as `fix/restore-preview`.

## Commits

- Group related changes and their tests in the same commit.
- Use a short, imperative subject such as `Show missing files in the restore preview`.

## Push

- Review the diff and run the [relevant checks](docs/DEVELOPMENT.md) before pushing.
- Push to your working branch. Avoid direct pushes to `main` and force pushes to shared branches.

## Pull Requests

- Open a pull request against `main` with code or documentation changes to review.
- Summarize what changed, why, and how you verified it.
- Use `Refs #123` for related work. Use `Closes #123` only when merging completes the issue.

## Reviews

- Check the changes against the acceptance criteria. Flag regressions and missing tests.
- Address feedback and failed checks, then push fixes to the same branch.

## Merge

- Leave merging to the maintainer once checks pass and review concerns are resolved.
- After the merge, update your local `main` and delete the merged branch.

## License

- Contribute original code under the [Zero-Clause BSD license](LICENSE) (0BSD).
- Preserve third-party licenses and notices.
