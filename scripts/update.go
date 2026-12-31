//go:build ignore

package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
)

func main() {
	dryRun := flag.Bool("dry-run", false, "show available tool upgrades without installing them")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}

	args := []string{"upgrade", "--no-global", "--no-prune"}
	if *dryRun {
		args = append(args, "--dry-run")
	}
	cmd := exec.Command("mise", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", cmd, err)
		os.Exit(1)
	}
}
