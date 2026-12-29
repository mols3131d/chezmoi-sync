package cli

const overview = `Compare and sync managed files between your home and chezmoi source.

Commands
  chezmoi-sync status            Show pending changes (default).
  chezmoi-sync update            Pull and refresh the plan.
  chezmoi-sync sync              Preview changes. Use --apply to write.
  chezmoi-sync snapshot list     List snapshots without planning changes.
  chezmoi-sync snapshot restore  Preview or restore a full snapshot.
  chezmoi-sync restore           Short form of snapshot restore.
  chezmoi-sync completion        Generate Bash, Zsh, Fish or PowerShell scripts.
  chezmoi-sync recover           Check one interrupted write.

` + commonHelp + `

Requires chezmoi file mode with hooks and Git automation disabled.

Use 'chezmoi-sync help <command>' or 'chezmoi-sync <command> --help'
for options, examples and safety checks.`

const paths = `Paths
  Use exact home-relative or absolute destination paths, even outside home.
  Quote paths with spaces. --source-path is not supported.
  Omit paths to select all pending changes. Options can follow paths.
  Use -- before literal paths that start with a dash.`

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
A clean status is silent. Review rows include a short reason. Select one
file for review steps. Use -v for steps, Git details and snapshots.
Git conflicts, a checkout behind upstream and interruptions remain visible.
The marker ?? means an entry was left unevaluated. For an unfinished
write, inspect the recovery report before syncing that path.

` + paths + `

Examples
  chezmoi-sync status
  chezmoi-sync status ".config/My App/settings" -v -p absolute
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
block writes. Before writing, sync saves the complete local inventory,
including unselected entries, under ~/.chezmoi-sync. Close other writers.
An error can leave earlier writes in place. In JSON, applied lists
verified writes, unverified lists writes to recheck, failed identifies
the file that could not be installed and skipped lists unattempted paths.
A full sync also reports remaining changes discovered after writing.
Check recovery entries before retrying.

Examples
  chezmoi-sync sync
  chezmoi-sync sync -n ~/.gitconfig
  chezmoi-sync sync ~/.gitconfig -n
  chezmoi-sync -n sync ~/.gitconfig
  chezmoi-sync sync .gitconfig --apply`,

	"list": `chezmoi-sync snapshot list [--json]

List snapshots without planning file changes. Use the displayed position
or ID with 'chezmoi-sync snapshot restore'.`,

	"restore": `{{.CommandPath}} [--dry-run | --apply [--force]] [--json] <position|id|active>

Preview all local home, source and baseline changes. Position 1 is the
newest completed snapshot. Run snapshot list for IDs. The preview
records the chosen ID and current state. Run --apply only after review.
If later edits would be lost, --force is also required. A new sync or
a changed file requires a fresh preview even with --force.

After interruption, inspect status and any recovery records. Use the
interrupted sync ID to rewind it, or active to undo a partial restore.

Examples
  {{.CommandPath}} 1
  {{.CommandPath}} ID --apply`,

	"recover": `chezmoi-sync recover [--apply] [--json] path

Check one unfinished write by its home path. Preview is read-only.
With --apply, confirm or repair the recorded baseline and clear the
interruption record. This never replaces either file or deletes a backup.

Review both files, their permissions and any staging directory first.
Staging paths are relative to home for apply and the Git working tree
for re-add. Preserve any original before moving the staging directory
out of the way. If files disagree, reconcile them manually. A completed
removal requires both files, the mapping and the baseline to be absent.

Examples
  chezmoi-sync recover .gitconfig
  chezmoi-sync recover --apply .gitconfig`,
}

const commonHelp = `
Common options
  -n, --dry-run           Preview sync or restore only (default for both).
  -v, --verbose           Include reasons, Git details and snapshots.
  -p, --path-style STYLE  Display relative (default) or absolute paths.
      --json              Print the original JSON report without hints.
  -h, --help              Show help.

Place common options before the command or on either side of a target.
Use -- before literal targets. Use --apply and --force only after the command.
Long options require two dashes. Path style never changes selection or JSON.`
