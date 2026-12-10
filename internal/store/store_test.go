package store

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	bbolt "go.etcd.io/bbolt"
	bbolterrors "go.etcd.io/bbolt/errors"
)

func openTempDB(t *testing.T, readOnly bool) (*DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	raw, err := bbolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatalf("bbolt.Open: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("raw.Close: %v", err)
	}

	db := &DB{Path: path, ReadOnly: readOnly}
	if err := db.Open(); err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	return db, path
}

func TestMemorySafety_ClonedSlices(t *testing.T) {
	db, _ := openTempDB(t, false)

	root := BucketPath{[]byte("items")}
	if err := db.CreateBucket(nil, []byte("items")); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}
	if err := db.PutValue(root, []byte("k1"), []byte("original-value")); err != nil {
		t.Fatalf("PutValue: %v", err)
	}

	val, err := db.GetValue(root, []byte("k1"))
	if err != nil {
		t.Fatalf("GetValue: %v", err)
	}
	// Mutate returned slice; DB contents must remain unaffected.
	val[0] = 'X'

	val2, err := db.GetValue(root, []byte("k1"))
	if err != nil {
		t.Fatalf("GetValue 2: %v", err)
	}
	if string(val2) != "original-value" {
		t.Fatalf("expected 'original-value', got %q", val2)
	}

	page, err := db.ListEntriesPage(root, nil, 10)
	if err != nil {
		t.Fatalf("ListEntriesPage: %v", err)
	}
	page.Entries[0].Key[0] = 'Z'
	page.Entries[0].Value[0] = 'Y'

	page2, err := db.ListEntriesPage(root, nil, 10)
	if err != nil {
		t.Fatalf("ListEntriesPage 2: %v", err)
	}
	if string(page2.Entries[0].Key) != "k1" || string(page2.Entries[0].Value) != "original-value" {
		t.Fatalf("mutating entry corrupted stored data: key=%q val=%q", page2.Entries[0].Key, page2.Entries[0].Value)
	}
}

func TestCursorPagination(t *testing.T) {
	db, _ := openTempDB(t, false)
	root := BucketPath{[]byte("bulk")}
	if err := db.CreateBucket(nil, []byte("bulk")); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	// Add 248 keys + 2 sub-buckets = 250 entries total.
	if err := db.CreateBucket(root, []byte("b_sub1")); err != nil {
		t.Fatalf("CreateBucket sub1: %v", err)
	}
	if err := db.CreateBucket(root, []byte("z_sub2")); err != nil {
		t.Fatalf("CreateBucket sub2: %v", err)
	}
	for i := 0; i < 248; i++ {
		k := fmt.Sprintf("key-%03d", i)
		v := fmt.Sprintf("val-%03d", i)
		if err := db.PutValue(root, []byte(k), []byte(v)); err != nil {
			t.Fatalf("PutValue %s: %v", k, err)
		}
	}

	p1, err := db.ListEntriesPage(root, nil, 100)
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if len(p1.Entries) != 100 || !p1.HasMore || len(p1.NextCursor) == 0 {
		t.Fatalf("unexpected page 1: len=%d hasMore=%v cursor=%q", len(p1.Entries), p1.HasMore, p1.NextCursor)
	}

	p2, err := db.ListEntriesPage(root, p1.NextCursor, 100)
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if len(p2.Entries) != 100 || !p2.HasMore || len(p2.NextCursor) == 0 {
		t.Fatalf("unexpected page 2: len=%d hasMore=%v cursor=%q", len(p2.Entries), p2.HasMore, p2.NextCursor)
	}

	p3, err := db.ListEntriesPage(root, p2.NextCursor, 100)
	if err != nil {
		t.Fatalf("page 3: %v", err)
	}
	if len(p3.Entries) != 50 || p3.HasMore || p3.NextCursor != nil {
		t.Fatalf("unexpected page 3: len=%d hasMore=%v cursor=%v", len(p3.Entries), p3.HasMore, p3.NextCursor)
	}

	// Check ordering & sub-buckets flags across all 250 collected entries.
	all := append(append(p1.Entries, p2.Entries...), p3.Entries...)
	if len(all) != 250 {
		t.Fatalf("total entries=%d, want 250", len(all))
	}
	subCount := 0
	for i, e := range all {
		if i > 0 && bytes.Compare(all[i-1].Key, e.Key) >= 0 {
			t.Fatalf("entries out of order at %d: %q >= %q", i, all[i-1].Key, e.Key)
		}
		if e.IsBucket {
			subCount++
			if e.Value != nil {
				t.Fatalf("sub-bucket %q should have nil Value", e.Key)
			}
		} else if e.Value == nil {
			t.Fatalf("regular key %q should have non-nil Value", e.Key)
		}
	}
	if subCount != 2 {
		t.Fatalf("subCount=%d, want 2", subCount)
	}
}

