//go:build ignore

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func main() {
	commands := [][]string{
		{"golangci-lint", "fmt", "--no-config", "--enable", "gofumpt", "--diff", "."},
		{"biome", "check", "."},
		{"go", "vet", "./..."},
		{"go", "run", "./mise-tasks/test.go"},
	}
	for _, args := range commands {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", cmd, err)
			os.Exit(1)
		}
	}
}
