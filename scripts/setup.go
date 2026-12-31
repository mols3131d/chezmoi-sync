//go:build ignore

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func main() {
	commands := []*exec.Cmd{
		exec.Command("go", "mod", "download"),
		exec.Command("go", "mod", "verify"),
		exec.Command("lefthook", "install"),
	}
	for _, cmd := range commands {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", cmd, err)
			os.Exit(1)
		}
	}
}
