package store

import (
	"os"
	"path/filepath"
	"testing"

	bbolt "go.etcd.io/bbolt"
)

func createTestBboltFile(t *testing.T, path string) {
	t.Helper()
	db, err := bbolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatalf("failed to create bbolt db %s: %v", path, err)
	}
	if err := db.Update(func(tx *bbolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists([]byte("test"))
		if err != nil {
			return err
		}
		return b.Put([]byte("k"), []byte("v"))
	}); err != nil {
		_ = db.Close()
		t.Fatalf("failed to seed bbolt db %s: %v", path, err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("failed to close bbolt db %s: %v", path, err)
	}
}

func TestValidateFile(t *testing.T) {
	dir := t.TempDir()

	// Valid bbolt databases with different extensions / no extension.
	for _, name := range []string{"my.db", "db", "data.bbolt"} {
		p := filepath.Join(dir, name)
		createTestBboltFile(t, p)
		if err := ValidateFile(p); err != nil {
			t.Errorf("ValidateFile(%q) unexpected error: %v", name, err)
		}
	}

	// Non-existent path.
	if err := ValidateFile(filepath.Join(dir, "missing.db")); err == nil {
		t.Error("ValidateFile(missing) expected error, got nil")
	}

	// Directory.
	if err := ValidateFile(dir); err == nil {
		t.Error("ValidateFile(dir) expected error, got nil")
	}

	// 0-byte empty file must fail and remain 0 bytes.
	emptyPath := filepath.Join(dir, "empty.db")
	if err := os.WriteFile(emptyPath, nil, 0600); err != nil {
		t.Fatalf("WriteFile empty: %v", err)
	}
	if err := ValidateFile(emptyPath); err == nil {
		t.Error("ValidateFile(empty.db) expected error, got nil")
	}
	info, err := os.Stat(emptyPath)
	if err != nil {
		t.Fatalf("Stat empty.db: %v", err)
	}
	if info.Size() != 0 {
		t.Errorf("empty.db size changed to %d; expected 0", info.Size())
	}

	// Small text file.
	txtPath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(txtPath, []byte("hello world"), 0600); err != nil {
		t.Fatalf("WriteFile txt: %v", err)
	}
	if err := ValidateFile(txtPath); err == nil {
		t.Error("ValidateFile(notes.txt) expected error, got nil")
	}

	// Fake binary / SQLite header (8192 bytes without bbolt magic).
	sqlitePath := filepath.Join(dir, "sqlite.db")
	fake := make([]byte, 8192)
	copy(fake, "SQLite format 3\x00")
	if err := os.WriteFile(sqlitePath, fake, 0600); err != nil {
		t.Fatalf("WriteFile sqlite: %v", err)
	}
	if err := ValidateFile(sqlitePath); err == nil {
		t.Error("ValidateFile(sqlite.db) expected error, got nil")
	}
}
