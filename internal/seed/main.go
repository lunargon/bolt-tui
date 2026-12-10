// Command seed generates a sample my.db BoltDB file with nested buckets,
// multiline JSON, empty values, and binary keys/values for manual TUI testing.
package main

import (
	"encoding/binary"
	"log"

	bolt "go.etcd.io/bbolt"
)

func seed(db *bolt.DB) error {
	return db.Update(func(tx *bolt.Tx) error {
		users, err := tx.CreateBucketIfNotExists([]byte("users"))
		if err != nil {
			return err
		}
		if err := users.Put([]byte("usr_001"), []byte("{\n  \"name\": \"Alice\",\n  \"role\": \"admin\"\n}")); err != nil {
			return err
		}
		if err := users.Put([]byte("usr_002"), []byte("")); err != nil {
			return err
		}

		profiles, err := users.CreateBucketIfNotExists([]byte("profiles"))
		if err != nil {
			return err
		}
		if err := profiles.Put([]byte("usr_001"), []byte("bio: Go developer")); err != nil {
			return err
		}

		archive, err := profiles.CreateBucketIfNotExists([]byte("2026"))
		if err != nil {
			return err
		}
		if err := archive.Put([]byte("snapshot"), []byte("archived-v1")); err != nil {
			return err
		}

		binaryBucket, err := tx.CreateBucketIfNotExists([]byte("binary_events"))
		if err != nil {
			return err
		}
		var idBuf [8]byte
		binary.BigEndian.PutUint64(idBuf[:], 42)
		if err := binaryBucket.Put(idBuf[:], []byte{0x00, 0x01, 0xfe, 0xff, 0x80}); err != nil {
			return err
		}

		return nil
	})
}

func main() {
	db, err := bolt.Open("my.db", 0600, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if err := seed(db); err != nil {
		log.Fatal(err)
	}
}
