// Package store provides a memory-safe wrapper around go.etcd.io/bbolt
// with cursor pagination, recursive nested bucket operations, and file validation.
package store

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const boltMagic uint32 = 0xED0CDAED

var candidatePageSizes = []int64{4096, 8192, 16384, 32768, 65536}

// ValidateFile verifies that path points to an existing, non-empty BoltDB/bbolt file
// by checking its metadata magic header before opening it.
func ValidateFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a directory, not a BoltDB file", path)
	}
	if info.Size() < 32 {
		return fmt.Errorf("file %s is too small or empty (%d bytes) to be a valid BoltDB file", filepath.Base(path), info.Size())
	}

	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	if hasMagicAt(f, 16) {
		return nil
	}

	for _, pageSize := range candidatePageSizes {
		if info.Size() >= pageSize+20 && hasMagicAt(f, pageSize+16) {
			return nil
		}
	}

	return fmt.Errorf("%s is not a valid BoltDB/bbolt database (invalid magic header)", filepath.Base(path))
}

func hasMagicAt(r io.ReaderAt, offset int64) bool {
	var buf [4]byte
	n, err := r.ReadAt(buf[:], offset)
	if err != nil || n < 4 {
		return false
	}
	return binary.LittleEndian.Uint32(buf[:]) == boltMagic || binary.BigEndian.Uint32(buf[:]) == boltMagic
}
