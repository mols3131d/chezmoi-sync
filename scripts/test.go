//go:build ignore

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func main() {
	args := append([]string{"test", "-short", "./..."}, os.Args[1:]...)
	cmd := exec.Command("go", args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if _, exited := err.(*exec.ExitError); !exited {
			fmt.Fprintf(os.Stderr, "go test: %v\n", err)
		}
		os.Exit(1)
	}
}
