package remote

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/lunargon/bolt-tui/internal/store"
	"github.com/lunargon/bolt-tui/pkg/boltdebug"
	bbolt "go.etcd.io/bbolt"
	bbolterrors "go.etcd.io/bbolt/errors"
)

func openHostDB(t *testing.T) *bbolt.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "live.db")
	db, err := bbolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatalf("bbolt.Open: %v", err)
	}
	if err := db.Update(func(tx *bbolt.Tx) error {
		users, err := tx.CreateBucket([]byte("users"))
		if err != nil {
			return err
		}
		if err := users.Put([]byte("alice"), []byte("v1")); err != nil {
			return err
		}
		sub, err := users.CreateBucket([]byte("profiles"))
		if err != nil {
			return err
		}
		return sub.Put([]byte{0x00, 0xff}, []byte{0xca, 0xfe, 0xba, 0xbe})
	}); err != nil {
		_ = db.Close()
		t.Fatalf("seed: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	return db
}

func TestRemote_ReadOnlyServerAndLiveUpdates(t *testing.T) {
	host := openHostDB(t)
	srv, err := boltdebug.ListenTCP(context.Background(), host, "127.0.0.1:0", boltdebug.Options{AllowWrite: false})
	if err != nil {
		t.Fatalf("ListenTCP: %v", err)
	}
	defer srv.Close()

	// Asking for write mode against a read-only server must fail clearly.
	if _, err := Open(srv.Addr(), true); err == nil {
		t.Fatal("expected error requesting write mode on read-only server")
	}

	client, err := Open(srv.Addr(), false)
	if err != nil {
		t.Fatalf("Open read-only: %v", err)
	}
	defer client.Close()

	if client.Mode() != store.ModeRemote || !client.IsReadOnly() || !client.CanRefresh() {
		t.Fatalf("unexpected client metadata: mode=%v ro=%v refresh=%v", client.Mode(), client.IsReadOnly(), client.CanRefresh())
	}

	// Reads work live, including binary nested values.
	roots, err := client.GetRootBuckets()
	if err != nil || len(roots) != 1 || string(roots[0]) != "users" {
		t.Fatalf("GetRootBuckets = %q err=%v", roots, err)
	}
	binVal, err := client.GetValue(store.BucketPath{[]byte("users"), []byte("profiles")}, []byte{0x00, 0xff})
	if err != nil || !bytes.Equal(binVal, []byte{0xca, 0xfe, 0xba, 0xbe}) {
		t.Fatalf("binary GetValue = %x err=%v", binVal, err)
	}

	// Host mutation is visible immediately without copying or reopening.
	if err := host.Update(func(tx *bbolt.Tx) error {
		return tx.Bucket([]byte("users")).Put([]byte("bob"), []byte("v2"))
	}); err != nil {
		t.Fatalf("host.Update: %v", err)
	}
	gotBob, err := client.GetValue(store.BucketPath{[]byte("users")}, []byte("bob"))
	if err != nil || string(gotBob) != "v2" {
		t.Fatalf("expected live bob=v2, got %q err=%v", gotBob, err)
	}

	// Writes blocked on read-only client.
	if err := client.PutValue(store.BucketPath{[]byte("users")}, []byte("x"), []byte("y")); !errors.Is(err, bbolterrors.ErrDatabaseReadOnly) {
		t.Fatalf("expected ErrDatabaseReadOnly, got %v", err)
	}
}

func TestRemote_ReadWriteOverUnixSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping unix socket test on Windows")
	}
	host := openHostDB(t)
	shortDir, err := os.MkdirTemp("/tmp", "bd-rw-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer os.RemoveAll(shortDir)

	sockPath := filepath.Join(shortDir, "app.sock")
	srv, err := boltdebug.ListenUnix(context.Background(), host, sockPath, boltdebug.Options{AllowWrite: true})
	if err != nil {
		t.Fatalf("ListenUnix: %v", err)
	}
	defer srv.Close()

	// Even when the server allows writes, a read-only client stays read-only.
	roClient, err := Open(sockPath, false)
	if err != nil {
		t.Fatalf("Open roClient: %v", err)
	}
	defer roClient.Close()
	if err := roClient.CreateBucket(nil, []byte("nope")); !errors.Is(err, bbolterrors.ErrDatabaseReadOnly) {
		t.Fatalf("expected ErrDatabaseReadOnly on roClient, got %v", err)
	}

	// Read-write client mutates live DB directly.
	rwClient, err := Open(sockPath, true)
	if err != nil {
		t.Fatalf("Open rwClient: %v", err)
	}
	defer rwClient.Close()

	if err := rwClient.CreateBucket(nil, []byte("events")); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}
	eventsPath := store.BucketPath{[]byte("events")}
	if err := rwClient.PutValue(eventsPath, []byte("e1"), []byte("payload")); err != nil {
		t.Fatalf("PutValue: %v", err)
	}
	if err := rwClient.RenameKey(eventsPath, []byte("e1"), []byte("e2")); err != nil {
		t.Fatalf("RenameKey: %v", err)
	}
	if err := rwClient.RenameBucket(nil, []byte("events"), []byte("events_v2")); err != nil {
		t.Fatalf("RenameBucket: %v", err)
	}

	// Host DB sees the exact live changes immediately.
	if err := host.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte("events_v2"))
		if b == nil {
			t.Fatal("expected events_v2 bucket in host db")
		}
		if got := string(b.Get([]byte("e2"))); got != "payload" {
			t.Fatalf("host got e2=%q, want payload", got)
		}
		return nil
	}); err != nil {
		t.Fatalf("host.View: %v", err)
	}

	// Delete key and bucket via remote client.
	if err := rwClient.DeleteValue(store.BucketPath{[]byte("events_v2")}, []byte("e2")); err != nil {
		t.Fatalf("DeleteValue: %v", err)
	}
	if err := rwClient.DeleteBucket(store.BucketPath{[]byte("events_v2")}); err != nil {
		t.Fatalf("DeleteBucket: %v", err)
	}
}
