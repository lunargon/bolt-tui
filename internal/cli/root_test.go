package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRootCmd_VersionAndHelp(t *testing.T) {
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--version"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("--version failed: %v", err)
	}
	if !strings.Contains(out.String(), "bolt-tui version") {
		t.Fatalf("unexpected --version output: %q", out.String())
	}

	cmdHelp := NewRootCmd()
	var helpOut bytes.Buffer
	cmdHelp.SetOut(&helpOut)
	cmdHelp.SetErr(&helpOut)
	cmdHelp.SetArgs([]string{"--help"})
	if err := cmdHelp.Execute(); err != nil {
		t.Fatalf("--help failed: %v", err)
	}
	for _, want := range []string{"[file-or-directory]", "--read-only", "--file", "--dir"} {
		if !strings.Contains(helpOut.String(), want) {
			t.Errorf("--help missing %q in output:\n%s", want, helpOut.String())
		}
	}
}

func TestResolveTarget(t *testing.T) {
	dir := t.TempDir()
	dbFile := filepath.Join(dir, "sample.db")
	if err := os.WriteFile(dbFile, []byte("placeholder"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Positional file argument.
	got, err := resolveTarget("", "", []string{dbFile})
	if err != nil {
		t.Fatalf("resolveTarget positional file: %v", err)
	}
	if got.kind != targetFile || got.path != dbFile {
		t.Fatalf("got=%+v want file %q", got, dbFile)
	}

	// Positional directory argument.
	got, err = resolveTarget("", "", []string{dir})
	if err != nil {
		t.Fatalf("resolveTarget positional dir: %v", err)
	}
	if got.kind != targetPicker || got.path != dir {
		t.Fatalf("got=%+v want picker %q", got, dir)
	}

	// --file flag takes precedence over --dir and positional args.
	got, err = resolveTarget(dbFile, dir, []string{dir})
	if err != nil {
		t.Fatalf("resolveTarget -f precedence: %v", err)
	}
	if got.kind != targetFile || got.path != dbFile {
		t.Fatalf("got=%+v want file %q", got, dbFile)
	}

	// --dir flag pointing to a file returns an error.
	if _, err := resolveTarget("", dbFile, nil); err == nil {
		t.Fatal("expected error when --dir points to a regular file")
	}

	// Missing positional path returns an error.
	if _, err := resolveTarget("", "", []string{filepath.Join(dir, "missing.db")}); err == nil {
		t.Fatal("expected error for missing positional path")
	}
}
