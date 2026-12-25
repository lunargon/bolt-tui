// Package tui implements the lazygit-inspired 3-pane Bubble Tea terminal user interface for bolt-tui.
package tui

import (
	"bytes"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/lunargon/bolt-tui/internal/decoder"
	"github.com/lunargon/bolt-tui/internal/store"
	"github.com/lunargon/bolt-tui/internal/tui/styles"
)

const (
	defaultPageSize = 100
	defaultWidth    = 120
	defaultHeight   = 32
)

// Options configures how the TUI opens and interacts with the database.
type Options struct {
	ReadOnly     bool
	Snapshot     bool
	AutoSnapshot bool
}

// Model holds the Bubble Tea application state for browsing and editing a BoltDB file.
type Model struct {
	db     store.Backend
	state  state
	focus  paneFocus
	styles styles.Styles
	keyMap KeyMap

	width           int
	height          int
	showBucketsPane bool
	showPreviewPane bool

	rootBuckets [][]byte
	activeTab   int
	bucketTop   int
	currentPath store.BucketPath
	entries     []store.Entry
	// entrySummaries caches DetectSummary for entries (same order). It is
	// computed once per page load: resizing, toggling panes or changing the
	// display mode rebuild the table rows without re-scanning every value.
	entrySummaries []string

	pageSize        int
	currentStartKey []byte
	nextCursor      []byte
	hasMore         bool
	pageHistory     [][]byte

	table           table.Model
	previewViewport viewport.Model
	previewHeader   string
	previewBody     string

	displayMode   decoder.Mode
	modeSelection int

	textInput     textinput.Model
	addKeyInput   textinput.Model
	addValInput   textinput.Model
	addKeyFocus   addKeyField
	valueArea     textarea.Model
	editMultiline bool
	editEncoding  decoder.Mode
	editAutoHex   bool

	// editOriginalRaw holds the value's bytes as read from the database when the
	// inline editor opened, and editInitialText what the widget showed at that
	// moment (after any Bubbles sanitizing). Together they let Enter skip the
	// write when nothing was actually changed.
	editOriginalRaw []byte
	editInitialText string
	editHint        string

	targetBucketPath     store.BucketPath
	originalBucketName   []byte
	editingCurrentBucket bool
	originalKeyName      []byte
	currentKey           []byte
	deleteKey            []byte
	deleteBucketPath     store.BucketPath
	deleteIsBucket       bool
	pendingSelectBucket  []byte

	err           error
	toastMsg      string
	toastIsErr    bool
	toastSeq      int
	toastDuration time.Duration
}

// New opens a BoltDB database in safe read-only mode with automatic CoW snapshot fallback.
func New(dbPath string) (*Model, error) {
	return NewWithOptions(dbPath, Options{ReadOnly: true, AutoSnapshot: true})
}

// NewWithOptions opens a BoltDB database with the provided options.
func NewWithOptions(dbPath string, opts Options) (*Model, error) {
	db, err := store.Open(dbPath, store.OpenOptions{
		ReadOnly:     opts.ReadOnly,
		Snapshot:     opts.Snapshot,
		AutoSnapshot: opts.AutoSnapshot,
	})
	if err != nil {
		return nil, err
	}
	return NewWithBackend(db), nil
}

