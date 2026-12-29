//go:build !linux

package syncer

import "os"

func leaseUnavailable(*os.Root, error) bool { return false }
