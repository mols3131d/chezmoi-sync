// Package cli handles flags, output and process exit codes.
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

func execute(req syncer.Request, opts options, stdout, stderr io.Writer) int {
	result, err := (syncer.Client{}).Run(req)
	if err != nil {
		result.Error = err.Error()
	}
	if opts.json {
		if err := json.NewEncoder(stdout).Encode(result); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else {
		display := reportOptions{command: req.Command, targets: len(req.Paths), verbose: opts.verbose}
		if opts.absolute {
			display.destDir = result.DestDir
		}
		printReport(stdout, stderr, result, display)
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
	printSnapshots(stdout, r, opts)
	if opts.command == "snapshot list" && r.Error == "" {
		if len(r.Snapshots) == 0 {
			fmt.Fprintln(stdout, "No snapshots available.")
		}
		return
	}
	if r.RestoreID != "" {
		fmt.Fprintln(stdout, "restore target:", r.RestoreID)
		for _, a := range r.Restore {
			fmt.Fprintf(stdout, "%s", opts.path(a.Path))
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
			fmt.Fprintln(stdout, "restored:", opts.path(path))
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
			fmt.Fprintln(stdout, "recovered:", opts.path(path))
		}
	} else if r.Checked && len(r.Recovery) > 0 {
		fmt.Fprintln(stdout, "Recovery checks passed. Run recover --apply with the same path to confirm.")
	} else if len(r.Changes) == 0 && (opts.command != "status" || opts.verbose) {
		fmt.Fprintln(stdout, "No pending file changes.")
	} else if r.Checked && len(r.Applied) == 0 {
		fmt.Fprintln(stdout, "Checks passed. To write, use --apply with the same selection.")
	}
	for _, path := range r.Unverified {
		fmt.Fprintln(stdout, "written, recheck:", opts.path(path))
	}
	for _, path := range r.Applied {
		fmt.Fprintln(stdout, "verified:", opts.path(path))
	}
	for _, path := range r.Failed {
		fmt.Fprintln(stdout, "write failed:", opts.path(path))
	}
	for _, path := range r.Skipped {
		fmt.Fprintln(stdout, "not attempted:", opts.path(path))
	}
	for _, path := range r.Remaining {
		fmt.Fprintln(stdout, "changed after sync:", opts.path(path))
	}
	for _, rec := range r.Recovery {
		// The active checkout can differ from the one recorded in the journal.
		base := "original destination"
		if rec.Action == "re-add" {
			base = "original checkout"
		}
		fmt.Fprintf(stdout, "unfinished %s: %s (inspect with recover, staging path %q relative to %s)\n", rec.Action, opts.path(rec.Path), rec.Stage, base)
		for _, path := range rec.Parents {
			fmt.Fprintln(stdout, "check parent directory:", opts.path(path))
		}
		for _, path := range rec.Earlier {
			fmt.Fprintln(stdout, "earlier write:", opts.path(path))
		}
		for _, path := range rec.Later {
			fmt.Fprintln(stdout, "later in original plan:", opts.path(path))
		}
	}
}

func printSnapshots(stdout io.Writer, r syncer.Report, opts reportOptions) {
	for _, snap := range r.Snapshots {
		if !opts.verbose && opts.command != "snapshot list" && snap.Status == "complete" {
			continue
		}
		position := ""
		if snap.Index > 0 {
			position = fmt.Sprintf("%d ", snap.Index)
		}
		fmt.Fprintf(stdout, "snapshot %s%s  %s  %s  (%d entries)\n", position, snap.ID, snap.Status, snap.CreatedAt, snap.Entries)
		if opts.command == "snapshot list" {
			for _, path := range snap.Paths {
				fmt.Fprintln(stdout, "  ", opts.path(path))
			}
		}
	}
	if r.Interrupted != "" && r.Interrupted != r.Error {
		fmt.Fprintln(stdout, r.Interrupted)
	}
}

type reportOptions struct {
	command string
	targets int
	verbose bool
	destDir string
}

func (o reportOptions) path(path string) string {
	if o.destDir == "" || path == "" {
		return path
	}
	return filepath.Join(o.destDir, filepath.FromSlash(path))
}

func printChanges(out io.Writer, r syncer.Report, opts reportOptions) {
	details := opts.verbose || opts.command == "sync" || (opts.command == "status" && opts.targets == 1)
	review := false
	for _, item := range r.Changes {
		fmt.Fprintf(out, "%s %s  %s", item.Status, opts.path(item.Path), item.Action)
		if item.Action == "review" {
			review = true
		}
		if item.Action == "review" || opts.verbose {
			reason := item.Reason
			if !details {
				reason = strings.TrimSuffix(reason, "; inspect with chezmoi merge")
			}
			fmt.Fprintf(out, "  (%s)", reason)
		}
		fmt.Fprintln(out)
	}
	if !review {
		return
	}
	switch {
	case details:
		fmt.Fprintln(out, "\nCompare the home and source files, resolve review items, then run 'chezmoi-sync status' again.")
	case opts.targets > 0:
		fmt.Fprintln(out, "\nAdd -v before the selected paths for review steps.")
	default:
		fmt.Fprintln(out, "\nRun 'chezmoi-sync status -v' for review steps.")
	}
}
