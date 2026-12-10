package tui

import (
	"bytes"
	"errors"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/lunargon/bolt-tui/internal/store"
)

func (m *Model) isTypingState() bool {
	switch m.state {
	case stateCreateBucket, stateCreateSubBucket, stateCreateKey, stateEditBucket, stateEditKey, stateEditValue:
		return true
	default:
		return false
	}
}

func (m *Model) requireWritable() bool {
	if m.db.IsReadOnly() {
		m.err = errors.New("database is opened in read-only mode")
		return false
	}
	return true
}

// handleGlobalKeys handles keys that work across states.
func (m *Model) handleGlobalKeys(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.keyMap.Quit):
		m.Close()
		return tea.Quit, true
	case key.Matches(msg, m.keyMap.Help):
		if !m.isTypingState() {
			m.showHelp = !m.showHelp
			return nil, true
		}
	case key.Matches(msg, m.keyMap.Esc):
		m.err = nil
		if m.state != stateBuckets {
			m.textInput.Blur()
			m.valueArea.Blur()
			m.state = stateBuckets
			return nil, true
		}
		if len(m.currentPath) > 1 {
			m.currentPath = m.currentPath[:len(m.currentPath)-1]
			m.resetPagination()
			return m.loadEntries(m.currentPath, nil), true
		}
	}
	return nil, false
}

