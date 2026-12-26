//go:build !linux

package syncer

import "os"

// Linux-specific permission bits and xattr namespaces do not apply here.
func checkReplacementMetadata(string) error { return nil }

func checkFileMetadata(*os.File) error { return nil }

func checkReplacementOwner(*os.Root, string, os.FileInfo) error { return nil }

func sameOwner(os.FileInfo, os.FileInfo) bool { return true }
