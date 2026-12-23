// Command chezmoi-sync reconciles managed files using chezmoi's own state.
package main

import (
	"os"

	"github.com/mols3131d/chezmoi-sync/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
