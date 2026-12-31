package cli

const overview = `chezmoi-sync chooses which files to apply or re-add.
It leaves conflicts untouched and runs chezmoi with your existing settings.

Commands
  chezmoi-sync status       Show pending changes (default command).
  chezmoi-sync sync         Preview changes, or run chezmoi with --apply.
  chezmoi-sync completion   Generate Bash, Zsh, Fish or PowerShell scripts.

` + commonHelp

const paths = `Use exact home-relative or absolute destination paths. Options may follow
paths. Use -- before literal paths that start with a dash.

Templated ignore and removal rules require explicit paths.
For repositories with externals, use chezmoi directly.`

var commandHelp = map[string]string{
	"status": `chezmoi-sync status [--json] [path ...]

Compare the home file and rendered source with the last recorded write.
Each pending file is marked apply, re-add or review.

` + paths,
	"sync": `chezmoi-sync sync [--dry-run | --apply] [--json] [path ...]

Preview by default. With --apply, run chezmoi for the selected files.
Skip conflicts, templates and files that need manual review. Stop on
a changed plan or a failure; earlier commands are not undone.

` + paths,
}

const commonHelp = `
Options
  -n, --dry-run           Preview sync without running write commands.
  -v, --verbose           Show reasons for the proposed actions.
  -p, --path-style STYLE  Display relative (default) or absolute paths.
      --json              Print JSON.
  -h, --help              Show help.`
