//go:build !linux

package syncer

// Linux-specific permission bits and xattr namespaces do not apply here.
func checkReplacementMetadata(string) error { return nil }
