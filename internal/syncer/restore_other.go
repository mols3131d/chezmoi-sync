//go:build !unix && !windows

package syncer

import "os"

func restoreParentID(info os.FileInfo) string { return info.Mode().String() }

func checkRestoreAccess(dir, _ string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	return f.Close()
}
