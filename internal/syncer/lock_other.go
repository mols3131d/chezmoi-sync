//go:build !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !windows

package syncer

import (
	"errors"
	"os"
	"os/exec"
)

func lockJournal(*os.Root) (*os.File, error) {
	return nil, errors.New("no supported sync lock on this platform")
}
func inheritLock(*exec.Cmd, *os.File) {}
func syncDir(*os.Root) error          { return nil }
