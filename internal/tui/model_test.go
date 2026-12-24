package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lunargon/bolt-tui/internal/decoder"
	"github.com/lunargon/bolt-tui/internal/store"
	bbolt "go.etcd.io/bbolt"
)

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
		if err := users.Put([]byte("k_text"), []byte(`{"name":"Alice"}`)); err != nil {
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
	if msg == nil {
		return
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			drainCmd(t, m, sub)
		}
		return
	}
	_, next := m.Update(msg)
	if next != nil {
		drainCmd(t, m, next)
	}
}

func sendRune(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

func typeString(m *Model, s string) {
	for _, r := range s {
		_, _ = m.Update(sendRune(r))
	}
}

func TestModel_PanesFocusTogglesAndSidebarNav(t *testing.T) {
	path := seedAppTestDB(t)
	m, err := NewWithOptions(path, Options{ReadOnly: false})
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	m.toastDuration = 0
	defer m.Close()

	drainCmd(t, m, m.Init())

	if m.focus != focusKeys {
		t.Fatalf("expected initial focus on focusKeys, got %v", m.focus)
	}

	// Switch panes with 1, 3, 2, Tab.
	_, _ = m.Update(sendRune('1'))
	if m.focus != focusBuckets {
		t.Fatalf("expected focusBuckets after '1', got %v", m.focus)
	}

	// Navigating down in [1] Buckets switches active bucket from "paged" to "users".
	_, cmd := m.Update(sendRune('j'))
	drainCmd(t, m, cmd)
	if string(m.currentPath[0]) != "users" || len(m.entries) != 3 {
		t.Fatalf("expected users bucket active with 3 entries, got path=%q len=%d", decoder.FormatBucketPath(m.currentPath), len(m.entries))
	}

	// Enter in [1] Buckets moves focus to [2] Keys.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.focus != focusKeys {
		t.Fatalf("expected focusKeys after Enter in buckets pane, got %v", m.focus)
	}

	// Toggle preview off ('p') and back on ('p').
	_, _ = m.Update(sendRune('p'))
	if m.showPreviewPane {
		t.Fatal("expected preview pane hidden after 'p'")
	}
	if len(m.table.Columns()) != 3 {
		t.Fatalf("expected 3 table columns when preview hidden, got %d", len(m.table.Columns()))
	}
	_, _ = m.Update(sendRune('p'))
	if !m.showPreviewPane || len(m.table.Columns()) != 2 {
		t.Fatalf("expected preview pane visible and 2 columns, show=%v cols=%d", m.showPreviewPane, len(m.table.Columns()))
	}

	// Toggle buckets pane off ('b') while focused in buckets moves focus safely to keys.
	_, _ = m.Update(sendRune('1'))
	_, _ = m.Update(sendRune('b'))
	if m.showBucketsPane || m.focus != focusKeys {
		t.Fatalf("expected buckets hidden and focus on keys, show=%v focus=%v", m.showBucketsPane, m.focus)
	}

	// Pressing '3' auto-shows & focuses Preview; View renders without panic.
	_, _ = m.Update(sendRune('3'))
	if m.focus != focusPreview {
		t.Fatalf("expected focusPreview after '3', got %v", m.focus)
	}
	if out := m.View(); out == "" {
		t.Fatal("expected non-empty View()")
	}
}

