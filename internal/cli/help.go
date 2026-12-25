package cli

import (
	"fmt"
	"io"
)

const overview = `Compare and sync managed files between your home and chezmoi source.

Commands
  chezmoi-sync status   Show pending changes and their direction (default).
  chezmoi-sync update   Pull the source checkout and refresh the plan.
  chezmoi-sync sync     Preview changes by default. Use --apply to write.

Options after a command
  --json       Print the command report as JSON.
  -h, --help   Show help for the selected command.

Requires chezmoi file mode with hooks and Git automation disabled.

Use 'chezmoi-sync help <command>' or 'chezmoi-sync <command> --help'
for options, examples and safety checks.`

const paths = `Paths
  Use exact home-relative or absolute destination file paths.
  Put options before paths. Omit paths to select all pending changes.`

var commandHelp = map[string]string{
	"status": `chezmoi-sync status [--json] [path ...]

Compare home files and rendered source with the last recorded write.
With no command, chezmoi-sync runs status. Unchanged managed files
are valid selections and produce no change rows.

Plan
  re-add   Copy a home edit into the source checkout.
  apply    Write the rendered source to the home directory.
  review   A decision is needed before syncing the selection.

The two status columns compare the last write with home, then home with
the rendered source. Both home edits and conflicts can show MM.
Git ahead/behind counts use the cached upstream. A successful status
can still include review items.
The marker ?? means a special entry was left unevaluated. Inspect it
separately and select ordinary files by path to sync them.

` + paths + `

Examples
  chezmoi-sync status
  chezmoi-sync status --json .gitconfig`,

	"update": `chezmoi-sync update [--json]

Run 'chezmoi update --apply=false' and show the refreshed plan.
This changes the source checkout only. Home files stay untouched.

Requires a clean Git checkout with an upstream, no unpushed commits
and the default chezmoi update command. Takes no paths.

Example
  chezmoi-sync update --json`,

	"sync": `chezmoi-sync sync [--dry-run | --apply] [--json] [path ...]

Check the selected changes against the local source checkout.
Sync never pulls, commits or pushes.

Options
  --dry-run   Check for conflicts and scan with Betterleaks (default).
  --apply     Write checked content and verify the selection after writing.
  --json      Print the plan and verified paths as JSON.

` + paths + `

Every explicit path must have a pending change. Betterleaks checks the
full text under both home-relative and working-tree-relative paths.
Review items, failed checks and a checkout behind its cached upstream
block writes. Sync requires hard links. A later failure can leave files
updated. In JSON, applied lists verified writes and unverified lists
writes to recheck. Inspect status again before retrying.

Examples
  chezmoi-sync sync
  chezmoi-sync sync --dry-run .gitconfig
  chezmoi-sync sync --apply .gitconfig`,
}

func showHelp(topics []string, stdout, stderr io.Writer) int {
	if len(topics) == 0 {
		fmt.Fprintln(stdout, overview)
		return 0
	}
	if help, ok := commandHelp[topics[0]]; ok && len(topics) == 1 {
		fmt.Fprintln(stdout, help)
		return 0
	}
	fmt.Fprintln(stderr, "Usage: chezmoi-sync help [status|update|sync]")
	return 2
}
