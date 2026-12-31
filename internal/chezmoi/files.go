package chezmoi

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"runtime"
)

// Windows chezmoi, like os.Chmod, checks only a file's read-only attribute.
func SameFileMode(a, b os.FileMode) bool {
	if runtime.GOOS == "windows" {
		return a&0o200 == b&0o200
	}
	return a.Perm() == b.Perm()
}

func Digest(contents []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(contents))
}

type FileState struct {
	Contents []byte
	Digest   string
	Mode     os.FileMode
}

var errNotRegular = errors.New("expected a regular file")

// ReadFile reads an ordinary file. A missing file has no digest.
func ReadFile(path string) (FileState, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return FileState{}, nil
	}
	if err != nil {
		return FileState{}, err
	}
	if !info.Mode().IsRegular() {
		return FileState{}, errNotRegular
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return FileState{}, err
	}
	return FileState{Contents: data, Digest: Digest(data), Mode: info.Mode().Perm()}, nil
}
