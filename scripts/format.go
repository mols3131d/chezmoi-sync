//go:build ignore

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func main() {
	paths := os.Args[1:]
	if len(paths) > 0 && paths[0] == "--" {
		paths = paths[1:]
	}

	var goPaths, biomePaths []string
	biomeArgs := []string{"format", "--write"}
	if len(paths) == 0 {
		goPaths, biomePaths = []string{"."}, []string{"."}
	} else {
		biomeArgs = append(biomeArgs, "--no-errors-on-unmatched")
		for _, path := range paths {
			if filepath.Ext(path) == ".go" {
				goPaths = append(goPaths, path)
			} else {
				biomePaths = append(biomePaths, path)
			}
		}
	}
	if len(goPaths) != 0 {
		run(exec.Command("go", append([]string{"tool", "gofumpt", "-w", "--"}, goPaths...)...))
	}
	if len(biomePaths) != 0 {
		biomeArgs = append(biomeArgs, "--")
		run(exec.Command("biome", append(biomeArgs, biomePaths...)...))
	}
}

func run(cmd *exec.Cmd) {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", cmd, err)
		os.Exit(1)
	}
}
