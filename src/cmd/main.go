package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/filepicker"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/lunargon/bolt-tui/src/app"
	"github.com/lunargon/bolt-tui/src/bolt"
	"github.com/spf13/cobra"
)

var (
	pickerTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#3949AB"))
	pickerPathStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#1E88E5"))
	pickerHintStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
	pickerErrorStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#E53935"))
)

var rootCmd = &cobra.Command{
	Use:   "bolt-tui [file-or-directory]",
	Short: "A TUI for viewing and managing BoltDB files",
	Long:  `A Terminal User Interface (TUI) for viewing and managing BoltDB / bbolt files.`,
	Args:  cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		filePath, _ := cmd.Flags().GetString("file")
		dirFlag, _ := cmd.Flags().GetString("dir")
		readOnly, _ := cmd.Flags().GetBool("read-only")

		switch {
		case filePath != "":
			openDatabaseFile(filePath, readOnly)
		case dirFlag != "":
			openFilePicker(dirFlag, readOnly)
		case len(args) == 1:
			absPath, err := filepath.Abs(args[0])
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error resolving path %q: %v\n", args[0], err)
				os.Exit(1)
			}
			info, err := os.Stat(absPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error accessing %q: %v\n", absPath, err)
				os.Exit(1)
			}
			if info.IsDir() {
				openFilePicker(absPath, readOnly)
			} else {
				openDatabaseFile(absPath, readOnly)
			}
		default:
			openFilePicker(".", readOnly)
		}
	},
}

func openDatabaseFile(filePath string, readOnly bool) {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting absolute path: %v\n", err)
		os.Exit(1)
	}

	if err := bolt.ValidateFile(absPath); err != nil {
		fmt.Fprintf(os.Stderr, "Error opening database: %v\n", err)
		os.Exit(1)
	}

	appModel, err := app.NewWithOptions(absPath, app.Options{ReadOnly: readOnly})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening database: %v\n", err)
		os.Exit(1)
	}
	defer appModel.Close()

	p := tea.NewProgram(appModel, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error running program: %v\n", err)
		os.Exit(1)
	}
}

func openFilePicker(dirPath string, readOnly bool) {
	var startDir string
	if dirPath == "." || dirPath == "" {
		currentDir, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error getting current directory: %v\n", err)
			os.Exit(1)
		}
		startDir = currentDir
	} else {
		absPath, err := filepath.Abs(dirPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error getting absolute path: %v\n", err)
			os.Exit(1)
		}
		info, err := os.Stat(absPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error accessing directory %q: %v\n", absPath, err)
			os.Exit(1)
		}
		if !info.IsDir() {
			fmt.Fprintf(os.Stderr, "%s is not a directory\n", absPath)
			os.Exit(1)
		}
		startDir = absPath
	}

	fp := filepicker.New()
	fp.Cursor = "->"
	fp.ShowSize = true
	fp.ShowPermissions = false
	fp.CurrentDirectory = startDir

	m := FilePickerModel{
		filepicker: fp,
		readOnly:   readOnly,
	}

	p := tea.NewProgram(&m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error running program: %v\n", err)
		os.Exit(1)
	}
}

type clearErrorMsg struct{}

func clearErrorAfter(t time.Duration) tea.Cmd {
	return tea.Tick(t, func(_ time.Time) tea.Msg {
		return clearErrorMsg{}
	})
}

// FilePickerModel represents the file picker state.
type FilePickerModel struct {
	filepicker   filepicker.Model
	selectedFile string
	readOnly     bool
	quitting     bool
	err          error
}

func (m *FilePickerModel) Init() tea.Cmd {
	return m.filepicker.Init()
}

func (m *FilePickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h := msg.Height - 6
		if h < 5 {
			h = 5
		}
		m.filepicker.SetHeight(h)
	case clearErrorMsg:
		m.err = nil
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			m.quitting = true
			return m, tea.Quit
		case ".":
			m.filepicker.ShowHidden = !m.filepicker.ShowHidden
			return m, m.filepicker.Init()
		}
	}

	var cmd tea.Cmd
	m.filepicker, cmd = m.filepicker.Update(msg)

	if didSelect, path := m.filepicker.DidSelectFile(msg); didSelect {
		if err := bolt.ValidateFile(path); err != nil {
			m.err = err
			return m, tea.Batch(cmd, clearErrorAfter(3*time.Second))
		}

		appModel, err := app.NewWithOptions(path, app.Options{ReadOnly: m.readOnly})
		if err != nil {
			m.err = err
			return m, tea.Batch(cmd, clearErrorAfter(3*time.Second))
		}

		m.selectedFile = path
		return appModel, appModel.Init()
	}

	return m, cmd
}

func (m *FilePickerModel) View() string {
	if m.quitting {
		return ""
	}

	hiddenState := "hidden: off"
	if m.filepicker.ShowHidden {
		hiddenState = "hidden: on"
	}

	title := "Select a BoltDB / bbolt file"
	if m.readOnly {
		title += " [READ-ONLY]"
	}

	var s strings.Builder
	s.WriteString("\n  ")
	s.WriteString(pickerTitleStyle.Render(title))
	s.WriteString("  ")
	s.WriteString(pickerPathStyle.Render(m.filepicker.CurrentDirectory))
	s.WriteString("\n")
	if m.err != nil {
		s.WriteString("\n  ")
		s.WriteString(pickerErrorStyle.Render(fmt.Sprintf("Error: %v", m.err)))
		s.WriteString("\n")
	}
	s.WriteString("\n")
	s.WriteString(m.filepicker.View())
	s.WriteString("\n  ")
	s.WriteString(pickerHintStyle.Render(fmt.Sprintf(". toggle hidden (%s) • enter select • q quit", hiddenState)))
	s.WriteString("\n")

	return s.String()
}

// Execute executes the root command.
func Execute() {
	rootCmd.PersistentFlags().StringP("file", "f", "", "Path to BoltDB file to open directly")
	rootCmd.PersistentFlags().StringP("dir", "d", "", "Starting directory for file picker (use '.' for current directory)")
	rootCmd.PersistentFlags().BoolP("read-only", "r", false, "Open database in read-only mode")

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
