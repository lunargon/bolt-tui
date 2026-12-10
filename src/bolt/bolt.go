package bolt

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	bolt "go.etcd.io/bbolt"
	bbolterrors "go.etcd.io/bbolt/errors"
)

const boltMagic uint32 = 0xED0CDAED

var candidatePageSizes = []int64{4096, 8192, 16384, 32768, 65536}

// BucketPath identifies a bucket from the database root.
// A zero-length path represents the root level; len >= 1 addresses a root or nested bucket.
type BucketPath [][]byte

// Clone returns a deep copy of the BucketPath with every segment cloned.
func (p BucketPath) Clone() BucketPath {
	if len(p) == 0 {
		return nil
	}
	out := make(BucketPath, len(p))
	for i, seg := range p {
		out[i] = bytes.Clone(seg)
	}
	return out
}

// Entry represents either a sub-bucket or a key-value pair inside a bucket.
// Key and Value are safely cloned and remain valid after the read transaction closes.
type Entry struct {
	Key      []byte
	Value    []byte
	IsBucket bool
}

// PageResult holds a paginated slice of entries from a bucket.
type PageResult struct {
	Entries    []Entry
	NextCursor []byte
	HasMore    bool
}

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

// DB represents a BoltDB/bbolt database wrapper.
type DB struct {
	Path     string
	ReadOnly bool
	db       *bolt.DB
}

// Open opens the BoltDB database with configured options.
func (b *DB) Open() error {
	db, err := bolt.Open(b.Path, 0600, &bolt.Options{
		Timeout:  1 * time.Second,
		ReadOnly: b.ReadOnly,
	})
	if err != nil {
		name := filepath.Base(b.Path)
		switch {
		case errors.Is(err, bbolterrors.ErrTimeout):
			return fmt.Errorf("database %s is locked by another process: %w", name, err)
		case errors.Is(err, bbolterrors.ErrInvalid):
			return fmt.Errorf("file %s is not a valid bbolt database: %w", name, err)
		case errors.Is(err, bbolterrors.ErrChecksum):
			return fmt.Errorf("database %s failed meta page checksum validation: %w", name, err)
		case errors.Is(err, bbolterrors.ErrVersionMismatch):
			return fmt.Errorf("database %s version mismatch: %w", name, err)
		default:
			return fmt.Errorf("could not open db: %w", err)
		}
	}
	b.db = db
	return nil
}

// IsReadOnly reports whether the database was opened in read-only mode.
func (b *DB) IsReadOnly() bool {
	return b.ReadOnly
}

// Close closes the BoltDB database.
func (b *DB) Close() error {
	if b.db != nil {
		return b.db.Close()
	}
	return nil
}

func resolveBucket(tx *bolt.Tx, path BucketPath) (*bolt.Bucket, error) {
	if len(path) == 0 {
		return nil, bbolterrors.ErrBucketNameRequired
	}
	curr := tx.Bucket(path[0])
	if curr == nil {
		return nil, fmt.Errorf("%w: %q", bbolterrors.ErrBucketNotFound, path[0])
	}
	for _, seg := range path[1:] {
		curr = curr.Bucket(seg)
		if curr == nil {
			return nil, fmt.Errorf("%w: %q", bbolterrors.ErrBucketNotFound, seg)
		}
	}
	return curr, nil
}

// GetRootBuckets returns cloned names of all root buckets in the database.
func (b *DB) GetRootBuckets() ([][]byte, error) {
	var buckets [][]byte
	err := b.db.View(func(tx *bolt.Tx) error {
		return tx.ForEach(func(name []byte, _ *bolt.Bucket) error {
			buckets = append(buckets, bytes.Clone(name))
			return nil
		})
	})
	return buckets, err
}

