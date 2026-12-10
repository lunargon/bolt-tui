// Command seed generates a sample my.db BoltDB file with nested buckets,
// JSON, gzip-compressed JSON, protobuf wire data, 8-byte uint64/timestamps,
// empty values, and binary keys/values for manual TUI testing.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"log"
	"time"

	bolt "go.etcd.io/bbolt"
)

func seed(db *bolt.DB) error {
	return db.Update(func(tx *bolt.Tx) error {
		users, err := tx.CreateBucketIfNotExists([]byte("users"))
		if err != nil {
			return err
		}
		if err := users.Put([]byte("usr_001"), []byte(`{"name":"Alice","role":"admin","skills":["go","bbolt"]}`)); err != nil {
			return err
		}
		if err := users.Put([]byte("usr_002"), []byte("Okao")); err != nil {
			return err
		}
		if err := users.Put([]byte("usr_empty"), []byte("")); err != nil {
			return err
		}

		// Gzipped JSON payload.
		var gz bytes.Buffer
		zw := gzip.NewWriter(&gz)
		_, _ = zw.Write([]byte(`{"compressed":true,"service":"bolt-tui","count":42}`))
		_ = zw.Close()
		if err := users.Put([]byte("usr_gzip_json"), gz.Bytes()); err != nil {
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

		events, err := tx.CreateBucketIfNotExists([]byte("binary_events"))
		if err != nil {
			return err
		}
		var idBuf [8]byte
		binary.BigEndian.PutUint64(idBuf[:], 42)
		var tsBuf [8]byte
		binary.BigEndian.PutUint64(tsBuf[:], uint64(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC).Unix()))
		if err := events.Put(idBuf[:], tsBuf[:]); err != nil {
			return err
		}
		// Protobuf wire sample: field #1 varint(42), field #2 string("bolt-tui")
		if err := events.Put([]byte("proto_sample"), []byte{0x08, 0x2a, 0x12, 0x08, 'b', 'o', 'l', 't', '-', 't', 'u', 'i'}); err != nil {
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
