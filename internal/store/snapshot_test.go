package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	bbolt "go.etcd.io/bbolt"
	bbolterrors "go.etcd.io/bbolt/errors"
)

func seedSnapshotSource(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "live.db")
	raw, err := bbolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatalf("bbolt.Open: %v", err)
	}
	if err := raw.Update(func(tx *bbolt.Tx) error {
		b, err := tx.CreateBucket([]byte("users"))
		if err != nil {
			return err
		}
		return b.Put([]byte("alice"), []byte("v1"))
	}); err != nil {
		_ = raw.Close()
		t.Fatalf("seed: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("raw.Close: %v", err)
	}
	return path
}

func TestOpenSnapshot_ReadOnlyAndCleanup(t *testing.T) {
	path := seedSnapshotSource(t)

	snap, err := OpenSnapshot(path)
	if err != nil {
		t.Fatalf("OpenSnapshot: %v", err)
	}
	tempDir := snap.tempDir
	if tempDir == "" {
		t.Fatal("expected non-empty snapshot tempDir")
	}

	if snap.Mode() != ModeSnapshot || !snap.IsReadOnly() || !snap.CanRefresh() {
		t.Fatalf("unexpected snapshot metadata: mode=%v ro=%v refresh=%v", snap.Mode(), snap.IsReadOnly(), snap.CanRefresh())
	}
	if snap.DisplayPath() != path {
		t.Fatalf("DisplayPath=%q, want %q", snap.DisplayPath(), path)
	}

	val, err := snap.GetValue(BucketPath{[]byte("users")}, []byte("alice"))
	if err != nil || string(val) != "v1" {
		t.Fatalf("GetValue=%q err=%v, want v1", val, err)
	}

	checks := []struct {
		name string
		err  error
	}{
		{"CreateBucket", snap.CreateBucket(nil, []byte("b2"))},
		{"DeleteBucket", snap.DeleteBucket(BucketPath{[]byte("users")})},
		{"RenameBucket", snap.RenameBucket(nil, []byte("users"), []byte("u2"))},
		{"PutValue", snap.PutValue(BucketPath{[]byte("users")}, []byte("k"), []byte("v"))},
		{"DeleteValue", snap.DeleteValue(BucketPath{[]byte("users")}, []byte("alice"))},
		{"RenameKey", snap.RenameKey(BucketPath{[]byte("users")}, []byte("alice"), []byte("bob"))},
	}
	for _, tc := range checks {
		if !errors.Is(tc.err, bbolterrors.ErrDatabaseReadOnly) {
			t.Errorf("%s expected ErrDatabaseReadOnly, got %v", tc.name, tc.err)
		}
	}

	if err := snap.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
		t.Fatalf("expected tempDir %q to be removed on Close, stat err=%v", tempDir, err)
	}
}

func TestOpen_AutoSnapshotFallbackAndRefreshWhileLocked(t *testing.T) {
	path := seedSnapshotSource(t)

	// Hold an exclusive write lock like a running Go service.
	writer, err := bbolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatalf("writer bbolt.Open: %v", err)
	}
	defer writer.Close()

	// Read-only with AutoSnapshot falls back cleanly to a CoW snapshot.
	backend, err := Open(path, OpenOptions{ReadOnly: true, AutoSnapshot: true})
	if err != nil {
		t.Fatalf("Open(ReadOnly, AutoSnapshot) failed on locked db: %v", err)
	}
	defer backend.Close()

	if backend.Mode() != ModeSnapshot || !backend.IsReadOnly() {
		t.Fatalf("expected ModeSnapshot read-only, got mode=%v ro=%v", backend.Mode(), backend.IsReadOnly())
	}
	snap, ok := backend.(*SnapshotDB)
	if !ok || !snap.AutoFallback() {
		t.Fatalf("expected *SnapshotDB with AutoFallback=true, got %T", backend)
	}

	// Commit a new key while the live writer still holds LOCK_EX.
	if err := writer.Update(func(tx *bbolt.Tx) error {
		return tx.Bucket([]byte("users")).Put([]byte("live_key"), []byte("live_val"))
	}); err != nil {
		t.Fatalf("writer.Update: %v", err)
	}

	// Before refresh, snapshot must still reflect the old point in time.
	if _, err := backend.GetValue(BucketPath{[]byte("users")}, []byte("live_key")); err == nil {
		t.Fatal("expected live_key not to appear before Refresh")
	}

	// After Refresh, the newly committed write becomes visible.
	if err := backend.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	got, err := backend.GetValue(BucketPath{[]byte("users")}, []byte("live_key"))
	if err != nil || string(got) != "live_val" {
		t.Fatalf("after Refresh: got=%q err=%v, want live_val", got, err)
	}

	// Write mode on a locked DB must NOT fall back to snapshot.
	if _, err := Open(path, OpenOptions{ReadOnly: false, AutoSnapshot: true}); !errors.Is(err, bbolterrors.ErrTimeout) {
		t.Fatalf("expected ErrTimeout in write mode on locked db, got %v", err)
	}

	// Read-only with AutoSnapshot disabled must return ErrTimeout.
	if _, err := Open(path, OpenOptions{ReadOnly: true, AutoSnapshot: false}); !errors.Is(err, bbolterrors.ErrTimeout) {
		t.Fatalf("expected ErrTimeout when AutoSnapshot=false on locked db, got %v", err)
	}

	// Snapshot combined with write mode must be rejected.
	if _, err := Open(path, OpenOptions{ReadOnly: false, Snapshot: true}); err == nil {
		t.Fatal("expected error combining Snapshot with ReadOnly=false")
	}
}

func TestWrap_DoesNotCloseCallerDB(t *testing.T) {
	path := seedSnapshotSource(t)
	raw, err := bbolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatalf("bbolt.Open: %v", err)
	}
	defer raw.Close()

	wrapped := Wrap(raw, true)
	if err := wrapped.Close(); err != nil {
		t.Fatalf("wrapped.Close: %v", err)
	}

	// Caller's *bbolt.DB must still be open and usable.
	if err := raw.View(func(tx *bbolt.Tx) error {
		if tx.Bucket([]byte("users")) == nil {
			t.Fatal("expected users bucket")
		}
		return nil
	}); err != nil {
		t.Fatalf("raw.View after wrapped.Close failed: %v", err)
	}
}