// ListEntriesPage returns a single page of sub-buckets and key-value entries
// inside the bucket at path, starting at or after startKey, in a single transaction.
func (b *DB) ListEntriesPage(path BucketPath, startKey []byte, limit int) (*PageResult, error) {
	if limit <= 0 {
		limit = 100
	}

	result := &PageResult{}
	err := b.db.View(func(tx *bolt.Tx) error {
		bucket, err := resolveBucket(tx, path)
		if err != nil {
			return err
		}

		c := bucket.Cursor()
		var k, v []byte
		if len(startKey) == 0 {
			k, v = c.First()
		} else {
			k, v = c.Seek(startKey)
		}

		for k != nil && len(result.Entries) < limit {
			isBucket := v == nil && bucket.Bucket(k) != nil
			keyCopy := bytes.Clone(k)
			var valCopy []byte
			if !isBucket {
				if v == nil {
					valCopy = []byte{}
				} else {
					valCopy = bytes.Clone(v)
				}
			}

			result.Entries = append(result.Entries, Entry{
				Key:      keyCopy,
				Value:    valCopy,
				IsBucket: isBucket,
			})

			k, v = c.Next()
		}

		if k != nil {
			result.HasMore = true
			result.NextCursor = bytes.Clone(k)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GetValue returns a safely cloned value for a key in the bucket at path.
func (b *DB) GetValue(path BucketPath, key []byte) ([]byte, error) {
	var value []byte
	err := b.db.View(func(tx *bolt.Tx) error {
		bucket, err := resolveBucket(tx, path)
		if err != nil {
			return err
		}
		if bucket.Bucket(key) != nil {
			return bbolterrors.ErrIncompatibleValue
		}

		k, v := bucket.Cursor().Seek(key)
		if !bytes.Equal(k, key) {
			return fmt.Errorf("key %q not found", key)
		}
		if v == nil {
			value = []byte{}
		} else {
			value = bytes.Clone(v)
		}
		return nil
	})
	return value, err
}

// CreateBucket creates a new root bucket (when parentPath is empty) or nested sub-bucket.
func (b *DB) CreateBucket(parentPath BucketPath, name []byte) error {
	if b.ReadOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}
	if len(name) == 0 {
		return bbolterrors.ErrBucketNameRequired
	}

	return b.db.Update(func(tx *bolt.Tx) error {
		if len(parentPath) == 0 {
			_, err := tx.CreateBucket(name)
			return err
		}
		parent, err := resolveBucket(tx, parentPath)
		if err != nil {
			return err
		}
		_, err = parent.CreateBucket(name)
		return err
	})
}

// DeleteBucket deletes a root or nested bucket identified by path.
func (b *DB) DeleteBucket(path BucketPath) error {
	if b.ReadOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}
	if len(path) == 0 {
		return bbolterrors.ErrBucketNameRequired
	}

	return b.db.Update(func(tx *bolt.Tx) error {
		if len(path) == 1 {
			return tx.DeleteBucket(path[0])
		}
		parent, err := resolveBucket(tx, path[:len(path)-1])
		if err != nil {
			return err
		}
		return parent.DeleteBucket(path[len(path)-1])
	})
}

// PutValue inserts or updates a key-value pair in the bucket at path.
func (b *DB) PutValue(path BucketPath, key, value []byte) error {
	if b.ReadOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}
	if len(key) == 0 {
		return bbolterrors.ErrKeyRequired
	}

	return b.db.Update(func(tx *bolt.Tx) error {
		bucket, err := resolveBucket(tx, path)
		if err != nil {
			return err
		}
		if bucket.Bucket(key) != nil {
			return bbolterrors.ErrIncompatibleValue
		}
		if value == nil {
			value = []byte{}
		}
		return bucket.Put(key, value)
	})
}

// DeleteValue deletes a key from the bucket at path.
func (b *DB) DeleteValue(path BucketPath, key []byte) error {
	if b.ReadOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}

	return b.db.Update(func(tx *bolt.Tx) error {
		bucket, err := resolveBucket(tx, path)
		if err != nil {
			return err
		}
		if bucket.Bucket(key) != nil {
			return bbolterrors.ErrIncompatibleValue
		}
		return bucket.Delete(key)
	})
}