// handleBucketsState handles the main buckets and entries table view.
func (m *Model) handleBucketsState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keyMap.NewTab):
		if !m.requireWritable() {
			return m, nil
		}
		m.err = nil
		m.editEncoding = m.displayMode
		m.editAutoHex = false
		m.state = stateCreateBucket
		m.textInput.SetValue("")
		m.textInput.Focus()
		return m, textinput.Blink

	case key.Matches(msg, m.keyMap.NewSubBucket):
		if len(m.currentPath) == 0 || !m.requireWritable() {
			return m, nil
		}
		m.err = nil
		m.editEncoding = m.displayMode
		m.editAutoHex = false
		m.targetBucketPath = m.currentPath.Clone()
		m.state = stateCreateSubBucket
		m.textInput.SetValue("")
		m.textInput.Focus()
		return m, textinput.Blink

	case key.Matches(msg, m.keyMap.New):
		if len(m.currentPath) == 0 || !m.requireWritable() {
			return m, nil
		}
		m.err = nil
		m.editEncoding = m.displayMode
		m.editAutoHex = false
		m.state = stateCreateKey
		m.textInput.SetValue("")
		m.textInput.Focus()
		return m, textinput.Blink

	case key.Matches(msg, m.keyMap.Settings):
		m.err = nil
		m.state = stateSettings
		m.settingsSelection = int(m.displayMode)
		return m, nil

	case key.Matches(msg, m.keyMap.Edit):
		if len(m.currentPath) == 0 || !m.requireWritable() {
			return m, nil
		}
		entry, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		m.err = nil
		if entry.IsBucket {
			m.targetBucketPath = m.currentPath.Clone()
			m.originalBucketName = bytes.Clone(entry.Key)
			m.editingCurrentBucket = false
			text, usedMode, autoHex := encodeForEditor(entry.Key, m.displayMode, false)
			m.editEncoding = usedMode
			m.editAutoHex = autoHex
			m.textInput.SetValue(text)
			m.textInput.Focus()
			m.state = stateEditBucket
			return m, textinput.Blink
		}
		m.originalKeyName = bytes.Clone(entry.Key)
		m.currentKey = bytes.Clone(entry.Key)
		text, usedMode, autoHex := encodeForEditor(entry.Key, m.displayMode, false)
		m.editEncoding = usedMode
		m.editAutoHex = autoHex
		m.textInput.SetValue(text)
		m.textInput.Focus()
		m.state = stateEditKey
		return m, textinput.Blink

	case key.Matches(msg, m.keyMap.EditBucket):
		if len(m.currentPath) == 0 || !m.requireWritable() {
			return m, nil
		}
		m.err = nil
		if len(m.currentPath) == 1 {
			m.targetBucketPath = nil
		} else {
			m.targetBucketPath = m.currentPath[:len(m.currentPath)-1].Clone()
		}
		m.originalBucketName = bytes.Clone(m.currentPath[len(m.currentPath)-1])
		m.editingCurrentBucket = true
		text, usedMode, autoHex := encodeForEditor(m.originalBucketName, m.displayMode, false)
		m.editEncoding = usedMode
		m.editAutoHex = autoHex
		m.textInput.SetValue(text)
		m.textInput.Focus()
		m.state = stateEditBucket
		return m, textinput.Blink

	case key.Matches(msg, m.keyMap.Delete):
		if len(m.currentPath) == 0 || !m.requireWritable() {
			return m, nil
		}
		entry, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		m.err = nil
		if entry.IsBucket {
			m.deleteBucketPath = append(m.currentPath.Clone(), bytes.Clone(entry.Key))
			m.state = stateConfirmDeleteBucket
			return m, nil
		}
		m.deleteKey = bytes.Clone(entry.Key)
		m.state = stateConfirmDelete
		return m, nil

	case key.Matches(msg, m.keyMap.DeleteBucket):
		if len(m.currentPath) == 0 || !m.requireWritable() {
			return m, nil
		}
		m.err = nil
		m.deleteBucketPath = m.currentPath.Clone()
		m.state = stateConfirmDeleteBucket
		return m, nil

	case key.Matches(msg, m.keyMap.PrevTab):
		if len(m.rootBuckets) > 0 {
			m.err = nil
			m.activeTab = max(0, m.activeTab-1)
			m.currentPath = store.BucketPath{bytes.Clone(m.rootBuckets[m.activeTab])}
			m.resetPagination()
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, nil)
		}

	case key.Matches(msg, m.keyMap.NextTab):
		if len(m.rootBuckets) > 0 {
			m.err = nil
			m.activeTab = min(len(m.rootBuckets)-1, m.activeTab+1)
			m.currentPath = store.BucketPath{bytes.Clone(m.rootBuckets[m.activeTab])}
			m.resetPagination()
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, nil)
		}

	case key.Matches(msg, m.keyMap.ParentBucket):
		if len(m.currentPath) > 1 {
			m.err = nil
			m.currentPath = m.currentPath[:len(m.currentPath)-1]
			m.resetPagination()
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, nil)
		}

	case key.Matches(msg, m.keyMap.NextPage):
		if len(m.currentPath) > 0 && m.hasMore && len(m.nextCursor) > 0 {
			m.err = nil
			m.pageHistory = append(m.pageHistory, bytes.Clone(m.currentStartKey))
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, m.nextCursor)
		}

	case key.Matches(msg, m.keyMap.PrevPage):
		if len(m.currentPath) > 0 && len(m.pageHistory) > 0 {
			m.err = nil
			prevStart := m.pageHistory[len(m.pageHistory)-1]
			m.pageHistory = m.pageHistory[:len(m.pageHistory)-1]
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, prevStart)
		}

	case key.Matches(msg, m.keyMap.Enter):
		if len(m.currentPath) == 0 {
			return m, nil
		}
		entry, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		m.err = nil
		if entry.IsBucket {
			m.currentPath = append(m.currentPath, bytes.Clone(entry.Key))
			m.resetPagination()
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, nil)
		}

		value, err := m.db.GetValue(m.currentPath, entry.Key)
		if err != nil {
			m.err = err
			return m, nil
		}
		text, usedMode, autoHex := encodeForEditor(value, m.displayMode, true)
		m.currentKey = bytes.Clone(entry.Key)
		m.editEncoding = usedMode
		m.editAutoHex = autoHex
		if m.db.IsReadOnly() {
			m.valueViewport.SetContent(text)
			m.valueViewport.GotoTop()
			m.state = stateViewValue
			return m, nil
		}
		m.valueArea.SetValue(text)
		m.valueArea.Focus()
		m.state = stateEditValue
		return m, textarea.Blink
	}

	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

