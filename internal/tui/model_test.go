package tui

import (
	"bytes"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lunargon/bolt-tui/internal/store"
	bbolt "go.etcd.io/bbolt"
)

func TestEncodingHelpers_RoundTripAndBinaryFallback(t *testing.T) {
	if !isPrintableUTF8([]byte("hello-world_123"), false) {
		t.Error("expected ASCII string to be printable")
	}
	if !isPrintableUTF8([]byte("line1\nline2\tcol"), true) {
		t.Error("expected multiline string to be printable when allowNewlines=true")
	}
	if isPrintableUTF8([]byte("line1\nline2"), false) {
		t.Error("expected newline to be rejected when allowNewlines=false")
	}
	if isPrintableUTF8([]byte{0xff, 0xfe, 0x00}, true) {
		t.Error("expected invalid UTF-8 bytes to be non-printable")
	}
	if isPrintableUTF8([]byte("hello\x1b[31m"), true) {
		t.Error("expected ANSI escape control byte to be non-printable")
	}

	// Binary value in DisplayString automatically falls back to Hex.
	bin := []byte{0x00, 0xff, 0x1b, 0x41}
	text, usedMode, autoHex := encodeForEditor(bin, DisplayString, true)
	if usedMode != DisplayHex || !autoHex || text != "00ff1b41" {
		t.Fatalf("unexpected autoHex encode: text=%q mode=%v autoHex=%v", text, usedMode, autoHex)
	}
	decoded, err := decodeFromEditor("0x"+text, usedMode)
	if err != nil || !bytes.Equal(decoded, bin) {
		t.Fatalf("hex roundtrip failed: decoded=%x err=%v", decoded, err)
	}

	// Base64 roundtrip.
	b64Text, usedB64, autoHex := encodeForEditor(bin, DisplayBase64, true)
	if usedB64 != DisplayBase64 || autoHex {
		t.Fatalf("unexpected base64 encode: mode=%v autoHex=%v", usedB64, autoHex)
	}
	decodedB64, err := decodeFromEditor(b64Text, usedB64)
	if err != nil || !bytes.Equal(decodedB64, bin) {
		t.Fatalf("base64 roundtrip failed: decoded=%x err=%v", decodedB64, err)
	}

	// Base58 roundtrip including empty slice.
	b58Text, usedB58, _ := encodeForEditor(bin, DisplayBase58, true)
	decodedB58, err := decodeFromEditor(b58Text, usedB58)
	if err != nil || !bytes.Equal(decodedB58, bin) {
		t.Fatalf("base58 roundtrip failed: decoded=%x err=%v", decodedB58, err)
	}
	emptyB58, err := decodeFromEditor("", DisplayBase58)
	if err != nil || len(emptyB58) != 0 {
		t.Fatalf("empty base58 decode failed: decoded=%v err=%v", emptyB58, err)
	}
}

func seedAppTestDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app_test.db")
	raw, err := bbolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatalf("bbolt.Open: %v", err)
	}
	if err := raw.Update(func(tx *bbolt.Tx) error {
		users, err := tx.CreateBucket([]byte("users"))
		if err != nil {
			return err
		}
		if err := users.Put([]byte("k_bin"), []byte{0x00, 0xfe, 0xff, 0x01}); err != nil {
			return err
		}
		if err := users.Put([]byte("k_text"), []byte("hello")); err != nil {
			return err
		}
		sub, err := users.CreateBucket([]byte("sub"))
		if err != nil {
			return err
		}
		if err := sub.Put([]byte("nested_k"), []byte("nested_v")); err != nil {
			return err
		}

		paged, err := tx.CreateBucket([]byte("paged"))
		if err != nil {
			return err
		}
		for i := 0; i < 120; i++ {
			k := []byte{byte('a' + i/26), byte('a' + i%26)}
			if err := paged.Put(k, []byte("v")); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		_ = raw.Close()
		t.Fatalf("seed update: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("raw.Close: %v", err)
	}
	return path
}

func drainCmd(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	msg := cmd()
	_, next := m.Update(msg)
	if next != nil {
		msg2 := next()
		_, _ = m.Update(msg2)
	}
}

func TestModel_DrillDownPaginationAndEditing(t *testing.T) {
	path := seedAppTestDB(t)
	m, err := NewWithOptions(path, Options{ReadOnly: false})
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	defer m.Close()

	// Init loads buckets -> users (activeTab 1, since "paged" sorts before "users").
	drainCmd(t, m, m.Init())
	if len(m.rootBuckets) != 2 {
		t.Fatalf("expected 2 root buckets, got %d", len(m.rootBuckets))
	}

	// Active tab 0 is "paged" (120 items -> HasMore == true).
	if string(m.currentPath[0]) != "paged" || len(m.entries) != 100 || !m.hasMore {
		t.Fatalf("unexpected initial paged state: path=%q len=%d hasMore=%v", formatBucketPath(m.currentPath), len(m.entries), m.hasMore)
	}

	// Next page via ']'.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	drainCmd(t, m, cmd)
	if len(m.entries) != 20 || m.hasMore || len(m.pageHistory) != 1 {
		t.Fatalf("unexpected page 2: len=%d hasMore=%v hist=%d", len(m.entries), m.hasMore, len(m.pageHistory))
	}

	// Prev page via '['.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}})
	drainCmd(t, m, cmd)
	if len(m.entries) != 100 || !m.hasMore || len(m.pageHistory) != 0 {
		t.Fatalf("unexpected back to page 1: len=%d hasMore=%v hist=%d", len(m.entries), m.hasMore, len(m.pageHistory))
	}

	// Switch to "users" tab via Tab.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	drainCmd(t, m, cmd)
	if string(m.currentPath[0]) != "users" || len(m.entries) != 3 {
		t.Fatalf("expected users bucket with 3 entries, got path=%q len=%d", formatBucketPath(m.currentPath), len(m.entries))
	}

	// Entries in "users" sort as: k_bin (0), k_text (1), sub (2).
	// Move cursor down twice to select "sub" and press Enter to drill down.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	if len(m.currentPath) != 2 || string(m.currentPath[1]) != "sub" {
		t.Fatalf("expected drilled down into users/sub, got %q", formatBucketPath(m.currentPath))
	}
	if len(m.entries) != 1 || string(m.entries[0].Key) != "nested_k" {
		t.Fatalf("expected nested_k inside users/sub, got %+v", m.entries)
	}

	// Pop back to "users" via Backspace.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	drainCmd(t, m, cmd)
	if len(m.currentPath) != 1 || string(m.currentPath[0]) != "users" {
		t.Fatalf("expected back at users, got %q", formatBucketPath(m.currentPath))
	}

	// Select binary key k_bin (row 0) -> Enter opens multiline editor in auto-Hex mode.
	m.table.SetCursor(0)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		_ = cmd()
	}
	if m.state != stateEditValue || m.editEncoding != DisplayHex || !m.editAutoHex {
		t.Fatalf("expected stateEditValue in autoHex, got state=%v mode=%v autoHex=%v", m.state, m.editEncoding, m.editAutoHex)
	}

	// Save updated hex value and verify binary roundtrip.
	m.valueArea.SetValue("cafebabe")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	drainCmd(t, m, cmd)
	if m.state != stateBuckets {
		t.Fatalf("expected return to stateBuckets, got %v (err=%v)", m.state, m.err)
	}
	got, err := m.db.GetValue(store.BucketPath{[]byte("users")}, []byte("k_bin"))
	if err != nil || !bytes.Equal(got, []byte{0xca, 0xfe, 0xba, 0xbe}) {
		t.Fatalf("expected updated binary value cafebabe, got %x (err=%v)", got, err)
	}

	// Select k_text (row 1) -> clear to empty "" -> Ctrl+S must allow saving empty value!
	m.table.SetCursor(1)
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m.valueArea.SetValue("")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	drainCmd(t, m, cmd)
	gotEmpty, err := m.db.GetValue(store.BucketPath{[]byte("users")}, []byte("k_text"))
	if err != nil || len(gotEmpty) != 0 {
		t.Fatalf("expected empty value saved, got %q (err=%v)", gotEmpty, err)
	}
}

func TestModel_ReadOnlyMode(t *testing.T) {
	path := seedAppTestDB(t)
	m, err := NewWithOptions(path, Options{ReadOnly: true})
	if err != nil {
		t.Fatalf("NewWithOptions ReadOnly: %v", err)
	}
	defer m.Close()

	drainCmd(t, m, m.Init())

	// Switch to users tab.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	drainCmd(t, m, cmd)

	// Attempt to create key -> blocked with error message, stays in stateBuckets.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlN})
	if m.state != stateBuckets || m.err == nil {
		t.Fatalf("expected read-only error on Ctrl+N, got state=%v err=%v", m.state, m.err)
	}

	// Viewing key opens stateViewValue (read-only inspector).
	m.table.SetCursor(1) // k_text
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.state != stateViewValue {
		t.Fatalf("expected stateViewValue in read-only mode, got %v", m.state)
	}

	// Esc closes inspector back to stateBuckets.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.state != stateBuckets {
		t.Fatalf("expected stateBuckets after Esc, got %v", m.state)
	}

	// Drilling into sub-bucket still works in read-only mode.
	m.table.SetCursor(2) // sub
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	if len(m.currentPath) != 2 || string(m.currentPath[1]) != "sub" {
		t.Fatalf("expected drill-down in read-only mode, got %q", formatBucketPath(m.currentPath))
	}
}
