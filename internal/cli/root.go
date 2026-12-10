// Package cli defines the command-line interface and file picker for bolt-tui.
package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lunargon/bolt-tui/internal/store"
	"github.com/lunargon/bolt-tui/internal/tui"
	"github.com/spf13/cobra"
)

// Version may be overridden at link time via -ldflags.
var Version = ""

func resolveVersion() string {
	if Version != "" {
		return Version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

type targetKind int

const (
	targetPicker targetKind = iota
	targetFile
)

type resolvedTarget struct {
	kind targetKind
	path string
}

func resolveTarget(fileFlag, dirFlag string, args []string) (resolvedTarget, error) {
	switch {
	case fileFlag != "":
		absPath, err := filepath.Abs(fileFlag)
		if err != nil {
			return resolvedTarget{}, fmt.Errorf("error getting absolute path: %w", err)
		}
		return resolvedTarget{kind: targetFile, path: absPath}, nil

	case dirFlag != "":
		absPath, err := resolveDirPath(dirFlag)
		if err != nil {
			return resolvedTarget{}, err
		}
		return resolvedTarget{kind: targetPicker, path: absPath}, nil

	case len(args) == 1:
		absPath, err := filepath.Abs(args[0])
		if err != nil {
			return resolvedTarget{}, fmt.Errorf("error resolving path %q: %w", args[0], err)
		}
		info, err := os.Stat(absPath)
		if err != nil {
			return resolvedTarget{}, fmt.Errorf("error accessing %q: %w", absPath, err)
		}
		if info.IsDir() {
			return resolvedTarget{kind: targetPicker, path: absPath}, nil
		}
		return resolvedTarget{kind: targetFile, path: absPath}, nil

	default:
		absPath, err := resolveDirPath(".")
		if err != nil {
			return resolvedTarget{}, err
		}
		return resolvedTarget{kind: targetPicker, path: absPath}, nil
	}
}

func resolveDirPath(dirPath string) (string, error) {
	var absPath string
	if dirPath == "." || dirPath == "" {
		currentDir, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("error getting current directory: %w", err)
		}
		absPath = currentDir
	} else {
		var err error
		absPath, err = filepath.Abs(dirPath)
		if err != nil {
			return "", fmt.Errorf("error getting absolute path: %w", err)
		}
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return "", fmt.Errorf("error accessing directory %q: %w", absPath, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", absPath)
	}
	return absPath, nil
}

// NewRootCmd constructs the root Cobra command for bolt-tui.
func NewRootCmd() *cobra.Command {
	rootCmd := &cobra.Command{
		Use:     "bolt-tui [file-or-directory]",
		Short:   "A TUI for viewing and managing BoltDB/bbolt files",
		Long:    `A Terminal User Interface (TUI) for viewing and managing BoltDB / bbolt files.`,
		Version: resolveVersion(),
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fileFlag, _ := cmd.Flags().GetString("file")
			dirFlag, _ := cmd.Flags().GetString("dir")
			readOnly, _ := cmd.Flags().GetBool("read-only")

			target, err := resolveTarget(fileFlag, dirFlag, args)
			if err != nil {
				return err
			}

			if target.kind == targetFile {
				return openDatabaseFile(target.path, readOnly)
			}
			return openFilePicker(target.path, readOnly)
		},
	}

	rootCmd.SilenceUsage = true
	rootCmd.PersistentFlags().StringP("file", "f", "", "Path to BoltDB file to open directly")
	rootCmd.PersistentFlags().StringP("dir", "d", "", "Starting directory for file picker (use '.' for current directory)")
	rootCmd.PersistentFlags().BoolP("read-only", "r", false, "Open database in read-only mode")

	return rootCmd
}

func openDatabaseFile(absPath string, readOnly bool) error {
	if err := store.ValidateFile(absPath); err != nil {
		return fmt.Errorf("error opening database: %w", err)
	}

	appModel, err := tui.NewWithOptions(absPath, tui.Options{ReadOnly: readOnly})
	if err != nil {
		return fmt.Errorf("error opening database: %w", err)
	}
	defer appModel.Close()

	p := tea.NewProgram(appModel, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		return fmt.Errorf("error running program: %w", err)
	}
	return nil
}

// Execute runs the root CLI command and exits non-zero on error.
func Execute() {
	if err := NewRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}
