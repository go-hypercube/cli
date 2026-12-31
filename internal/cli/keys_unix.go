//go:build !windows

package cli

import "os"

// syncKeyDirectory persists the renamed key file's directory entry on Unix.
func syncKeyDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = directory.Close() }()
	return directory.Sync()
}
