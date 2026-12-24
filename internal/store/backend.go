package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	bbolterrors "go.etcd.io/bbolt/errors"
)

// Mode identifies how a Backend accesses its BoltDB/bbolt database.
type Mode int

const (
	// ModeLocal opens a database file directly on disk.
	ModeLocal Mode = iota
	// ModeSnapshot opens a point-in-time read-only copy of a database file.
	ModeSnapshot
	// ModeRemote connects to a live pkg/boltdebug server over Unix socket or TCP.
	ModeRemote
)

// OpenOptions configures how Open connects to a database file.
type OpenOptions struct {
	ReadOnly     bool
	Snapshot     bool // Force a point-in-time CoW snapshot copy (always read-only).
	AutoSnapshot bool // Fall back to a CoW snapshot on ErrTimeout when ReadOnly is true.
}

// Backend abstracts local, snapshot, and live remote BoltDB access for the TUI.
type Backend interface {
	DisplayPath() string
	Mode() Mode
	IsReadOnly() bool
	CanRefresh() bool
	Refresh() error
	Close() error

	GetRootBuckets() ([][]byte, error)
	ListEntriesPage(path BucketPath, startKey []byte, limit int) (*PageResult, error)
	GetValue(path BucketPath, key []byte) ([]byte, error)
	CreateBucket(parentPath BucketPath, name []byte) error
	DeleteBucket(path BucketPath) error
	RenameBucket(parentPath BucketPath, oldName, newName []byte) error
	PutValue(path BucketPath, key, value []byte) error
	DeleteValue(path BucketPath, key []byte) error
	RenameKey(path BucketPath, oldKey, newKey []byte) error
}

// Open opens path according to opts, optionally taking or falling back to a CoW snapshot.
func Open(path string, opts OpenOptions) (Backend, error) {
	if opts.Snapshot {
		if !opts.ReadOnly {
			return nil, errors.New("snapshot mode is read-only and cannot be combined with write mode")
		}
		return OpenSnapshot(path)
	}

	timeout := 1 * time.Second
	if opts.ReadOnly && opts.AutoSnapshot {
		// Short timeout so live-lock fallback to a CoW snapshot feels immediate.
		timeout = 500 * time.Millisecond
	}

	db := &DB{
		Path:     path,
		ReadOnly: opts.ReadOnly,
		Timeout:  timeout,
	}
	err := db.Open()
	if err == nil {
		return db, nil
	}

	if errors.Is(err, bbolterrors.ErrTimeout) {
		if opts.ReadOnly && opts.AutoSnapshot {
			snap, snapErr := OpenSnapshot(path)
			if snapErr != nil {
				return nil, fmt.Errorf("database %s is locked and snapshot fallback failed: %w", filepath.Base(path), snapErr)
			}
			snap.autoFallback = true
			return snap, nil
		}
		if !opts.ReadOnly {
			return nil, fmt.Errorf("database %s is locked by another process (omit --write for read-only snapshot mode, or use --connect): %w", filepath.Base(path), err)
		}
	}

	return nil, err
}