func TestModel_DrillDownPaginationAndModeCycle(t *testing.T) {
	path := seedAppTestDB(t)
	m, err := NewWithOptions(path, Options{ReadOnly: false})
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	m.toastDuration = 0
	defer m.Close()

	drainCmd(t, m, m.Init())

	// Initial bucket "paged" has 120 items -> HasMore == true.
	if string(m.currentPath[0]) != "paged" || len(m.entries) != 100 || !m.hasMore {
		t.Fatalf("unexpected initial paged state: path=%q len=%d hasMore=%v", decoder.FormatBucketPath(m.currentPath), len(m.entries), m.hasMore)
	}

	// Next & Prev page via ']' and '['.
	_, cmd := m.Update(sendRune(']'))
	drainCmd(t, m, cmd)
	if len(m.entries) != 20 || m.hasMore || len(m.pageHistory) != 1 {
		t.Fatalf("unexpected page 2: len=%d hasMore=%v hist=%d", len(m.entries), m.hasMore, len(m.pageHistory))
	}
	_, cmd = m.Update(sendRune('['))
	drainCmd(t, m, cmd)
	if len(m.entries) != 100 || !m.hasMore || len(m.pageHistory) != 0 {
		t.Fatalf("unexpected back to page 1: len=%d hasMore=%v hist=%d", len(m.entries), m.hasMore, len(m.pageHistory))
	}

	// Switch to "users" via [1] Buckets.
	_, _ = m.Update(sendRune('1'))
	_, cmd = m.Update(sendRune('j'))
	drainCmd(t, m, cmd)
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	// Move cursor to k_text (row 1) -> Preview should auto-pretty-print JSON!
	_, _ = m.Update(sendRune('j'))
	if !strings.HasPrefix(m.previewHeader, "JSON") || !strings.Contains(m.previewBody, "\"name\": \"Alice\"") {
		t.Fatalf("expected JSON preview for k_text, got hdr=%q body=%q", m.previewHeader, m.previewBody)
	}

	// Cycle mode via 'm': Auto -> String -> Hex.
	_, _ = m.Update(sendRune('m'))
	if m.displayMode != decoder.ModeString {
		t.Fatalf("expected ModeString, got %v", m.displayMode)
	}
	_, _ = m.Update(sendRune('m'))
	if m.displayMode != decoder.ModeHex || !strings.HasPrefix(m.previewHeader, "Hexdump") {
		t.Fatalf("expected ModeHex with Hexdump preview, got mode=%v hdr=%q", m.displayMode, m.previewHeader)
	}

	// Move to "sub" (row 2) and drill down via Enter; pop back via Backspace.
	_, _ = m.Update(sendRune('j'))
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	if len(m.currentPath) != 2 || string(m.currentPath[1]) != "sub" {
		t.Fatalf("expected users/sub, got %q", decoder.FormatBucketPath(m.currentPath))
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	drainCmd(t, m, cmd)
	if len(m.currentPath) != 1 || string(m.currentPath[0]) != "users" {
		t.Fatalf("expected back at users, got %q", decoder.FormatBucketPath(m.currentPath))
	}
}

func TestModel_OneStepAddAndUniversalEnterSave(t *testing.T) {
	path := seedAppTestDB(t)
	m, err := NewWithOptions(path, Options{ReadOnly: false})
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	m.toastDuration = 0
	defer m.Close()

	drainCmd(t, m, m.Init())

	// Switch to "users" bucket.
	_, _ = m.Update(sendRune('1'))
	_, cmd := m.Update(sendRune('j'))
	drainCmd(t, m, cmd)
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	// 1-step Add Key + Value via 'a'.
	_, _ = m.Update(sendRune('a'))
	if m.state != stateAddKey {
		t.Fatalf("expected stateAddKey, got %v", m.state)
	}
	typeString(m, "new_key")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	typeString(m, "Okao")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	if m.state != stateBrowse {
		t.Fatalf("expected stateBrowse after saving new key, got %v (err=%v)", m.state, m.err)
	}
	got, err := m.db.GetValue(store.BucketPath{[]byte("users")}, []byte("new_key"))
	if err != nil || string(got) != "Okao" {
		t.Fatalf("expected exact 'Okao' without trailing newline, got %q (err=%v)", got, err)
	}

	// Universal Enter = Save when editing single-line value: edit "new_key" to "Ok2" and press Enter.
	// In "users", sorted order: k_bin (0), k_text (1), new_key (2), sub (3).
	m.table.SetCursor(2)
	_, _ = m.Update(sendRune('e'))
	if m.state != stateEditValue || m.editMultiline {
		t.Fatalf("expected single-line stateEditValue, state=%v multiline=%v", m.state, m.editMultiline)
	}
	m.textInput.SetValue("Ok2")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	got2, err := m.db.GetValue(store.BucketPath{[]byte("users")}, []byte("new_key"))
	if err != nil || string(got2) != "Ok2" {
		t.Fatalf("expected 'Ok2', got %q (err=%v)", got2, err)
	}

	// Alt+Enter switches to multiline and Enter saves multiline value.
	m.table.SetCursor(2)
	_, _ = m.Update(sendRune('e'))
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	if !m.editMultiline {
		t.Fatal("expected editMultiline=true after Alt+Enter")
	}
	typeString(m, "line2")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	gotMulti, err := m.db.GetValue(store.BucketPath{[]byte("users")}, []byte("new_key"))
	if err != nil || string(gotMulti) != "Ok2\nline2" {
		t.Fatalf("expected multiline 'Ok2\\nline2', got %q (err=%v)", gotMulti, err)
	}

	// Binary auto-Hex edit & Enter save roundtrip on k_bin (row 0).
	m.table.SetCursor(0)
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.state != stateEditValue || m.editEncoding != decoder.ModeHex || !m.editAutoHex {
		t.Fatalf("expected autoHex edit for binary key, state=%v enc=%v autoHex=%v", m.state, m.editEncoding, m.editAutoHex)
	}
	m.textInput.SetValue("cafebabe")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	gotBin, err := m.db.GetValue(store.BucketPath{[]byte("users")}, []byte("k_bin"))
	if err != nil || !bytes.Equal(gotBin, []byte{0xca, 0xfe, 0xba, 0xbe}) {
		t.Fatalf("expected binary cafebabe, got %x (err=%v)", gotBin, err)
	}

	// Single-key Rename ('r') and Delete ('d' + 'y').
	m.table.SetCursor(2) // new_key
	_, _ = m.Update(sendRune('r'))
	if m.state != stateRenameKey {
		t.Fatalf("expected stateRenameKey, got %v", m.state)
	}
	m.textInput.SetValue("renamed_key")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	if _, err := m.db.GetValue(store.BucketPath{[]byte("users")}, []byte("renamed_key")); err != nil {
		t.Fatalf("expected renamed_key to exist: %v", err)
	}

	// Delete with 'd' then cancel with 'n', then delete with 'd' + 'y'.
	m.table.SetCursor(2) // renamed_key
	_, _ = m.Update(sendRune('d'))
	if m.state != stateConfirmDelete {
		t.Fatalf("expected stateConfirmDelete, got %v", m.state)
	}
	_, _ = m.Update(sendRune('n'))
	if m.state != stateBrowse {
		t.Fatalf("expected cancel to return to stateBrowse, got %v", m.state)
	}
	_, _ = m.Update(sendRune('d'))
	_, cmd = m.Update(sendRune('y'))
	drainCmd(t, m, cmd)
	if _, err := m.db.GetValue(store.BucketPath{[]byte("users")}, []byte("renamed_key")); err == nil {
		t.Fatal("expected renamed_key to be deleted")
	}
}

func TestModel_ReadOnlyMode(t *testing.T) {
	path := seedAppTestDB(t)
	m, err := NewWithOptions(path, Options{ReadOnly: true})
	if err != nil {
		t.Fatalf("NewWithOptions ReadOnly: %v", err)
	}
	m.toastDuration = 0
	defer m.Close()

	drainCmd(t, m, m.Init())

	// Switch to users.
	_, _ = m.Update(sendRune('1'))
	_, cmd := m.Update(sendRune('j'))
	drainCmd(t, m, cmd)
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	// Attempting 'a' or 'e' is blocked with read-only toast error.
	_, _ = m.Update(sendRune('a'))
	if m.state != stateBrowse || !m.toastIsErr {
		t.Fatalf("expected read-only error toast on 'a', got state=%v toast=%q", m.state, m.toastMsg)
	}

	// Pressing Enter on a key in read-only mode focuses [3] Preview instead of editor.
	m.table.SetCursor(1) // k_text
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.state != stateBrowse || m.focus != focusPreview {
		t.Fatalf("expected Enter in read-only mode to focus Preview, got state=%v focus=%v", m.state, m.focus)
	}

	// Esc returns focus from Preview to Keys.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.focus != focusKeys {
		t.Fatalf("expected focusKeys after Esc, got %v", m.focus)
	}

	// Drilling into sub-bucket still works in read-only mode.
	m.table.SetCursor(2) // sub
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	if len(m.currentPath) != 2 || string(m.currentPath[1]) != "sub" {
		t.Fatalf("expected drill-down in read-only mode, got %q", decoder.FormatBucketPath(m.currentPath))
	}
}

