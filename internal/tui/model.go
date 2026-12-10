// Package tui implements the Bubble Tea terminal user interface for bolt-tui.
package tui

import (
	"bytes"
	"strings"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/lunargon/bolt-tui/internal/store"
	"github.com/lunargon/bolt-tui/internal/tui/styles"
)

const defaultPageSize = 100

// Options configures how the TUI opens and interacts with the database.
type Options struct {
	ReadOnly bool
}

// Model holds the Bubble Tea application state for browsing and editing a BoltDB file.
type Model struct {
	db                   *store.DB
	state                state
	rootBuckets          [][]byte
	activeTab            int
	currentPath          store.BucketPath
	entries              []store.Entry
	pageSize             int
	currentStartKey      []byte
	nextCursor           []byte
	hasMore              bool
	pageHistory          [][]byte
	table                table.Model
	textInput            textinput.Model
	valueArea            textarea.Model
	valueViewport        viewport.Model
	help                 help.Model
	keyMap               KeyMap
	styles               styles.Styles
	width                int
	height               int
	showHelp             bool
	err                  error
	displayMode          DisplayMode
	settingsSelection    int
	editEncoding         DisplayMode
	editAutoHex          bool
	targetBucketPath     store.BucketPath
	originalBucketName   []byte
	editingCurrentBucket bool
	originalKeyName      []byte
	currentKey           []byte
	deleteKey            []byte
	deleteBucketPath     store.BucketPath
	pendingSelectBucket  []byte
}

// New opens a BoltDB database with default read-write options.
func New(dbPath string) (*Model, error) {
	return NewWithOptions(dbPath, Options{})
}

// NewWithOptions opens a BoltDB database with the provided options.
func NewWithOptions(dbPath string, opts Options) (*Model, error) {
	db := &store.DB{
		Path:     dbPath,
		ReadOnly: opts.ReadOnly,
	}
	if err := db.Open(); err != nil {
		return nil, err
	}

	columns := []table.Column{
		{Title: "Key", Width: 40},
		{Title: "Value", Width: 60},
	}

	tbl := table.New(
		table.WithColumns(columns),
		table.WithRows([]table.Row{}),
		table.WithFocused(true),
		table.WithHeight(12),
	)

	s := styles.DefaultStyles()
	tbl.SetStyles(table.Styles{
		Header:   s.Header,
		Cell:     s.Cell,
		Selected: s.Selected,
	})

	ti := textinput.New()
	ti.Placeholder = "Enter value..."
	ti.CharLimit = 0

	ta := textarea.New()
	ta.Placeholder = "Enter value..."
	ta.CharLimit = 0
	ta.ShowLineNumbers = true
	ta.SetWidth(76)
	ta.SetHeight(12)

	vp := viewport.New(76, 12)

	m := &Model{
		db:            db,
		state:         stateBuckets,
		pageSize:      defaultPageSize,
		table:         tbl,
		textInput:     ti,
		valueArea:     ta,
		valueViewport: vp,
		help:          help.New(),
		keyMap:        DefaultKeyMap(),
		styles:        s,
	}

	return m, nil
}

// Init loads the root buckets from the database on program startup.
func (m *Model) Init() tea.Cmd {
	return m.loadBuckets
}

func (m *Model) loadBuckets() tea.Msg {
	buckets, err := m.db.GetRootBuckets()
	if err != nil {
		return err
	}
	return bucketsLoadedMsg{buckets: buckets}
}

type bucketsLoadedMsg struct {
	buckets [][]byte
}

func (m *Model) loadEntries(path store.BucketPath, startKey []byte) tea.Cmd {
	pathCopy := path.Clone()
	cursorCopy := bytes.Clone(startKey)
	limit := m.pageSize
	return func() tea.Msg {
		page, err := m.db.ListEntriesPage(pathCopy, cursorCopy, limit)
		if err != nil {
			return err
		}
		return entriesLoadedMsg{
			path:     pathCopy,
			startKey: cursorCopy,
			page:     page,
		}
	}
}

type entriesLoadedMsg struct {
	path     store.BucketPath
	startKey []byte
	page     *store.PageResult
}

