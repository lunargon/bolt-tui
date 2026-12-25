//go:build linux

package store

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func cloneFile(src, dst string) (usedCoW bool, err error) {
	srcFile, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer srcFile.Close()

	dstFile, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return false, err
	}

	cleanup := func() {
		_ = dstFile.Close()
		_ = os.Remove(dst)
	}

	if err := unix.IoctlFileClone(int(dstFile.Fd()), int(srcFile.Fd())); err == nil {
		if err := dstFile.Close(); err != nil {
			_ = os.Remove(dst)
			return false, err
		}
		return true, nil
	}

	// Reflink unsupported on this filesystem (e.g. ext4); fall back to stream copy.
	if _, err := dstFile.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return false, err
	}
	if err := dstFile.Truncate(0); err != nil {
		cleanup()
		return false, err
	}
	if _, err := io.Copy(dstFile, srcFile); err != nil {
		cleanup()
		return false, err
	}
	if err := dstFile.Close(); err != nil {
		_ = os.Remove(dst)
		return false, err
	}
	return false, nil
}