func (m *Model) handleCreateBucketState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.Enter) {
		rawName, err := decodeFromEditor(m.textInput.Value(), m.editEncoding)
		if err != nil {
			m.err = err
			return m, nil
		}
		if len(rawName) == 0 {
			m.err = errors.New("bucket name cannot be empty")
			return m, nil
		}
		if err := m.db.CreateBucket(nil, rawName); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.pendingSelectBucket = bytes.Clone(rawName)
		m.resetPagination()
		m.textInput.Blur()
		m.state = stateBuckets
		return m, m.loadBuckets
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) handleCreateSubBucketState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.Enter) {
		rawName, err := decodeFromEditor(m.textInput.Value(), m.editEncoding)
		if err != nil {
			m.err = err
			return m, nil
		}
		if len(rawName) == 0 {
			m.err = errors.New("sub-bucket name cannot be empty")
			return m, nil
		}
		if err := m.db.CreateBucket(m.targetBucketPath, rawName); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.textInput.Blur()
		m.state = stateBuckets
		return m, m.loadEntries(m.currentPath, m.currentStartKey)
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) handleCreateKeyState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.Enter) {
		if len(m.currentPath) == 0 {
			return m, nil
		}
		rawKey, err := decodeFromEditor(m.textInput.Value(), m.editEncoding)
		if err != nil {
			m.err = err
			return m, nil
		}
		if len(rawKey) == 0 {
			m.err = errors.New("key cannot be empty")
			return m, nil
		}
		if err := m.db.PutValue(m.currentPath, rawKey, []byte{}); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.textInput.Blur()
		m.state = stateBuckets
		return m, m.loadEntries(m.currentPath, m.currentStartKey)
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) handleEditBucketState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.Enter) {
		newName, err := decodeFromEditor(m.textInput.Value(), m.editEncoding)
		if err != nil {
			m.err = err
			return m, nil
		}
		if len(newName) == 0 {
			m.err = errors.New("bucket name cannot be empty")
			return m, nil
		}
		if bytes.Equal(newName, m.originalBucketName) {
			m.err = nil
			m.textInput.Blur()
			m.state = stateBuckets
			return m, nil
		}
		if err := m.db.RenameBucket(m.targetBucketPath, m.originalBucketName, newName); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.textInput.Blur()
		m.state = stateBuckets
		if len(m.targetBucketPath) == 0 {
			m.pendingSelectBucket = bytes.Clone(newName)
			m.currentPath = nil
			m.resetPagination()
			return m, m.loadBuckets
		}
		if m.editingCurrentBucket && len(m.currentPath) > 0 {
			m.currentPath[len(m.currentPath)-1] = bytes.Clone(newName)
		}
		return m, m.loadEntries(m.currentPath, m.currentStartKey)
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) handleEditKeyState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.Enter) {
		newKey, err := decodeFromEditor(m.textInput.Value(), m.editEncoding)
		if err != nil {
			m.err = err
			return m, nil
		}
		if len(newKey) == 0 {
			m.err = errors.New("key cannot be empty")
			return m, nil
		}
		if bytes.Equal(newKey, m.originalKeyName) {
			m.err = nil
			m.textInput.Blur()
			m.state = stateBuckets
			return m, nil
		}
		if err := m.db.RenameKey(m.currentPath, m.originalKeyName, newKey); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.textInput.Blur()
		m.state = stateBuckets
		return m, m.loadEntries(m.currentPath, m.currentStartKey)
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) handleEditValueState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.SaveValue) {
		decoded, err := decodeFromEditor(m.valueArea.Value(), m.editEncoding)
		if err != nil {
			m.err = err
			return m, nil
		}
		if err := m.db.PutValue(m.currentPath, m.currentKey, decoded); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.valueArea.Blur()
		m.state = stateBuckets
		return m, m.loadEntries(m.currentPath, m.currentStartKey)
	}

	var cmd tea.Cmd
	m.valueArea, cmd = m.valueArea.Update(msg)
	return m, cmd
}

func (m *Model) handleViewValueState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.valueViewport, cmd = m.valueViewport.Update(msg)
	return m, cmd
}

func (m *Model) handleConfirmDeleteState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.Enter) {
		if err := m.db.DeleteValue(m.currentPath, m.deleteKey); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.deleteKey = nil
		m.state = stateBuckets
		return m, m.loadEntries(m.currentPath, m.currentStartKey)
	}
	return m, nil
}

func (m *Model) handleConfirmDeleteBucketState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.Enter) {
		if err := m.db.DeleteBucket(m.deleteBucketPath); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		deletedPath := m.deleteBucketPath
		m.deleteBucketPath = nil
		m.state = stateBuckets

		if len(deletedPath) == 1 {
			m.currentPath = nil
			m.resetPagination()
			if m.activeTab >= len(m.rootBuckets)-1 {
				m.activeTab = max(0, len(m.rootBuckets)-2)
			}
			return m, m.loadBuckets
		}

		if pathsEqual(deletedPath, m.currentPath) {
			m.currentPath = m.currentPath[:len(m.currentPath)-1]
			m.resetPagination()
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, nil)
		}

		return m, m.loadEntries(m.currentPath, m.currentStartKey)
	}
	return m, nil
}

