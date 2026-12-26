//go:build !linux && !windows

package syncer

import (
	"errors"
	"fmt"
	"os"
	"runtime"
)

var errReplacementUnsupported = fmt.Errorf("file replacement on %s: %w", runtime.GOOS, errors.ErrUnsupported)

func openGuardedFile(*os.Root, string) (*os.File, error) {
	return nil, errReplacementUnsupported
}

func checkWriterGuard(*os.File) error { return errReplacementUnsupported }
