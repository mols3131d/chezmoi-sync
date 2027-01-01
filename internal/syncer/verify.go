package syncer

import (
	"fmt"

	"github.com/mols3131d/chezmoi-sync/internal/chezmoi"
)

func verifyWrite(cfg chezmoi.Config, item Change) error {
	if err := cfg.CheckRoots(); err != nil {
		return fmt.Errorf("%q: verify: %w", item.Path, err)
	}
	want := item.TargetDigest
	if item.Action == capture {
		want = item.HomeDigest
		if source, err := chezmoi.ReadFile(item.File.SourceAbsolute); err != nil || source.Digest != want {
			return fmt.Errorf("%q: source does not match the planned edit after re-add", item.Path)
		}
	}
	home, err := chezmoi.ReadFile(item.File.Absolute)
	if err != nil || home.Digest != want {
		return fmt.Errorf("%q: home file does not match the plan after %s", item.Path, item.Action)
	}
	if item.Action == deploy && !chezmoi.SameFileMode(home.Mode, item.Mode) {
		return fmt.Errorf("%q: home permissions do not match the plan after apply", item.Path)
	}
	return nil
}
