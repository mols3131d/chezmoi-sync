// Package cli handles flags, output and process exit codes.
package cli

import (
	"encoding/json"
	"fmt"
	"io"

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
		display := reportOptions{command: req.Command, targets: len(req.Paths), verbose: opts.verbose, apply: req.Apply}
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
