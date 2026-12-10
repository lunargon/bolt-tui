package bolt

import (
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

// DB represents a BoltDB database wrapper
type DB struct {
	Path string
	db   *bolt.DB
}

// Open opens the BoltDB database
func (b *DB) Open() error {
	db, err := bolt.Open(b.Path, 0600, &bolt.Options{Timeout: 1 * time.Second})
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

// Close closes the BoltDB database
func (b *DB) Close() error {
	if b.db != nil {
		return b.db.Close()
	}
	return nil
}

// GetBuckets returns all buckets in the database
func (b *DB) GetBuckets() ([]string, error) {
	var buckets []string
	err := b.db.View(func(tx *bolt.Tx) error {
		return tx.ForEach(func(name []byte, _ *bolt.Bucket) error {
			buckets = append(buckets, string(name))
			return nil
		})
	})
	return buckets, err
}

// GetKeysInBucket returns all keys in a bucket
func (b *DB) GetKeysInBucket(bucketName string) ([]string, error) {
	var keys []string
	err := b.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketName))
		if bucket == nil {
			return fmt.Errorf("bucket %s not found", bucketName)
		}
		return bucket.ForEach(func(k, _ []byte) error {
			keys = append(keys, string(k))
			return nil
		})
	})
	return keys, err
}

// GetValue returns the value for a key in a bucket
func (b *DB) GetValue(bucketName, key string) ([]byte, error) {
	var value []byte
	err := b.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketName))
		if bucket == nil {
			return fmt.Errorf("bucket %s not found", bucketName)
		}
		value = bucket.Get([]byte(key))
		return nil
	})
	return value, err
}

// CreateBucket creates a new bucket
func (b *DB) CreateBucket(bucketName string) error {
	return b.db.Update(func(tx *bolt.Tx) error {
		_, err := tx.CreateBucketIfNotExists([]byte(bucketName))
		return err
	})
}

// DeleteBucket deletes a bucket
func (b *DB) DeleteBucket(bucketName string) error {
	return b.db.Update(func(tx *bolt.Tx) error {
		return tx.DeleteBucket([]byte(bucketName))
	})
}

// PutValue puts a value for a key in a bucket
func (b *DB) PutValue(bucketName, key string, value []byte) error {
	return b.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketName))
		if bucket == nil {
			return fmt.Errorf("bucket %s not found", bucketName)
		}
		return bucket.Put([]byte(key), value)
	})
}

// DeleteValue deletes a key from a bucket
func (b *DB) DeleteValue(bucketName, key string) error {
	return b.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketName))
		if bucket == nil {
			return fmt.Errorf("bucket %s not found", bucketName)
		}
		return bucket.Delete([]byte(key))
	})
}

// RenameBucket renames a bucket by creating a new bucket with the new name,
// copying all key-value pairs, then deleting the old bucket
func (b *DB) RenameBucket(oldName, newName string) error {
	if oldName == newName {
		return nil // No change needed
	}

	if newName == "" {
		return fmt.Errorf("new bucket name cannot be empty")
	}

	return b.db.Update(func(tx *bolt.Tx) error {
		// Get the old bucket
		oldBucket := tx.Bucket([]byte(oldName))
		if oldBucket == nil {
			return fmt.Errorf("bucket %s not found", oldName)
		}

		// Check if new bucket already exists
		if tx.Bucket([]byte(newName)) != nil {
			return fmt.Errorf("bucket %s already exists", newName)
		}

		// Create the new bucket
		newBucket, err := tx.CreateBucketIfNotExists([]byte(newName))
		if err != nil {
			return err
		}

		// Copy all key-value pairs from old bucket to new bucket
		err = oldBucket.ForEach(func(k, v []byte) error {
			return newBucket.Put(k, v)
		})
		if err != nil {
			return err
		}

		// Delete the old bucket
		return tx.DeleteBucket([]byte(oldName))
	})
}

// RenameKey renames a key within a bucket by copying the value to the new key
// and deleting the old key
func (b *DB) RenameKey(bucketName, oldKey, newKey string) error {
	if oldKey == newKey {
		return nil // No change needed
	}

	if newKey == "" {
		return fmt.Errorf("new key name cannot be empty")
	}

	return b.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketName))
		if bucket == nil {
			return fmt.Errorf("bucket %s not found", bucketName)
		}

		// Get the value of the old key
		value := bucket.Get([]byte(oldKey))
		if value == nil {
			return fmt.Errorf("key %s not found in bucket %s", oldKey, bucketName)
		}

		// Check if new key already exists
		if bucket.Get([]byte(newKey)) != nil {
			return fmt.Errorf("key %s already exists in bucket %s", newKey, bucketName)
		}

		// Put the value with the new key
		err := bucket.Put([]byte(newKey), value)
		if err != nil {
			return err
		}

		// Delete the old key
		return bucket.Delete([]byte(oldKey))
	})
}