func (m *Model) selectedEntry() (*store.Entry, bool) {
	idx := m.table.Cursor()
	if idx < 0 || idx >= len(m.entries) {
		return nil, false
	}
	return &m.entries[idx], true
}

func (m *Model) resetPagination() {
	m.currentStartKey = nil
	m.nextCursor = nil
	m.hasMore = false
	m.pageHistory = nil
}

func (m *Model) buildTableRows(entries []store.Entry) []table.Row {
	rows := make([]table.Row, len(entries))
	for i, e := range entries {
		rows[i] = table.Row{
			formatKeyLabel(e.Key, e.IsBucket),
			formatValuePreview(e.Value, e.IsBucket, m.displayMode),
		}
	}
	return rows
}

func pathsEqual(a, b store.BucketPath) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !bytes.Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}

// Update handles Bubble Tea messages and updates the TUI model state.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.handleWindowResize(msg)
	case bucketsLoadedMsg:
		return m.handleBucketsLoaded(msg)
	case entriesLoadedMsg:
		return m.handleEntriesLoaded(msg)
	case error:
		m.err = msg
		return m, nil
	}

	if msg, ok := msg.(tea.KeyMsg); ok {
		if cmd, handled := m.handleGlobalKeys(msg); handled {
			return m, cmd
		}

		switch m.state {
		case stateBuckets:
			return m.handleBucketsState(msg)
		case stateCreateBucket:
			return m.handleCreateBucketState(msg)
		case stateCreateSubBucket:
			return m.handleCreateSubBucketState(msg)
		case stateCreateKey:
			return m.handleCreateKeyState(msg)
		case stateEditValue:
			return m.handleEditValueState(msg)
		case stateViewValue:
			return m.handleViewValueState(msg)
		case stateEditBucket:
			return m.handleEditBucketState(msg)
		case stateEditKey:
			return m.handleEditKeyState(msg)
		case stateConfirmDelete:
			return m.handleConfirmDeleteState(msg)
		case stateConfirmDeleteBucket:
			return m.handleConfirmDeleteBucketState(msg)
		case stateSettings:
			return m.handleSettingsState(msg)
		}
	}

	var cmd tea.Cmd
	switch m.state {
	case stateBuckets:
		m.table, cmd = m.table.Update(msg)
	case stateCreateBucket, stateCreateSubBucket, stateCreateKey, stateEditBucket, stateEditKey:
		m.textInput, cmd = m.textInput.Update(msg)
	case stateEditValue:
		m.valueArea, cmd = m.valueArea.Update(msg)
	case stateViewValue:
		m.valueViewport, cmd = m.valueViewport.Update(msg)
	}

	return m, cmd
}

// View renders the current TUI view.
func (m *Model) View() string {
	var s strings.Builder

	s.WriteString(m.renderTitle())
	s.WriteString("\n\n")

	if m.err != nil {
		s.WriteString(m.renderError())
		s.WriteString("\n\n")
	}

	s.WriteString(m.renderMainContent())
	s.WriteString(m.renderHelp())

	return lipgloss.NewStyle().Margin(1, 2).Render(s.String())
}

// Close closes the underlying BoltDB database handle.
func (m *Model) Close() {
	if m.db != nil {
		_ = m.db.Close()
	}
}

// ShortHelp returns keybindings to be shown in the short help view.
func (k KeyMap) ShortHelp() []key.Binding {
	return []key.Binding{
		k.Up, k.Down, k.Enter, k.ParentBucket,
		k.NewTab, k.NewSubBucket, k.New,
		k.Edit, k.EditBucket, k.Delete, k.DeleteBucket,
		k.PrevPage, k.NextPage, k.Settings, k.Help, k.Quit,
	}
}

// FullHelp returns keybindings for the expanded help view.
func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Enter, k.ParentBucket, k.Esc},
		{k.NewTab, k.NewSubBucket, k.New, k.Edit, k.EditBucket, k.Delete, k.DeleteBucket},
		{k.PrevTab, k.NextTab, k.PrevPage, k.NextPage, k.Settings},
		{k.SaveValue, k.Help, k.Quit},
	}
}
