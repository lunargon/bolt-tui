// Package cli defines the command-line interface and file picker for bolt-tui.
package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lunargon/bolt-tui/internal/remote"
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

func resolveOpenOptions(cmd *cobra.Command) (tui.Options, error) {
	write, _ := cmd.Flags().GetBool("write")
	readOnly, _ := cmd.Flags().GetBool("read-only")
	snapshot, _ := cmd.Flags().GetBool("snapshot")
	noSnapshot, _ := cmd.Flags().GetBool("no-snapshot")

	if write && cmd.Flags().Changed("read-only") && readOnly {
		return tui.Options{}, fmt.Errorf("--write and --read-only cannot be used together")
	}
	if write && snapshot {
		return tui.Options{}, fmt.Errorf("--write cannot be used with --snapshot (snapshots are always read-only)")
	}

	return tui.Options{
		ReadOnly:     !write,
		Snapshot:     snapshot,
		AutoSnapshot: !write && !noSnapshot,
	}, nil
}

func validateConnectFlags(connectFlag, fileFlag, dirFlag string, snapshot bool, args []string) error {
	if connectFlag == "" {
		return nil
	}
	if fileFlag != "" || dirFlag != "" || len(args) > 0 {
		return fmt.Errorf("--connect cannot be combined with --file, --dir, or a positional path")
	}
	if snapshot {
		return fmt.Errorf("--connect cannot be combined with --snapshot")
	}
	return nil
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
			connectFlag, _ := cmd.Flags().GetString("connect")

			opts, err := resolveOpenOptions(cmd)
			if err != nil {
				return err
			}

			if err := validateConnectFlags(connectFlag, fileFlag, dirFlag, opts.Snapshot, args); err != nil {
				return err
			}
			if connectFlag != "" {
				return openRemoteDatabase(connectFlag, !opts.ReadOnly)
			}

			target, err := resolveTarget(fileFlag, dirFlag, args)
			if err != nil {
				return err
			}

			if target.kind == targetFile {
				return openDatabaseFile(target.path, opts)
			}
			return openFilePicker(target.path, opts)
		},
	}

	rootCmd.SilenceUsage = true
	rootCmd.PersistentFlags().StringP("file", "f", "", "Path to BoltDB file to open directly")
	rootCmd.PersistentFlags().StringP("dir", "d", "", "Starting directory for file picker (use '.' for current directory)")
	rootCmd.PersistentFlags().StringP("connect", "c", "", "Connect to a live pkg/boltdebug Unix socket or TCP address")
	rootCmd.PersistentFlags().BoolP("write", "w", false, "Open database in read-write mode (default is read-only)")
	rootCmd.PersistentFlags().BoolP("read-only", "r", true, "Open database in read-only mode (default; kept for compatibility)")
	rootCmd.PersistentFlags().Bool("snapshot", false, "Open a point-in-time CoW snapshot copy of the database (read-only)")
	rootCmd.PersistentFlags().Bool("no-snapshot", false, "Disable automatic snapshot fallback when the database file is locked")

	return rootCmd
}

func openRemoteDatabase(rawAddr string, write bool) error {
	remoteDB, err := remote.Open(rawAddr, write)
	if err != nil {
		return fmt.Errorf("error connecting to live database: %w", err)
	}
	appModel := tui.NewWithBackend(remoteDB)
	defer appModel.Close()

	p := tea.NewProgram(appModel, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		return fmt.Errorf("error running program: %w", err)
	}
	return nil
}

func openDatabaseFile(absPath string, opts tui.Options) error {
	if err := store.ValidateFile(absPath); err != nil {
		return fmt.Errorf("error opening database: %w", err)
	}

	appModel, err := tui.NewWithOptions(absPath, opts)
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