func (m *Model) handleWindowResize(msg tea.WindowSizeMsg) (tea.Model, tea.Cmd) {
	m.width = msg.Width
	m.height = msg.Height

	tblWidth := max(20, msg.Width-6)
	tblHeight := max(5, msg.Height-12)
	m.table.SetWidth(tblWidth)
	m.table.SetHeight(tblHeight)

	avail := max(30, msg.Width-12)
	keyWidth := min(48, max(18, avail*35/100))
	valWidth := max(20, avail-keyWidth)
	m.table.SetColumns([]table.Column{
		{Title: "Key", Width: keyWidth},
		{Title: "Value", Width: valWidth},
	})

	editorWidth := max(30, msg.Width-8)
	editorHeight := max(6, msg.Height-12)
	m.valueArea.SetWidth(editorWidth)
	m.valueArea.SetHeight(editorHeight)
	m.valueViewport.Width = editorWidth
	m.valueViewport.Height = editorHeight

	return m, nil
}

func (m *Model) handleBucketsLoaded(msg bucketsLoadedMsg) (tea.Model, tea.Cmd) {
	m.rootBuckets = msg.buckets
	if len(m.rootBuckets) == 0 {
		m.activeTab = 0
		m.currentPath = nil
		m.entries = nil
		m.resetPagination()
		m.table.SetRows([]table.Row{})
		return m, nil
	}

	if len(m.pendingSelectBucket) > 0 {
		for i, bucket := range m.rootBuckets {
			if bytes.Equal(bucket, m.pendingSelectBucket) {
				m.activeTab = i
				m.currentPath = store.BucketPath{bytes.Clone(bucket)}
				break
			}
		}
		m.pendingSelectBucket = nil
	}

	if len(m.currentPath) > 0 {
		found := false
		for i, bucket := range m.rootBuckets {
			if bytes.Equal(bucket, m.currentPath[0]) {
				m.activeTab = i
				found = true
				break
			}
		}
		if !found {
			m.activeTab = min(m.activeTab, len(m.rootBuckets)-1)
			m.currentPath = store.BucketPath{bytes.Clone(m.rootBuckets[m.activeTab])}
			m.resetPagination()
		}
	} else {
		if m.activeTab >= len(m.rootBuckets) {
			m.activeTab = len(m.rootBuckets) - 1
		}
		if m.activeTab < 0 {
			m.activeTab = 0
		}
		m.currentPath = store.BucketPath{bytes.Clone(m.rootBuckets[m.activeTab])}
		m.resetPagination()
	}

	return m, m.loadEntries(m.currentPath, m.currentStartKey)
}

func (m *Model) handleEntriesLoaded(msg entriesLoadedMsg) (tea.Model, tea.Cmd) {
	if !pathsEqual(msg.path, m.currentPath) {
		return m, nil
	}

	if len(msg.page.Entries) == 0 && len(m.pageHistory) > 0 {
		prevStart := m.pageHistory[len(m.pageHistory)-1]
		m.pageHistory = m.pageHistory[:len(m.pageHistory)-1]
		return m, m.loadEntries(m.currentPath, prevStart)
	}

	m.entries = msg.page.Entries
	m.currentStartKey = bytes.Clone(msg.startKey)
	m.nextCursor = bytes.Clone(msg.page.NextCursor)
	m.hasMore = msg.page.HasMore

	rows := m.buildTableRows(m.entries)
	m.table.SetRows(rows)
	if len(rows) > 0 && m.table.Cursor() >= len(rows) {
		m.table.SetCursor(len(rows) - 1)
	}
	return m, nil
}

func (m *Model) handleSettingsState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keyMap.Up):
		if m.settingsSelection > 0 {
			m.settingsSelection--
		}
		return m, nil
	case key.Matches(msg, m.keyMap.Down):
		if m.settingsSelection < 3 {
			m.settingsSelection++
		}
		return m, nil
	case key.Matches(msg, m.keyMap.Enter):
		m.displayMode = DisplayMode(m.settingsSelection)
		m.state = stateBuckets
		m.textInput.Blur()
		if len(m.currentPath) > 0 {
			m.table.SetRows(m.buildTableRows(m.entries))
		}
		return m, nil
	}
	return m, nil
}