// RenameBucket renames a root or nested bucket recursively, preserving all keys,
// nested sub-buckets, and bucket sequences.
func (b *DB) RenameBucket(parentPath BucketPath, oldName, newName []byte) error {
	if b.ReadOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}
	if bytes.Equal(oldName, newName) {
		return nil
	}
	if len(newName) == 0 {
		return bbolterrors.ErrBucketNameRequired
	}

	return b.db.Update(func(tx *bolt.Tx) error {
		var oldBucket *bolt.Bucket
		var newBucket *bolt.Bucket

		if len(parentPath) == 0 {
			oldBucket = tx.Bucket(oldName)
			if oldBucket == nil {
				return fmt.Errorf("%w: %q", bbolterrors.ErrBucketNotFound, oldName)
			}
			if tx.Bucket(newName) != nil {
				return fmt.Errorf("%w: %q", bbolterrors.ErrBucketExists, newName)
			}
			var err error
			newBucket, err = tx.CreateBucket(newName)
			if err != nil {
				return err
			}
		} else {
			parent, err := resolveBucket(tx, parentPath)
			if err != nil {
				return err
			}
			oldBucket = parent.Bucket(oldName)
			if oldBucket == nil {
				return fmt.Errorf("%w: %q", bbolterrors.ErrBucketNotFound, oldName)
			}
			if k, _ := parent.Cursor().Seek(newName); bytes.Equal(k, newName) {
				return fmt.Errorf("%w: %q", bbolterrors.ErrBucketExists, newName)
			}
			newBucket, err = parent.CreateBucket(newName)
			if err != nil {
				return err
			}
		}

		if err := newBucket.SetSequence(oldBucket.Sequence()); err != nil {
			return err
		}
		if err := copyBucketRecursive(oldBucket, newBucket); err != nil {
			return err
		}

		if len(parentPath) == 0 {
			return tx.DeleteBucket(oldName)
		}
		parent, err := resolveBucket(tx, parentPath)
		if err != nil {
			return err
		}
		return parent.DeleteBucket(oldName)
	})
}

func copyBucketRecursive(src, dst *bolt.Bucket) error {
	c := src.Cursor()
	for k, v := c.First(); k != nil; k, v = c.Next() {
		if subSrc := src.Bucket(k); subSrc != nil {
			subDst, err := dst.CreateBucket(k)
			if err != nil {
				return err
			}
			if err := subDst.SetSequence(subSrc.Sequence()); err != nil {
				return err
			}
			if err := copyBucketRecursive(subSrc, subDst); err != nil {
				return err
			}
		} else {
			if err := dst.Put(k, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// RenameKey renames a key within the bucket at path by cloning its value,
// inserting under newKey, and deleting oldKey.
func (b *DB) RenameKey(path BucketPath, oldKey, newKey []byte) error {
	if b.ReadOnly {
		return bbolterrors.ErrDatabaseReadOnly
	}
	if bytes.Equal(oldKey, newKey) {
		return nil
	}
	if len(newKey) == 0 {
		return bbolterrors.ErrKeyRequired
	}

	return b.db.Update(func(tx *bolt.Tx) error {
		bucket, err := resolveBucket(tx, path)
		if err != nil {
			return err
		}
		if bucket.Bucket(oldKey) != nil {
			return bbolterrors.ErrIncompatibleValue
		}

		k, v := bucket.Cursor().Seek(oldKey)
		if !bytes.Equal(k, oldKey) {
			return fmt.Errorf("key %q not found", oldKey)
		}
		if nk, _ := bucket.Cursor().Seek(newKey); bytes.Equal(nk, newKey) {
			return fmt.Errorf("key %q already exists", newKey)
		}

		valCopy := bytes.Clone(v)
		if valCopy == nil {
			valCopy = []byte{}
		}
		if err := bucket.Put(newKey, valCopy); err != nil {
			return err
		}
		return bucket.Delete(oldKey)
	})
}
