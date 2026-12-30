//go:build ignore

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func main() {
	args := []string{"test", "-timeout=30m", "-count=1", "./..."}
	args = append(args, os.Args[1:]...)

	cmd := exec.Command("go", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if _, exited := err.(*exec.ExitError); !exited {
			fmt.Fprintf(os.Stderr, "go test: %v\n", err)
		}
		os.Exit(1)
	}
}
