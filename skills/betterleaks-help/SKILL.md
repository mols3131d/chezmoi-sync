---
name: betterleaks-help
description: >-
  Find Betterleaks commands and settings for secret scans, custom rules, and
  findings. Use for Betterleaks usage or troubleshooting. Skip for general
  pre-commit or pre-push review.
---

# Betterleaks help

## Daily commands

Run from the dotfiles repository root.

| Command                                                   | Purpose                                                       |
| --------------------------------------------------------- | ------------------------------------------------------------- |
| `mise run check:pii`                                      | Scan tracked text in the working tree                         |
| `mise run check:pii --staged`                             | Reproduce the pre-commit scan of added lines in the Git index |
| `mise exec -- betterleaks config check .betterleaks.toml` | Check the shared rules and run their tests                    |

If `.betterleaks.local.toml` exists, the scan tasks use it. Otherwise, the scan tasks use `.betterleaks.toml`. When diagnosing a local rule, pass the active configuration to `config check`. In other repositories, look for an existing scan task before running the CLI directly.

## Quick lookup

| Command                                                                                        | Purpose                         |
| ---------------------------------------------------------------------------------------------- | ------------------------------- |
| `betterleaks fs <path> --redact --validate=false --analyze=false`                              | Scan local files or directories |
| `betterleaks git <repo> --redact --validate=false --analyze=false`                             | Scan local Git history          |
| `betterleaks config path` (if you passed `--config` to the scan, repeat that option and value) | Find the active configuration   |
| `betterleaks config show ids <config>`                                                         | Check whether a rule is loaded  |

For a standalone scan with custom rules, pass `--config <config>`. Betterleaks does not load `.betterleaks.toml` from the current directory by default. Use `betterleaks <command> --help` to check the flags for the installed version.

### Standalone staged scan

If no project scan task is available, run this Bash command from the repository root. The subshell keeps `pipefail` local and makes the pipeline fail if Git fails.

```bash
(
  set -o pipefail
  git diff --cached --no-ext-diff --no-textconv --no-color --src-prefix=a/ --dst-prefix=b/ -- |
    betterleaks stdin --git-diff --redact --validate=false --analyze=false
)
```

The command scans added lines, not full staged files. It skips binary patches. Use `fs` for working files or `git` for committed history.

## Triage a finding

1. Confirm the scan source and active configuration. Report the rule ID and only the necessary location details. Redaction can leave file paths and surrounding text visible. Do not quote raw values, private patterns, or full reports.
2. If the finding exposes a real credential, recommend rotating or revoking it and removing it from the affected files. For local troubleshooting, keep validation and analysis off. If the finding is unclear, check it locally without sending the value to a provider.
3. For a false positive, reproduce the match with synthetic input under the same rule and configuration. If you change a custom rule, add one test case that must match and one that must not match. Run `betterleaks config check <config>`. Then rerun the original scan to confirm the result. Avoid disabling a rule globally for a single known false positive.

## References

Read only the reference section relevant to the task.

| Reference                                                                                                                  | Read when                                                 |
| -------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| [Scan sources](https://github.com/betterleaks/betterleaks/blob/v2.0.3/docs/scanning.md#pick-a-target)                      | Choose what to scan.                                      |
| [Caller-supplied patches](https://github.com/betterleaks/betterleaks/blob/v2.0.3/docs/scanning.md#caller-supplied-patches) | Diagnose skipped input or scan a specific Git diff.       |
| [Configuration](https://github.com/betterleaks/betterleaks/blob/v2.0.3/docs/config.md)                                     | Trace configuration selection, inheritance, or filters.   |
| [Rule tests](https://github.com/betterleaks/betterleaks/blob/v2.0.3/docs/config.md#check-a-config-and-its-rule-tests)      | Reproduce a match or false positive with synthetic input. |
