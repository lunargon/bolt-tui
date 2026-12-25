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
	for _, want := range []string{"[file-or-directory]", "--connect", "--write", "--read-only", "--snapshot", "--no-snapshot", "--file", "--dir"} {
		if !strings.Contains(helpOut.String(), want) {
			t.Errorf("--help missing %q in output:\n%s", want, helpOut.String())
		}
	}
}

func TestValidateConnectFlags(t *testing.T) {
	if err := validateConnectFlags("/tmp/app.sock", "", "", false, nil); err != nil {
		t.Fatalf("unexpected error for standalone --connect: %v", err)
	}
	if err := validateConnectFlags("/tmp/app.sock", "my.db", "", false, nil); err == nil {
		t.Fatal("expected error combining --connect and --file")
	}
	if err := validateConnectFlags("/tmp/app.sock", "", ".", false, nil); err == nil {
		t.Fatal("expected error combining --connect and --dir")
	}
	if err := validateConnectFlags("/tmp/app.sock", "", "", true, nil); err == nil {
		t.Fatal("expected error combining --connect and --snapshot")
	}
	if err := validateConnectFlags("/tmp/app.sock", "", "", false, []string{"my.db"}); err == nil {
		t.Fatal("expected error combining --connect and positional arg")
	}
}

func TestResolveOpenOptions(t *testing.T) {
	// Default: safe read-only with automatic snapshot fallback.
	cmd := NewRootCmd()
	if err := cmd.ParseFlags(nil); err != nil {
		t.Fatalf("ParseFlags default: %v", err)
	}
	opts, err := resolveOpenOptions(cmd)
	if err != nil {
		t.Fatalf("resolveOpenOptions default: %v", err)
	}
	if !opts.ReadOnly || opts.Snapshot || !opts.AutoSnapshot {
		t.Fatalf("unexpected default opts: %+v", opts)
	}

	// --write opts into read-write mode and disables auto-snapshot.
	cmdW := NewRootCmd()
	if err := cmdW.ParseFlags([]string{"-w"}); err != nil {
		t.Fatalf("ParseFlags -w: %v", err)
	}
	optsW, err := resolveOpenOptions(cmdW)
	if err != nil {
		t.Fatalf("resolveOpenOptions -w: %v", err)
	}
	if optsW.ReadOnly || optsW.Snapshot || optsW.AutoSnapshot {
		t.Fatalf("unexpected -w opts: %+v", optsW)
	}

	// --no-snapshot keeps read-only but disables fallback.
	cmdNS := NewRootCmd()
	if err := cmdNS.ParseFlags([]string{"--no-snapshot"}); err != nil {
		t.Fatalf("ParseFlags --no-snapshot: %v", err)
	}
	optsNS, err := resolveOpenOptions(cmdNS)
	if err != nil {
		t.Fatalf("resolveOpenOptions --no-snapshot: %v", err)
	}
	if !optsNS.ReadOnly || optsNS.AutoSnapshot {
		t.Fatalf("unexpected --no-snapshot opts: %+v", optsNS)
	}

	// Conflicting flags must fail.
	cmdConflict1 := NewRootCmd()
	_ = cmdConflict1.ParseFlags([]string{"--write", "--read-only"})
	if _, err := resolveOpenOptions(cmdConflict1); err == nil {
		t.Fatal("expected error for --write --read-only")
	}

	cmdConflict2 := NewRootCmd()
	_ = cmdConflict2.ParseFlags([]string{"--write", "--snapshot"})
	if _, err := resolveOpenOptions(cmdConflict2); err == nil {
		t.Fatal("expected error for --write --snapshot")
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