var editCaseBucket = []byte("edit")

// seedValuesDB creates a database with a single "edit" bucket holding vals.
func seedValuesDB(t *testing.T, vals map[string][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "edit_test.db")
	raw, err := bbolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatalf("bbolt.Open: %v", err)
	}
	if err := raw.Update(func(tx *bbolt.Tx) error {
		b, err := tx.CreateBucket(editCaseBucket)
		if err != nil {
			return err
		}
		for k, v := range vals {
			if err := b.Put([]byte(k), v); err != nil {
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

func openValuesModel(t *testing.T, vals map[string][]byte) *Model {
	t.Helper()
	m, err := NewWithOptions(seedValuesDB(t, vals), Options{})
	if err != nil {
		t.Fatalf("NewWithOptions: %v", err)
	}
	m.toastDuration = 0
	t.Cleanup(m.Close)
	drainCmd(t, m, m.Init())
	return m
}

func selectKey(t *testing.T, m *Model, k string) {
	t.Helper()
	for i, e := range m.entries {
		if string(e.Key) == k {
			m.table.SetCursor(i)
			m.syncPreview()
			return
		}
	}
	t.Fatalf("key %q not found in entries", k)
}

func getEditValue(t *testing.T, m *Model, k string) []byte {
	t.Helper()
	v, err := m.db.GetValue(store.BucketPath{editCaseBucket}, []byte(k))
	if err != nil {
		t.Fatalf("GetValue(%q): %v", k, err)
	}
	return v
}

func editValueCases() map[string][]byte {
	return map[string][]byte{
		"tab":         []byte("a\tb"),
		"crlf":        []byte("line1\r\nline2"),
		"cr":          []byte("line1\rline2"),
		"nl_tab":      []byte("x\n\ty"),
		"trailing":    []byte("hello\n"),
		"binary":      {0x00, 0xfe, 0xff, 0x01},
		"replacement": []byte("x�y"),
		"plain":       []byte("hello"),
		"json":        []byte("{\n  \"a\": 1\n}"),
	}
}

func TestEditValue_NoopEnterPreservesBytes(t *testing.T) {
	cases := editValueCases()
	for _, mode := range []decoder.Mode{decoder.ModeAuto, decoder.ModeString} {
		for name, want := range cases {
			t.Run(mode.String()+"/"+name, func(t *testing.T) {
				m := openValuesModel(t, cases)
				m.displayMode = mode
				selectKey(t, m, name)

				_, _ = m.Update(sendRune('e'))
				if m.state != stateEditValue {
					t.Fatalf("expected stateEditValue, got %v", m.state)
				}
				_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
				drainCmd(t, m, cmd)

				if m.state != stateBrowse {
					t.Fatalf("expected editor closed, state=%v err=%v", m.state, m.err)
				}
				if m.toastMsg != "No changes" {
					t.Fatalf("expected 'No changes' toast, got %q", m.toastMsg)
				}
				if got := getEditValue(t, m, name); !bytes.Equal(got, want) {
					t.Fatalf("value changed by a no-op edit: got %q, want %q", got, want)
				}
			})
		}
	}
}

func TestEditValue_TabAndCROpenAsHex(t *testing.T) {
	cases := editValueCases()
	for _, name := range []string{"tab", "crlf", "cr", "nl_tab", "replacement"} {
		t.Run(name, func(t *testing.T) {
			m := openValuesModel(t, cases)
			selectKey(t, m, name)
			_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})

			if m.state != stateEditValue {
				t.Fatalf("expected stateEditValue, got %v", m.state)
			}
			if m.editEncoding != decoder.ModeHex || !m.editAutoHex {
				t.Fatalf("expected auto-hex editing, got enc=%v autoHex=%v", m.editEncoding, m.editAutoHex)
			}
			if m.editMultiline {
				t.Fatal("hex text should use the single-line input")
			}
			if !strings.Contains(m.View(), "$EDITOR") {
				t.Fatal("expected the edit modal to suggest $EDITOR for text values opened as hex")
			}
		})
	}

	// Plain text and newline-only text still open as text.
	for _, name := range []string{"plain", "trailing", "json"} {
		m := openValuesModel(t, cases)
		selectKey(t, m, name)
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if m.editEncoding != decoder.ModeString || m.editAutoHex {
			t.Fatalf("%s: expected String editing, got enc=%v autoHex=%v", name, m.editEncoding, m.editAutoHex)
		}
	}
}

func TestEditValue_ChangedValueStillSaves(t *testing.T) {
	cases := editValueCases()
	m := openValuesModel(t, cases)

	// Text edit.
	selectKey(t, m, "plain")
	_, _ = m.Update(sendRune('e'))
	typeString(m, " world")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	if got := getEditValue(t, m, "plain"); string(got) != "hello world" {
		t.Fatalf("expected 'hello world', got %q", got)
	}

	// Hex edit of a tab value: a\tb (610962) -> a\nb (610a62).
	selectKey(t, m, "tab")
	_, _ = m.Update(sendRune('e'))
	m.textInput.SetValue("610a62")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	if got := getEditValue(t, m, "tab"); string(got) != "a\nb" {
		t.Fatalf("expected 'a\\nb', got %q", got)
	}

	// Whitespace-only hex reformatting decodes to the same bytes: no write.
	selectKey(t, m, "binary")
	_, _ = m.Update(sendRune('e'))
	m.textInput.SetValue("00 fe ff 01")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	if m.state != stateBrowse || m.toastMsg != "No changes" {
		t.Fatalf("expected 'No changes' for reformatted hex, state=%v toast=%q", m.state, m.toastMsg)
	}
	if got := getEditValue(t, m, "binary"); !bytes.Equal(got, cases["binary"]) {
		t.Fatalf("binary value changed: %x", got)
	}
}

func TestRenameKey_TabNameOpensAsHex(t *testing.T) {
	m := openValuesModel(t, map[string][]byte{"a\tb": []byte("v")})
	selectKey(t, m, "a\tb")
	_, _ = m.Update(sendRune('r'))
	if m.state != stateRenameKey || m.editEncoding != decoder.ModeHex || !m.editAutoHex {
		t.Fatalf("expected hex rename, state=%v enc=%v autoHex=%v", m.state, m.editEncoding, m.editAutoHex)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(t, m, cmd)
	if got := getEditValue(t, m, "a\tb"); string(got) != "v" {
		t.Fatalf("key with tab should be untouched by a no-op rename, got %q", got)
	}
}

func TestExternalEditor_NoChangeAndVimTrailingNewline(t *testing.T) {
	vals := map[string][]byte{
		"hello": []byte("hello"),
		"multi": []byte("a\nb\n"),
		"tabs":  []byte("{\n\t\"a\": 1\r\n}"),
	}

	cases := []struct {
		name     string
		key      string
		fileText string
		want     string
		noChange bool
	}{
		{name: "unchanged", key: "hello", fileText: "hello", want: "hello", noChange: true},
		{name: "vim fixeol", key: "hello", fileText: "hello\n", want: "hello", noChange: true},
		{name: "crlf eol", key: "hello", fileText: "hello\r\n", want: "hello", noChange: true},
		{name: "edited + eol", key: "hello", fileText: "world\n", want: "world"},
		{name: "edited + crlf eol", key: "hello", fileText: "world\r\n", want: "world"},
		{name: "extra blank line kept", key: "hello", fileText: "world\n\n", want: "world\n\n"},
		{name: "original eol kept", key: "multi", fileText: "a\nb\n", want: "a\nb\n", noChange: true},
		{name: "original eol edited", key: "multi", fileText: "a\nc\n", want: "a\nc\n"},
		{name: "tabs as text", key: "tabs", fileText: "{\n\t\"a\": 1\r\n}\n", want: "{\n\t\"a\": 1\r\n}", noChange: true},
		{name: "tabs edited", key: "tabs", fileText: "{\n\t\"a\": 2\r\n}\n", want: "{\n\t\"a\": 2\r\n}"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := openValuesModel(t, vals)
			selectKey(t, m, tc.key)
			entry, _ := m.selectedEntry()

			msg, err := m.prepareExternalEdit(entry)
			if err != nil {
				t.Fatalf("prepareExternalEdit: %v", err)
			}
			if msg.encoding != decoder.ModeString {
				t.Fatalf("expected the editor file to hold text, got %v", msg.encoding)
			}
			written, err := os.ReadFile(msg.tmpPath)
			if err != nil || !bytes.Equal(written, vals[tc.key]) {
				t.Fatalf("temp file = %q (err=%v), want %q", written, err, vals[tc.key])
			}

			// Simulate the editor saving the file.
			if err := os.WriteFile(msg.tmpPath, []byte(tc.fileText), 0600); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			_, cmd := m.Update(msg)
			drainCmd(t, m, cmd)

			if got := getEditValue(t, m, tc.key); string(got) != tc.want {
				t.Fatalf("stored %q, want %q", got, tc.want)
			}
			if tc.noChange && m.toastMsg != "No changes" {
				t.Fatalf("expected 'No changes' toast, got %q", m.toastMsg)
			}
			if !tc.noChange && m.toastMsg != "✓ Updated from editor" {
				t.Fatalf("expected update toast, got %q (err=%v)", m.toastMsg, m.err)
			}
			if _, err := os.Stat(msg.tmpPath); !os.IsNotExist(err) {
				t.Fatalf("expected temp file to be removed, stat err=%v", err)
			}
		})
	}
}

func TestEntrySummariesComputedOncePerLoad(t *testing.T) {
	m := openValuesModel(t, map[string][]byte{"a": []byte("1"), "b": []byte(`{"x":1}`)})
	if len(m.entrySummaries) != len(m.entries) || m.entrySummaries[1] != "JSON • 7B" {
		t.Fatalf("unexpected summaries %q for %d entries", m.entrySummaries, len(m.entries))
	}

	// Resizing, toggling panes and changing mode reuse the cached summaries.
	m.entrySummaries[0] = "cached"
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	_, _ = m.Update(sendRune('p'))
	_, _ = m.Update(sendRune('m'))
	if got := m.table.Rows()[0][1]; got != "cached" {
		t.Fatalf("expected the cached summary to be reused, got %q", got)
	}

	// A reload recomputes them.
	drainCmd(t, m, m.loadEntries(m.currentPath, nil))
	if got := m.table.Rows()[0][1]; got != "String • 1B" {
		t.Fatalf("expected recomputed summary after reload, got %q", got)
	}
}

func TestModel_SnapshotRefresh(t *testing.T) {
	path := seedAppTestDB(t)

	// Hold an exclusive write lock so NewWithOptions falls back to a CoW snapshot.
	writer, err := bbolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatalf("writer bbolt.Open: %v", err)
	}
	defer writer.Close()

	m, err := NewWithOptions(path, Options{ReadOnly: true, AutoSnapshot: true})
	if err != nil {
		t.Fatalf("NewWithOptions snapshot fallback: %v", err)
	}
	m.toastDuration = 0
	defer m.Close()

	if m.db.Mode() != store.ModeSnapshot {
		t.Fatalf("expected ModeSnapshot, got %v", m.db.Mode())
	}
	drainCmd(t, m, m.Init())

	// Switch to users bucket.
	_, _ = m.Update(sendRune('1'))
	_, cmd := m.Update(sendRune('j'))
	drainCmd(t, m, cmd)
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	beforeCount := len(m.entries)

	// Write a new key in the live writer.
	if err := writer.Update(func(tx *bbolt.Tx) error {
		return tx.Bucket([]byte("users")).Put([]byte("live_key"), []byte("fresh"))
	}); err != nil {
		t.Fatalf("writer.Update: %v", err)
	}

	// Trigger Ctrl+R refresh in the TUI.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlR})
	drainCmd(t, m, cmd)

	if len(m.entries) != beforeCount+1 {
		t.Fatalf("expected %d entries after snapshot refresh, got %d", beforeCount+1, len(m.entries))
	}
	if m.toastMsg != "✓ Snapshot refreshed" {
		t.Fatalf("expected snapshot refresh toast, got %q", m.toastMsg)
	}

	// Editing in snapshot mode is blocked with a helpful message.
	_, _ = m.Update(sendRune('a'))
	if m.state != stateBrowse || !strings.Contains(m.toastMsg, "snapshot is read-only") {
		t.Fatalf("expected snapshot read-only guard, state=%v toast=%q", m.state, m.toastMsg)
	}
}
