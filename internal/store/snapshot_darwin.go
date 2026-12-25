//go:build darwin

package store

import (
	"os"

	"golang.org/x/sys/unix"
)

func cloneFile(src, dst string) (usedCoW bool, err error) {
	if err := unix.Clonefile(src, dst, 0); err == nil {
		return true, nil
	}
	// Remove any partial destination left by a failed clonefile before falling back.
	_ = os.Remove(dst)
	if err := copyFileStream(src, dst); err != nil {
		return false, err
	}
	return false, nil
}