func TestNestedBuckets_RecursiveRenameAndDelete(t *testing.T) {
	db, _ := openTempDB(t, false)

	// Build root -> l1 -> l2 with keys, empty value, and non-zero sequences.
	if err := db.CreateBucket(nil, []byte("root")); err != nil {
		t.Fatalf("CreateBucket root: %v", err)
	}
	l1Path := BucketPath{[]byte("root"), []byte("l1")}
	l2Path := BucketPath{[]byte("root"), []byte("l1"), []byte("l2")}
	if err := db.CreateBucket(BucketPath{[]byte("root")}, []byte("l1")); err != nil {
		t.Fatalf("CreateBucket l1: %v", err)
	}
	if err := db.CreateBucket(l1Path, []byte("l2")); err != nil {
		t.Fatalf("CreateBucket l2: %v", err)
	}
	if err := db.PutValue(l1Path, []byte("empty"), []byte{}); err != nil {
		t.Fatalf("PutValue empty: %v", err)
	}
	if err := db.PutValue(l2Path, []byte("deep"), []byte("secret")); err != nil {
		t.Fatalf("PutValue deep: %v", err)
	}

	// Set custom sequence on l2 to verify sequence preservation across recursive rename.
	if err := db.db.Update(func(tx *bbolt.Tx) error {
		b, err := resolveBucket(tx, l2Path)
		if err != nil {
			return err
		}
		return b.SetSequence(77)
	}); err != nil {
		t.Fatalf("SetSequence: %v", err)
	}

	// Rename root bucket -> root_renamed.
	if err := db.RenameBucket(nil, []byte("root"), []byte("root_renamed")); err != nil {
		t.Fatalf("RenameBucket root: %v", err)
	}

	newL1 := BucketPath{[]byte("root_renamed"), []byte("l1")}
	newL2 := BucketPath{[]byte("root_renamed"), []byte("l1"), []byte("l2")}

	emptyVal, err := db.GetValue(newL1, []byte("empty"))
	if err != nil || len(emptyVal) != 0 {
		t.Fatalf("empty value after rename: val=%v err=%v", emptyVal, err)
	}
	deepVal, err := db.GetValue(newL2, []byte("deep"))
	if err != nil || string(deepVal) != "secret" {
		t.Fatalf("deep value after rename: val=%q err=%v", deepVal, err)
	}

	// Verify sequence preserved.
	var seq uint64
	if err := db.db.View(func(tx *bbolt.Tx) error {
		b, err := resolveBucket(tx, newL2)
		if err != nil {
			return err
		}
		seq = b.Sequence()
		return nil
	}); err != nil {
		t.Fatalf("read sequence: %v", err)
	}
	if seq != 77 {
		t.Fatalf("expected sequence 77 after recursive rename, got %d", seq)
	}

	// Rename nested sub-bucket l1 -> l1_renamed.
	if err := db.RenameBucket(BucketPath{[]byte("root_renamed")}, []byte("l1"), []byte("l1_renamed")); err != nil {
		t.Fatalf("RenameBucket nested: %v", err)
	}
	deepVal2, err := db.GetValue(BucketPath{[]byte("root_renamed"), []byte("l1_renamed"), []byte("l2")}, []byte("deep"))
	if err != nil || string(deepVal2) != "secret" {
		t.Fatalf("deep value after nested rename: val=%q err=%v", deepVal2, err)
	}

	// Delete nested sub-bucket l2.
	if err := db.DeleteBucket(BucketPath{[]byte("root_renamed"), []byte("l1_renamed"), []byte("l2")}); err != nil {
		t.Fatalf("DeleteBucket nested: %v", err)
	}
	if _, err := db.GetValue(BucketPath{[]byte("root_renamed"), []byte("l1_renamed"), []byte("l2")}, []byte("deep")); err == nil {
		t.Fatal("expected error reading deleted nested bucket")
	}
}

