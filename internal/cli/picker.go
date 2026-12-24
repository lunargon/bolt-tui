package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/filepicker"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/lunargon/bolt-tui/internal/store"
	"github.com/lunargon/bolt-tui/internal/tui"
)

var (
	pickerTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#3949AB"))
	pickerPathStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#1E88E5"))
	pickerHintStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
	pickerErrorStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#E53935"))
)

func openFilePicker(startDir string, opts tui.Options) error {
	fp := filepicker.New()
	fp.Cursor = "->"
	fp.ShowSize = true
	fp.ShowPermissions = false
	fp.CurrentDirectory = startDir

	m := FilePickerModel{
		filepicker:   fp,
		write:        !opts.ReadOnly,
		snapshot:     opts.Snapshot,
		autoSnapshot: opts.AutoSnapshot,
	}

	p := tea.NewProgram(&m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		return fmt.Errorf("error running program: %w", err)
	}
	return nil
}

type clearErrorMsg struct{}

func clearErrorAfter(t time.Duration) tea.Cmd {
	return tea.Tick(t, func(_ time.Time) tea.Msg {
		return clearErrorMsg{}
	})
}

// FilePickerModel represents the Bubble Tea state for selecting a BoltDB file.
type FilePickerModel struct {
	filepicker   filepicker.Model
	selectedFile string
	write        bool
	snapshot     bool
	autoSnapshot bool
	quitting     bool
	err          error

	// lastSize remembers the most recent terminal size so the database view
	// opened from the picker starts with the real dimensions instead of the
	// TUI's 120x32 defaults (Bubble Tea only sends WindowSizeMsg once at startup
	// and on actual resizes).
	lastSize *tea.WindowSizeMsg
}

// Init initializes the file picker by scanning the starting directory.
func (m *FilePickerModel) Init() tea.Cmd {
	return m.filepicker.Init()
}

// Update handles user input and directory selection events in the file picker.
func (m *FilePickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		size := msg
		m.lastSize = &size
		h := max(5, msg.Height-6)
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
		next, initCmd, err := m.openSelected(path)
		if err != nil {
			m.err = err
			return m, tea.Batch(cmd, clearErrorAfter(3*time.Second))
		}
		return next, initCmd
	}

	return m, cmd
}

// openSelected validates path, opens it in the database TUI and hands over the
// last known terminal size so the new model lays itself out correctly.
func (m *FilePickerModel) openSelected(path string) (tea.Model, tea.Cmd, error) {
	if err := store.ValidateFile(path); err != nil {
		return nil, nil, err
	}

	appModel, err := tui.NewWithOptions(path, tui.Options{
		ReadOnly:     !m.write,
		Snapshot:     m.snapshot,
		AutoSnapshot: !m.write && m.autoSnapshot,
	})
	if err != nil {
		return nil, nil, err
	}

	if m.lastSize != nil {
		_, _ = appModel.Update(*m.lastSize)
	}

	m.selectedFile = path
	return appModel, appModel.Init(), nil
}

// View renders the file picker interface.
func (m *FilePickerModel) View() string {
	if m.quitting {
		return ""
	}

	hiddenState := "hidden: off"
	if m.filepicker.ShowHidden {
		hiddenState = "hidden: on"
	}

	title := "Select a BoltDB / bbolt file"
	switch {
	case m.snapshot:
		title += " [SNAPSHOT]"
	case m.write:
		title += " [WRITE]"
	default:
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
