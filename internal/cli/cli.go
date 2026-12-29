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

// Run executes a single invocation with the supplied output streams.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"status"}
	}
	switch args[0] {
	case "-h", "--help", "help":
		return showHelp(args[1:], stdout, stderr)
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	// Route help to stdout and parse errors to stderr after Parse returns.
	flags.Usage = func() {}
	asJSON := flags.Bool("json", false, "print JSON")
	write := flags.Bool("apply", false, "write checked files")
	dry := flags.Bool("dry-run", false, "check only")
	var force, verbose bool
	if args[0] == "status" {
		flags.BoolVar(&verbose, "v", false, "show details")
		flags.BoolVar(&verbose, "verbose", false, "show details")
	}
	if args[0] == "restore" {
		flags.BoolVar(&force, "force", false, "discard previewed later edits")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return showHelp(args[:1], stdout, stderr)
		}
		fmt.Fprintln(stderr, "Run 'chezmoi-sync help' for usage.")
		return 2
	}
	result, err := syncer.Client{}.Run(syncer.Request{
		Command: args[0], Paths: flags.Args(), Apply: *write, DryRun: *dry, Force: force,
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
		printReport(stdout, stderr, result, reportOptions{
			command: args[0], targets: flags.NArg(), verbose: verbose,
		})
	}
	if err != nil {
		return 1
	}
	return 0
}

func printReport(stdout, stderr io.Writer, r syncer.Report, opts reportOptions) {
	if g := r.Git; g != nil && (opts.verbose || g.Conflicted || g.Behind > 0) {
		fmt.Fprintf(stdout, "git: upstream=%t (cached) ahead=%d behind=%d dirty=%t conflicted=%t\n", g.Upstream, g.Ahead, g.Behind, g.Dirty, g.Conflicted)
	}
	printChanges(stdout, r, opts)
	for _, snap := range r.Snapshots {
		if !opts.verbose && snap.Status == "complete" {
			continue
		}
		position := ""
		if snap.Index > 0 {
			position = fmt.Sprintf("%d ", snap.Index)
		}
		fmt.Fprintf(stdout, "snapshot %s%s  %s  %s  (%d entries)\n", position, snap.ID, snap.Status, snap.CreatedAt, snap.Entries)
	}
	if r.Interrupted != "" && r.Interrupted != r.Error {
		fmt.Fprintln(stdout, r.Interrupted)
	}
	if r.RestoreID != "" {
		fmt.Fprintln(stdout, "restore target:", r.RestoreID)
		for _, a := range r.Restore {
			fmt.Fprintf(stdout, "%s", a.Path)
			if a.Home != "" {
				fmt.Fprintf(stdout, "  home=%s", a.Home)
			}
			if a.Source != "" {
				fmt.Fprintf(stdout, "  source=%s", a.Source)
			}
			if a.Baseline != "" {
				fmt.Fprintf(stdout, "  baseline=%s", a.Baseline)
			}
			if a.LaterEdit {
				fmt.Fprint(stdout, "  WARNING: later edit will be lost")
			}
			fmt.Fprintln(stdout)
		}
		for _, path := range r.Restored {
			fmt.Fprintln(stdout, "restored:", path)
		}
	}
	if r.Error != "" {
		fmt.Fprintln(stderr, "chezmoi-sync:", r.Error)
	} else if r.RestoreID != "" {
		if r.RestoreApplied {
			fmt.Fprintln(stdout, "Restore verified.")
		} else {
			flags := "--apply"
			if len(r.LaterEdits) > 0 {
				flags += " --force"
			}
			fmt.Fprintf(stdout, "To confirm this preview, run chezmoi-sync restore %s %s\n", flags, r.RestoreID)
		}
	} else if len(r.Recovered) > 0 {
		for _, path := range r.Recovered {
			fmt.Fprintln(stdout, "recovered:", path)
		}
	} else if r.Checked && len(r.Recovery) > 0 {
		fmt.Fprintln(stdout, "Recovery checks passed. Run recover --apply with the same path to confirm.")
	} else if len(r.Changes) == 0 {
		if opts.command != "status" || opts.verbose {
			fmt.Fprintln(stdout, "No pending file changes.")
		}
	} else if r.Checked && len(r.Applied) == 0 {
		fmt.Fprintln(stdout, "Checks passed. To write, use --apply with the same selection.")
	}
	for _, path := range r.Unverified {
		fmt.Fprintln(stdout, "written, recheck:", path)
	}
	for _, path := range r.Applied {
		fmt.Fprintln(stdout, "verified:", path)
	}
	for _, path := range r.Failed {
		fmt.Fprintln(stdout, "write failed:", path)
	}
	for _, path := range r.Skipped {
		fmt.Fprintln(stdout, "not attempted:", path)
	}
	for _, path := range r.Remaining {
		fmt.Fprintln(stdout, "changed after sync:", path)
	}
	for _, rec := range r.Recovery {
		fmt.Fprintf(stdout, "unfinished %s: %s (inspect with recover, staging path %q)\n", rec.Action, rec.Path, rec.Stage)
		for _, path := range rec.Parents {
			fmt.Fprintln(stdout, "check parent directory:", path)
		}
		for _, path := range rec.Earlier {
			fmt.Fprintln(stdout, "earlier write:", path)
		}
		for _, path := range rec.Later {
			fmt.Fprintln(stdout, "later in original plan:", path)
		}
	}
}
