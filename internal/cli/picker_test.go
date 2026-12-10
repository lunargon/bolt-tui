package cli

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/lunargon/bolt-tui/internal/tui"
	bbolt "go.etcd.io/bbolt"
)

func seedPickerTestDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "picker_test.db")
	db, err := bbolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatalf("bbolt.Open: %v", err)
	}
	if err := db.Update(func(tx *bbolt.Tx) error {
		b, err := tx.CreateBucket([]byte("users"))
		if err != nil {
			return err
		}
		return b.Put([]byte("alice"), []byte(`{"name":"Alice"}`))
	}); err != nil {
		_ = db.Close()
		t.Fatalf("seed: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close: %v", err)
	}
	return path
}

func TestOpenSelected_AppliesLastWindowSize(t *testing.T) {
	path := seedPickerTestDB(t)

	picker := &FilePickerModel{}
	_, _ = picker.Update(tea.WindowSizeMsg{Width: 150, Height: 40})
	if picker.lastSize == nil || picker.lastSize.Width != 150 || picker.lastSize.Height != 40 {
		t.Fatalf("expected picker to remember 150x40, got %+v", picker.lastSize)
	}

	next, initCmd, err := picker.openSelected(path)
	if err != nil {
		t.Fatalf("openSelected: %v", err)
	}
	app, ok := next.(*tui.Model)
	if !ok {
		t.Fatalf("expected *tui.Model, got %T", next)
	}
	defer app.Close()
	if initCmd == nil {
		t.Fatal("expected a non-nil Init command")
	}

	lines := strings.Split(app.View(), "\n")
	if len(lines) != 40 {
		t.Fatalf("expected 40 rendered lines, got %d", len(lines))
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w != 150 {
			t.Fatalf("line %d has width %d, want 150 (stale default layout?)\n%s", i, w, line)
		}
	}
}

func TestOpenSelected_InvalidFileKeepsPicker(t *testing.T) {
	picker := &FilePickerModel{}
	if _, _, err := picker.openSelected(filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Fatal("expected an error for a missing file")
	}
	if picker.selectedFile != "" {
		t.Fatalf("selectedFile should stay empty on error, got %q", picker.selectedFile)
	}
}
