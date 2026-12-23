// Package cli handles flags, output and process exit codes.
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

const usage = `chezmoi-sync status [--json] [path ...]
chezmoi-sync update [--json]
chezmoi-sync sync [--dry-run | --apply] [--json] [path ...]

status  Compare home, rendered source and the last chezmoi write.
update  Pull into a clean source checkout without applying, then show status.
sync    Check selected changes with Betterleaks. Only --apply writes files.

Paths are exact home-relative names or absolute destination paths.
Git counts use the locally cached upstream. No automatic commit or push.`

// Run executes a single invocation with the supplied output streams.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"status"}
	}
	if args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stdout, usage)
		return 0
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stderr, usage) }
	asJSON := flags.Bool("json", false, "print JSON")
	write := flags.Bool("apply", false, "write checked files")
	dry := flags.Bool("dry-run", false, "check only")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	result, err := syncer.Client{}.Run(syncer.Request{
		Command: args[0], Paths: flags.Args(), Apply: *write, DryRun: *dry,
	})
	if err != nil {
		result.Error = err.Error()
	}
	if *asJSON {
		if err := json.NewEncoder(stdout).Encode(result); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else {
		printReport(stdout, stderr, result)
	}
	if err != nil {
		return 1
	}
	return 0
}

func printReport(stdout, stderr io.Writer, r syncer.Report) {
	if g := r.Git; g != nil {
		fmt.Fprintf(stdout, "git: upstream=%t (cached) ahead=%d behind=%d dirty=%t conflicted=%t\n", g.Upstream, g.Ahead, g.Behind, g.Dirty, g.Conflicted)
	}
	for _, item := range r.Changes {
		fmt.Fprintf(stdout, "%s  %-7s  %s  (%s)\n", item.Status, item.Action, item.Path, item.Reason)
	}
	if r.Error != "" {
		fmt.Fprintln(stderr, "chezmoi-sync:", r.Error)
	} else if len(r.Changes) == 0 {
		fmt.Fprintln(stdout, "No pending file changes.")
	} else if r.Checked && len(r.Applied) == 0 {
		fmt.Fprintln(stdout, "Checks passed. Run sync --apply with the same paths to write.")
	}
	for _, path := range r.Applied {
		fmt.Fprintln(stdout, "verified:", path)
	}
}