func TestReadOnlyMode_ConcurrentAndWriteBlocked(t *testing.T) {
	rwDB, path := openTempDB(t, false)
	if err := rwDB.CreateBucket(nil, []byte("b1")); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}
	if err := rwDB.PutValue(BucketPath{[]byte("b1")}, []byte("k1"), []byte("v1")); err != nil {
		t.Fatalf("PutValue: %v", err)
	}
	if err := rwDB.Close(); err != nil {
		t.Fatalf("Close rwDB: %v", err)
	}

	ro1 := &DB{Path: path, ReadOnly: true}
	if err := ro1.Open(); err != nil {
		t.Fatalf("ro1.Open: %v", err)
	}
	defer ro1.Close()

	ro2 := &DB{Path: path, ReadOnly: true}
	if err := ro2.Open(); err != nil {
		t.Fatalf("ro2.Open concurrent read-only failed: %v", err)
	}
	defer ro2.Close()

	val, err := ro2.GetValue(BucketPath{[]byte("b1")}, []byte("k1"))
	if err != nil || string(val) != "v1" {
		t.Fatalf("ro2.GetValue: val=%q err=%v", val, err)
	}

	// All 6 write operations must return ErrDatabaseReadOnly.
	checks := []struct {
		name string
		err  error
	}{
		{"CreateBucket", ro1.CreateBucket(nil, []byte("b2"))},
		{"DeleteBucket", ro1.DeleteBucket(BucketPath{[]byte("b1")})},
		{"RenameBucket", ro1.RenameBucket(nil, []byte("b1"), []byte("b2"))},
		{"PutValue", ro1.PutValue(BucketPath{[]byte("b1")}, []byte("k2"), []byte("v2"))},
		{"DeleteValue", ro1.DeleteValue(BucketPath{[]byte("b1")}, []byte("k1"))},
		{"RenameKey", ro1.RenameKey(BucketPath{[]byte("b1")}, []byte("k1"), []byte("k2"))},
	}
	for _, tc := range checks {
		if !errors.Is(tc.err, bbolterrors.ErrDatabaseReadOnly) {
			t.Errorf("%s expected ErrDatabaseReadOnly, got %v", tc.name, tc.err)
		}
	}
}

func TestBinaryKeysValuesAndBuckets(t *testing.T) {
	db, _ := openTempDB(t, false)

	binBucket := []byte{0x00, 0xff, 0xfe, 0x80, 0x01}
	binKey := []byte{0x00, 0x00, 0x00, 0x01, 0xff, 0xfe}
	binKey2 := []byte{0x00, 0x00, 0x00, 0x02, 0xab, 0xcd}
	binVal := []byte{0xde, 0xad, 0xbe, 0xef, 0x00, 0x80}

	if err := db.CreateBucket(nil, binBucket); err != nil {
		t.Fatalf("CreateBucket binary: %v", err)
	}
	path := BucketPath{binBucket}
	if err := db.PutValue(path, binKey, binVal); err != nil {
		t.Fatalf("PutValue binary: %v", err)
	}
	got, err := db.GetValue(path, binKey)
	if err != nil || !bytes.Equal(got, binVal) {
		t.Fatalf("GetValue binary: got=%x want=%x err=%v", got, binVal, err)
	}

	if err := db.RenameKey(path, binKey, binKey2); err != nil {
		t.Fatalf("RenameKey binary: %v", err)
	}
	got2, err := db.GetValue(path, binKey2)
	if err != nil || !bytes.Equal(got2, binVal) {
		t.Fatalf("GetValue renamed binary: got=%x want=%x err=%v", got2, binVal, err)
	}

	if err := db.DeleteValue(path, binKey2); err != nil {
		t.Fatalf("DeleteValue binary: %v", err)
	}
	if _, err := db.GetValue(path, binKey2); err == nil {
		t.Fatal("expected error reading deleted binary key")
	}
}
