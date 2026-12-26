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
	source, err := filepath.Rel(root, item.file.SourceAbsolute)
	if err != nil || !filepath.IsLocal(source) || source == "." {
		return fmt.Errorf("source outside working tree for %q", item.Path)
	}

	// Feed the exact candidate to every scan, even if an editor replaces
	// the input file. Keep the original absolute home path for captures
	// and the pathless stdin check for rendered content.
	legacyPath := ""
	if item.Action == capture {
		legacyPath = item.file.Absolute
	}
	home, source := filepath.ToSlash(item.Path), filepath.ToSlash(source)
	paths := []string{legacyPath, home}
	if source != home {
		paths = append(paths, source)
	}

	args := []string{"stdin", "--redact", "--validate=false", "--analyze=false", "--no-banner", "--exit-code=42"}
	for _, name := range []string{".betterleaks.local.toml", ".betterleaks.toml"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			args = append(args, "--config", name)
			break
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	for _, path := range paths {
		flags := args
		if path != "" {
			flags = append(flags, "--set-attr=resource=fs.content", "--set-attr=path="+path)
		}
		cmd := exec.Command("betterleaks", flags...)
		cmd.Dir = root
		cmd.Stdin = bytes.NewReader(contents)
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 42 {
				return fmt.Errorf("betterleaks finding in %q, inspect locally with --redact", item.Path)
			}
			return fmt.Errorf("betterleaks failed for %q: %w", item.Path, err)
		}
	}
	return nil
}
