//go:build ignore

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func main() {
	args := append([]string{"build", "-trimpath"}, os.Args[1:]...)
	args = append(args, "-o", "bin/", ".")
	cmd := exec.Command("go", args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if _, exited := err.(*exec.ExitError); !exited {
			fmt.Fprintf(os.Stderr, "go build: %v\n", err)
		}
		os.Exit(1)
	}
}
