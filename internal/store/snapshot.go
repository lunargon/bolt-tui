package store

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	bbolterrors "go.etcd.io/bbolt/errors"
)

// SnapshotDB exposes a point-in-time, read-only copy of a BoltDB file.
// On APFS (macOS) and reflink-capable Linux filesystems (Btrfs/XFS) it uses
// zero-copy clone operations, falling back to streaming copy otherwise.
type SnapshotDB struct {
	sourcePath   string
	tempDir      string
	tempPath     string
	inner        *DB
	usedCoW      bool
	autoFallback bool
	mu           sync.RWMutex
}

var _ Backend = (*SnapshotDB)(nil)

func copyFileStream(src, dst string) error {
	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()

	dstFile, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}

	if _, err := io.Copy(dstFile, srcFile); err != nil {
		_ = dstFile.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := dstFile.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}

func createSnapshotHandle(sourcePath string) (tempDir, tempPath string, inner *DB, usedCoW bool, err error) {
	backoffs := []time.Duration{0, 50 * time.Millisecond, 150 * time.Millisecond}
	var lastErr error

	for _, wait := range backoffs {
		if wait > 0 {
			time.Sleep(wait)
		}

		dir, mkErr := os.MkdirTemp("", "bolt-tui-snap-*")
		if mkErr != nil {
			return "", "", nil, false, fmt.Errorf("create snapshot temp dir: %w", mkErr)
		}
		dst := filepath.Join(dir, filepath.Base(sourcePath))

		cow, cloneErr := cloneFile(sourcePath, dst)
		if cloneErr != nil {
			_ = os.RemoveAll(dir)
			return "", "", nil, false, fmt.Errorf("snapshot copy failed: %w", cloneErr)
		}

		candidate := &DB{
			Path:     dst,
			ReadOnly: true,
			Timeout:  1 * time.Second,
		}
		if openErr := candidate.Open(); openErr != nil {
			_ = os.RemoveAll(dir)
			lastErr = openErr
			if errors.Is(openErr, bbolterrors.ErrChecksum) || errors.Is(openErr, bbolterrors.ErrInvalid) {
				// Retry briefly in case a non-CoW copy caught a writer mid-fsync.
				continue
			}
			return "", "", nil, false, openErr
		}

		return dir, dst, candidate, cow, nil
	}

	return "", "", nil, false, fmt.Errorf("failed to open consistent snapshot after retries: %w", lastErr)
}

// OpenSnapshot creates a read-only point-in-time snapshot of sourcePath.
func OpenSnapshot(sourcePath string) (*SnapshotDB, error) {
	tempDir, tempPath, inner, usedCoW, err := createSnapshotHandle(sourcePath)
	if err != nil {
		return nil, err
	}
	return &SnapshotDB{
		sourcePath: sourcePath,
		tempDir:    tempDir,
		tempPath:   tempPath,
		inner:      inner,
		usedCoW:    usedCoW,
	}, nil
}

// UsedCoW reports whether the active snapshot was created using a CoW clone.
func (s *SnapshotDB) UsedCoW() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.usedCoW
}

// AutoFallback reports whether this snapshot was opened automatically after ErrTimeout.
func (s *SnapshotDB) AutoFallback() bool {
	return s.autoFallback
}

// DisplayPath returns the original database path rather than the temp snapshot path.
func (s *SnapshotDB) DisplayPath() string {
	return s.sourcePath
}

// Mode returns ModeSnapshot.
func (s *SnapshotDB) Mode() Mode {
	return ModeSnapshot
}

// IsReadOnly always returns true for snapshots.
func (s *SnapshotDB) IsReadOnly() bool {
	return true
}

// CanRefresh always returns true for snapshots.
func (s *SnapshotDB) CanRefresh() bool {
	return true
}

// Refresh creates a new snapshot before swapping it in, leaving the current
// snapshot intact if creating or opening the new one fails.
func (s *SnapshotDB) Refresh() error {
	newDir, newPath, newInner, newCoW, err := createSnapshotHandle(s.sourcePath)
	if err != nil {
		return err
	}

	s.mu.Lock()
	oldDir := s.tempDir
	oldInner := s.inner
	s.tempDir = newDir
	s.tempPath = newPath
	s.inner = newInner
	s.usedCoW = newCoW
	s.mu.Unlock()

	if oldInner != nil {
		_ = oldInner.Close()
	}
	if oldDir != "" {
		_ = os.RemoveAll(oldDir)
	}
	return nil
}

// Close closes the active snapshot handle and removes its temporary directory.
func (s *SnapshotDB) Close() error {
	s.mu.Lock()
	inner := s.inner
	dir := s.tempDir
	s.inner = nil
	s.tempDir = ""
	s.tempPath = ""
	s.mu.Unlock()

	var closeErr error
	if inner != nil {
		closeErr = inner.Close()
	}
	if dir != "" {
		if rmErr := os.RemoveAll(dir); rmErr != nil && closeErr == nil {
			closeErr = rmErr
		}
	}
	return closeErr
}

// GetRootBuckets returns cloned names of all root buckets in the snapshot.
func (s *SnapshotDB) GetRootBuckets() ([][]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.inner == nil {
		return nil, bbolterrors.ErrDatabaseNotOpen
	}
	return s.inner.GetRootBuckets()
}

// ListEntriesPage returns a paginated slice of entries from the snapshot.
func (s *SnapshotDB) ListEntriesPage(path BucketPath, startKey []byte, limit int) (*PageResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.inner == nil {
		return nil, bbolterrors.ErrDatabaseNotOpen
	}
	return s.inner.ListEntriesPage(path, startKey, limit)
}

// GetValue returns a cloned value for key in the snapshot.
func (s *SnapshotDB) GetValue(path BucketPath, key []byte) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.inner == nil {
		return nil, bbolterrors.ErrDatabaseNotOpen
	}
	return s.inner.GetValue(path, key)
}

// CreateBucket always returns ErrDatabaseReadOnly for snapshots.
func (s *SnapshotDB) CreateBucket(BucketPath, []byte) error {
	return bbolterrors.ErrDatabaseReadOnly
}

// DeleteBucket always returns ErrDatabaseReadOnly for snapshots.
func (s *SnapshotDB) DeleteBucket(BucketPath) error {
	return bbolterrors.ErrDatabaseReadOnly
}

// RenameBucket always returns ErrDatabaseReadOnly for snapshots.
func (s *SnapshotDB) RenameBucket(BucketPath, []byte, []byte) error {
	return bbolterrors.ErrDatabaseReadOnly
}

// PutValue always returns ErrDatabaseReadOnly for snapshots.
func (s *SnapshotDB) PutValue(BucketPath, []byte, []byte) error {
	return bbolterrors.ErrDatabaseReadOnly
}

// DeleteValue always returns ErrDatabaseReadOnly for snapshots.
func (s *SnapshotDB) DeleteValue(BucketPath, []byte) error {
	return bbolterrors.ErrDatabaseReadOnly
}

// RenameKey always returns ErrDatabaseReadOnly for snapshots.
func (s *SnapshotDB) RenameKey(BucketPath, []byte, []byte) error {
	return bbolterrors.ErrDatabaseReadOnly
}
