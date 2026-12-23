package syncer

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func scan(root string, item Change, contents []byte) error {
	args := []string{"stdin"}
	if item.Action == capture {
		args[0] = "fs"
	}
	for _, name := range []string{".betterleaks.local.toml", ".betterleaks.toml"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			args = append(args, "--config", name)
			break
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	args = append(args, "--redact", "--validate=false", "--analyze=false", "--no-banner", "--exit-code=42")
	if item.Action == capture {
		args = append(args, "--", item.file.Absolute)
	}
	cmd := exec.Command("betterleaks", args...)
	cmd.Dir = root
	if item.Action != capture {
		cmd.Stdin = bytes.NewReader(contents)
	}
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 42 {
			return fmt.Errorf("betterleaks finding in %q, inspect locally with --redact", item.Path)
		}
		return fmt.Errorf("betterleaks failed for %q: %w", item.Path, err)
	}
	return nil
}
