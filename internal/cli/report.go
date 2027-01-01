package cli

import (
	"fmt"
	"io"
	"path/filepath"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

func printReport(stdout, stderr io.Writer, r syncer.Report, opts reportOptions) {
	printChanges(stdout, r, opts)
	switch {
	case r.Error != "":
		fmt.Fprintln(stderr, "chezmoi-sync:", r.Error)
	case len(r.Changes) == 0 && (opts.command != "status" || opts.verbose):
		fmt.Fprintln(stdout, "No pending file changes.")
	case r.Checked && !opts.apply:
		fmt.Fprintln(stdout, "Preview only. Use --apply with the same selection to run chezmoi.")
	}
	for _, path := range r.Applied {
		fmt.Fprintln(stdout, "applied:", opts.path(path))
	}
	for _, path := range r.Unverified {
		fmt.Fprintln(stdout, "written, recheck:", opts.path(path))
	}
	for _, path := range r.Failed {
		fmt.Fprintln(stdout, "failed:", opts.path(path))
	}
	for _, path := range r.Skipped {
		fmt.Fprintln(stdout, "skipped:", opts.path(path))
	}
}

type reportOptions struct {
	command string
	destDir string
	targets int
	verbose bool
	apply   bool
}

func (o reportOptions) path(path string) string {
	if o.destDir != "" {
		return filepath.Join(o.destDir, filepath.FromSlash(path))
	}
	return path
}