// NewWithBackend constructs a TUI Model backed by an already-open store.Backend.
func NewWithBackend(db store.Backend) *Model {

	s := styles.DefaultStyles()

	tbl := table.New(
		table.WithColumns([]table.Column{
			{Title: "Key", Width: 24},
			{Title: "Type / Size", Width: 18},
		}),
		table.WithRows([]table.Row{}),
		table.WithFocused(true),
		table.WithHeight(18),
	)

	ti := textinput.New()
	ti.Placeholder = "Enter value..."
	ti.CharLimit = 0

	aki := textinput.New()
	aki.Placeholder = "Key name..."
	aki.CharLimit = 0

	avi := textinput.New()
	avi.Placeholder = "Value (optional, Alt+Enter for multiline)..."
	avi.CharLimit = 0

	ta := textarea.New()
	ta.Placeholder = "Enter value..."
	ta.CharLimit = 0
	ta.ShowLineNumbers = true
	// Universal Enter = Save: reserve newline insertion for Alt+Enter / Ctrl+J.
	ta.KeyMap.InsertNewline = key.NewBinding(
		key.WithKeys("alt+enter", "ctrl+j"),
		key.WithHelp("alt+enter", "insert newline"),
	)
	ta.SetWidth(72)
	ta.SetHeight(10)

	vp := viewport.New(40, 18)

	m := &Model{
		db:              db,
		state:           stateBrowse,
		focus:           focusKeys,
		styles:          s,
		keyMap:          DefaultKeyMap(),
		width:           defaultWidth,
		height:          defaultHeight,
		showBucketsPane: true,
		showPreviewPane: true,
		pageSize:        defaultPageSize,
		table:           tbl,
		previewViewport: vp,
		displayMode:     decoder.ModeAuto,
		textInput:       ti,
		addKeyInput:     aki,
		addValInput:     avi,
		valueArea:       ta,
		toastDuration:   3 * time.Second,
	}

	m.applyLayout()
	m.applyTableStyles()
	m.syncPreview()

	if snap, ok := db.(*store.SnapshotDB); ok {
		if snap.AutoFallback() {
			m.toastMsg = "Live file locked — opened CoW snapshot (Ctrl+R to refresh)"
		} else {
			m.toastMsg = "Opened read-only snapshot (Ctrl+R to refresh)"
		}
		m.toastIsErr = false
	}

	return m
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

type clearToastMsg struct {
	seq int
}

type editorFinishedMsg struct {
	tmpPath  string
	path     store.BucketPath
	key      []byte
	encoding decoder.Mode
	err      error

	// originalText is what was written to the temp file and originalRaw the
	// value's bytes at that time, used to detect a save without changes.
	originalText string
	originalRaw  []byte
}

func (m *Model) setToast(msg string, isErr bool) tea.Cmd {
	m.toastSeq++
	seq := m.toastSeq
	m.toastMsg = msg
	m.toastIsErr = isErr
	if m.toastDuration <= 0 {
		return nil
	}
	return tea.Tick(m.toastDuration, func(_ time.Time) tea.Msg {
		return clearToastMsg{seq: seq}
	})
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

func (m *Model) applyTableStyles() {
	sel := m.styles.SelectedBlurred
	if m.focus == focusKeys {
		sel = m.styles.SelectedFocused
	}
	m.table.SetStyles(table.Styles{
		Header:   m.styles.TableHeader,
		Cell:     m.styles.Cell,
		Selected: sel,
	})
}

func (m *Model) buildTableRows(entries []store.Entry) []table.Row {
	rows := make([]table.Row, len(entries))
	for i, e := range entries {
		keyLabel := decoder.FormatKeyLabel(e.Key, e.IsBucket)
		var summary string
		if i < len(m.entrySummaries) {
			summary = m.entrySummaries[i]
		} else {
			summary = decoder.DetectSummary(e.Value, e.IsBucket)
		}
		if m.showPreviewPane {
			rows[i] = table.Row{keyLabel, summary}
		} else {
			rows[i] = table.Row{keyLabel, summary, decoder.FormatTablePreview(e.Value, e.IsBucket, m.displayMode)}
		}
	}
	return rows
}

func (m *Model) syncPreview() {
	if len(m.currentPath) == 0 {
		m.previewHeader = ""
		m.previewBody = "No bucket selected.\n\nPress 'a' to create a root bucket."
		m.previewViewport.SetContent(m.previewBody)
		m.previewViewport.GotoTop()
		return
	}

	entry, ok := m.selectedEntry()
	if !ok {
		m.previewHeader = decoder.FormatBucketPath(m.currentPath)
		m.previewBody = "Bucket is empty.\n\nPress 'a' to add a key+value, or 'n' to create a sub-bucket."
		m.previewViewport.SetContent(m.previewBody)
		m.previewViewport.GotoTop()
		return
	}

	hdr, body := decoder.FormatPreview(entry.Value, entry.IsBucket, m.displayMode)
	m.previewHeader = hdr
	m.previewBody = body
	m.previewViewport.SetContent(wrapPreviewLines(body, max(16, m.previewViewport.Width)))
	m.previewViewport.GotoTop()
}

func (m *Model) applyLayout() {
	if m.width <= 0 {
		m.width = defaultWidth
	}
	if m.height <= 0 {
		m.height = defaultHeight
	}

	_, keysW, prevW, topH, botH := m.computePaneDimensions()
	keysInnerW := max(20, keysW-2)
	keysInnerH := max(4, topH-3) // minus 2 border lines + 1 header line inside pane

	m.table.SetWidth(keysInnerW)
	m.table.SetHeight(max(3, keysInnerH-1))

	prevCursor := m.table.Cursor()
	m.table.SetRows(nil)

	if m.showPreviewPane {
		avail := max(16, keysInnerW-4)
		keyW := max(10, avail*56/100)
		typeW := max(8, avail-keyW)
		m.table.SetColumns([]table.Column{
			{Title: "Key", Width: keyW},
			{Title: "Type / Size", Width: typeW},
		})
	} else {
		avail := max(24, keysInnerW-6)
		keyW := max(10, avail*30/100)
		typeW := max(12, avail*22/100)
		valW := max(10, avail-keyW-typeW)
		m.table.SetColumns([]table.Column{
			{Title: "Key", Width: keyW},
			{Title: "Type / Size", Width: typeW},
			{Title: "Value", Width: valW},
		})
	}

	prevPaneH := topH
	if botH > 0 {
		prevPaneH = botH
	}
	prevInnerW := max(16, prevW-4)
	prevInnerH := max(3, prevPaneH-5)
	m.previewViewport.Width = prevInnerW
	m.previewViewport.Height = prevInnerH

	modalW := min(88, max(36, m.width-12))
	modalInputW := max(24, modalW-8)
	m.textInput.Width = modalInputW
	m.addKeyInput.Width = modalInputW
	m.addValInput.Width = modalInputW
	m.valueArea.SetWidth(modalInputW)
	m.valueArea.SetHeight(min(14, max(5, m.height-14)))

	if len(m.entries) > 0 {
		rows := m.buildTableRows(m.entries)
		m.table.SetRows(rows)
		if prevCursor >= 0 && prevCursor < len(rows) {
			m.table.SetCursor(prevCursor)
		}
		m.syncPreview()
	}
}

func (m *Model) computePaneDimensions() (bucketsW, keysW, previewW, topH, botH int) {
	bodyH := max(8, m.height-3)

	if m.width >= 85 {
		topH = bodyH
		botH = 0

		switch {
		case m.showBucketsPane && m.showPreviewPane:
			bucketsW = min(26, max(18, m.width*20/100))
			keysW = min(56, max(28, m.width*38/100))
			previewW = max(24, m.width-bucketsW-keysW)
		case !m.showBucketsPane && m.showPreviewPane:
			keysW = max(28, m.width*46/100)
			previewW = max(24, m.width-keysW)
		case m.showBucketsPane && !m.showPreviewPane:
			bucketsW = min(28, max(18, m.width*22/100))
			keysW = max(30, m.width-bucketsW)
		default:
			keysW = m.width
		}
		return
	}

	// Narrow terminal: stack [1]+[2] over [3] when Preview is visible.
	if m.showPreviewPane {
		topH = max(6, bodyH/2)
		botH = max(6, bodyH-topH)
		previewW = m.width
	} else {
		topH = bodyH
		botH = 0
	}

	if m.showBucketsPane {
		bucketsW = min(22, max(14, m.width*30/100))
		keysW = max(20, m.width-bucketsW)
	} else {
		keysW = m.width
	}
	return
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
	case clearToastMsg:
		if msg.seq == m.toastSeq {
			m.toastMsg = ""
			m.toastIsErr = false
		}
		return m, nil
	case refreshedMsg:
		return m.handleRefreshed(msg)
	case editorFinishedMsg:
		return m.handleEditorFinished(msg)
	case error:
		m.err = msg
		return m, m.setToast(msg.Error(), true)
	}

	if msg, ok := msg.(tea.KeyMsg); ok {
		if cmd, handled := m.handleGlobalKeys(msg); handled {
			return m, cmd
		}

		switch m.state {
		case stateBrowse:
			return m.handleBrowseState(msg)
		case stateAddBucket:
			return m.handleAddBucketState(msg)
		case stateAddSubBucket:
			return m.handleAddSubBucketState(msg)
		case stateAddKey:
			return m.handleAddKeyState(msg)
		case stateEditValue:
			return m.handleEditValueState(msg)
		case stateRenameBucket:
			return m.handleRenameBucketState(msg)
		case stateRenameKey:
			return m.handleRenameKeyState(msg)
		case stateConfirmDelete:
			return m.handleConfirmDeleteState(msg)
		case stateModeSelect:
			return m.handleModeSelectState(msg)
		case stateHelp:
			return m.handleHelpState(msg)
		}
	}

	var cmd tea.Cmd
	switch m.state {
	case stateBrowse:
		switch m.focus {
		case focusKeys:
			prev := m.table.Cursor()
			m.table, cmd = m.table.Update(msg)
			if m.table.Cursor() != prev {
				m.syncPreview()
			}
		case focusPreview:
			m.previewViewport, cmd = m.previewViewport.Update(msg)
		}
	case stateAddBucket, stateAddSubBucket, stateRenameBucket, stateRenameKey:
		m.textInput, cmd = m.textInput.Update(msg)
	case stateAddKey:
		if m.addKeyFocus == addFieldKey {
			m.addKeyInput, cmd = m.addKeyInput.Update(msg)
		} else if m.editMultiline {
			m.valueArea, cmd = m.valueArea.Update(msg)
		} else {
			m.addValInput, cmd = m.addValInput.Update(msg)
		}
	case stateEditValue:
		if m.editMultiline {
			m.valueArea, cmd = m.valueArea.Update(msg)
		} else {
			m.textInput, cmd = m.textInput.Update(msg)
		}
	}

	return m, cmd
}

// View renders the 3-pane TUI workspace or active modal overlay.
func (m *Model) View() string {
	return m.renderLayout()
}

// Close closes the underlying BoltDB database handle.
func (m *Model) Close() {
	if m.db != nil {
		_ = m.db.Close()
	}
}
