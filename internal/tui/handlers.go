package tui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/lunargon/bolt-tui/internal/decoder"
	"github.com/lunargon/bolt-tui/internal/store"
)

func editModeFor(display decoder.Mode) decoder.Mode {
	if display == decoder.ModeAuto {
		return decoder.ModeString
	}
	return display
}

func (m *Model) requireWritable() (tea.Cmd, bool) {
	if m.db.IsReadOnly() {
		var msg string
		switch m.db.Mode() {
		case store.ModeSnapshot:
			msg = "snapshot is read-only (press Ctrl+R to refresh)"
		case store.ModeRemote:
			msg = "read-only live connection (pass --write / -w if server allows writes)"
		default:
			msg = "read-only mode (re-open with --write / -w to edit)"
		}
		err := errors.New(msg)
		m.err = err
		return m.setToast(err.Error(), true), false
	}
	return nil, true
}

type refreshedMsg struct {
	err error
}

func (m *Model) refreshBackend() tea.Cmd {
	return func() tea.Msg {
		return refreshedMsg{err: m.db.Refresh()}
	}
}

func (m *Model) handleRefreshed(msg refreshedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.err = msg.err
		return m, m.setToast("refresh failed: "+msg.err.Error(), true)
	}
	m.err = nil
	label := "✓ Reloaded"
	switch m.db.Mode() {
	case store.ModeSnapshot:
		label = "✓ Snapshot refreshed"
	case store.ModeRemote:
		label = "✓ Live view refreshed"
	}
	return m, tea.Batch(m.loadBuckets, m.setToast(label, false))
}

func (m *Model) setFocus(f paneFocus) {
	m.focus = f
	if f == focusBuckets {
		m.showBucketsPane = true
	}
	if f == focusPreview {
		m.showPreviewPane = true
	}
	m.applyLayout()
	m.applyTableStyles()
}

func (m *Model) cycleFocus(delta int) {
	var visible []paneFocus
	if m.showBucketsPane {
		visible = append(visible, focusBuckets)
	}
	visible = append(visible, focusKeys)
	if m.showPreviewPane {
		visible = append(visible, focusPreview)
	}

	cur := 0
	for i, p := range visible {
		if p == m.focus {
			cur = i
			break
		}
	}
	next := visible[(cur+delta+len(visible))%len(visible)]
	m.setFocus(next)
}

func (m *Model) selectRootBucket(idx int) tea.Cmd {
	if len(m.rootBuckets) == 0 {
		return nil
	}
	idx = max(0, min(len(m.rootBuckets)-1, idx))
	m.activeTab = idx
	m.currentPath = store.BucketPath{bytes.Clone(m.rootBuckets[idx])}
	m.resetPagination()
	m.table.GotoTop()
	return m.loadEntries(m.currentPath, nil)
}

func (m *Model) handleGlobalKeys(msg tea.KeyMsg) (tea.Cmd, bool) {
	if msg.String() == "ctrl+c" {
		m.Close()
		return tea.Quit, true
	}

	if m.state == stateHelp {
		if key.Matches(msg, m.keyMap.Help) || key.Matches(msg, m.keyMap.Esc) || msg.String() == "q" || key.Matches(msg, m.keyMap.Enter) {
			m.state = stateBrowse
			return nil, true
		}
		return nil, true
	}

	if key.Matches(msg, m.keyMap.Esc) {
		m.err = nil
		if m.state != stateBrowse {
			m.textInput.Blur()
			m.addKeyInput.Blur()
			m.addValInput.Blur()
			m.valueArea.Blur()
			m.editMultiline = false
			m.state = stateBrowse
			return nil, true
		}
		if m.focus == focusPreview {
			m.setFocus(focusKeys)
			return nil, true
		}
		if len(m.currentPath) > 1 {
			m.currentPath = m.currentPath[:len(m.currentPath)-1]
			m.resetPagination()
			m.table.GotoTop()
			return m.loadEntries(m.currentPath, nil), true
		}
		return nil, true
	}

	return nil, false
}

func (m *Model) handleBrowseState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keyMap.Quit):
		m.Close()
		return m, tea.Quit

	case key.Matches(msg, m.keyMap.Help):
		m.state = stateHelp
		return m, nil

	case key.Matches(msg, m.keyMap.Pane1):
		m.setFocus(focusBuckets)
		return m, nil

	case key.Matches(msg, m.keyMap.Pane2):
		m.setFocus(focusKeys)
		return m, nil

	case key.Matches(msg, m.keyMap.Pane3):
		m.setFocus(focusPreview)
		return m, nil

	case key.Matches(msg, m.keyMap.NextPane):
		m.cycleFocus(1)
		return m, nil

	case key.Matches(msg, m.keyMap.PrevPane):
		m.cycleFocus(-1)
		return m, nil

	case key.Matches(msg, m.keyMap.ToggleBucket):
		m.showBucketsPane = !m.showBucketsPane
		if !m.showBucketsPane && m.focus == focusBuckets {
			m.focus = focusKeys
		}
		m.applyLayout()
		m.applyTableStyles()
		return m, nil

	case key.Matches(msg, m.keyMap.TogglePrev):
		m.showPreviewPane = !m.showPreviewPane
		if !m.showPreviewPane && m.focus == focusPreview {
			m.focus = focusKeys
		}
		m.applyLayout()
		m.applyTableStyles()
		return m, nil

	case key.Matches(msg, m.keyMap.CycleMode):
		m.displayMode = m.displayMode.Next()
		m.table.SetRows(m.buildTableRows(m.entries))
		m.syncPreview()
		return m, m.setToast("Mode: "+m.displayMode.String(), false)

	case key.Matches(msg, m.keyMap.Refresh):
		return m, m.refreshBackend()

	case key.Matches(msg, m.keyMap.SelectMode):
		modes := decoder.AllModes()
		m.modeSelection = 0
		for i, md := range modes {
			if md == m.displayMode {
				m.modeSelection = i
				break
			}
		}
		m.state = stateModeSelect
		return m, nil

	case key.Matches(msg, m.keyMap.Add):
		if cmd, ok := m.requireWritable(); !ok {
			return m, cmd
		}
		m.err = nil
		m.editEncoding = editModeFor(m.displayMode)
		m.editAutoHex = false
		if m.focus == focusBuckets || len(m.rootBuckets) == 0 {
			m.textInput.SetValue("")
			m.textInput.Placeholder = "Root bucket name..."
			m.textInput.Focus()
			m.state = stateAddBucket
			return m, textinput.Blink
		}
		m.addKeyInput.SetValue("")
		m.addValInput.SetValue("")
		m.valueArea.SetValue("")
		m.addKeyFocus = addFieldKey
		m.editMultiline = false
		m.addKeyInput.Focus()
		m.addValInput.Blur()
		m.valueArea.Blur()
		m.state = stateAddKey
		return m, textinput.Blink

	case key.Matches(msg, m.keyMap.NewSubBucket):
		if cmd, ok := m.requireWritable(); !ok {
			return m, cmd
		}
		m.err = nil
		m.editEncoding = editModeFor(m.displayMode)
		m.editAutoHex = false
		if len(m.currentPath) == 0 {
			m.textInput.SetValue("")
			m.textInput.Placeholder = "Root bucket name..."
			m.textInput.Focus()
			m.state = stateAddBucket
			return m, textinput.Blink
		}
		m.targetBucketPath = m.currentPath.Clone()
		m.textInput.SetValue("")
		m.textInput.Placeholder = "Sub-bucket name..."
		m.textInput.Focus()
		m.state = stateAddSubBucket
		return m, textinput.Blink

	case key.Matches(msg, m.keyMap.Edit):
		if cmd, ok := m.requireWritable(); !ok {
			return m, cmd
		}
		if len(m.currentPath) == 0 {
			return m, nil
		}
		entry, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		if entry.IsBucket {
			m.currentPath = append(m.currentPath, bytes.Clone(entry.Key))
			m.resetPagination()
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, nil)
		}
		return m.openValueEditor(entry)

	case key.Matches(msg, m.keyMap.ExtEditor):
		if cmd, ok := m.requireWritable(); !ok {
			return m, cmd
		}
		if len(m.currentPath) == 0 {
			return m, nil
		}
		entry, ok := m.selectedEntry()
		if !ok || entry.IsBucket {
			return m, nil
		}
		return m, m.launchExternalEditor(entry)

	case key.Matches(msg, m.keyMap.Rename):
		if cmd, ok := m.requireWritable(); !ok {
			return m, cmd
		}
		if m.focus == focusBuckets {
			if len(m.rootBuckets) == 0 {
				return m, nil
			}
			m.openRenameBucketModal(nil, m.rootBuckets[m.activeTab], true)
			return m, textinput.Blink
		}
		entry, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		if entry.IsBucket {
			m.openRenameBucketModal(m.currentPath.Clone(), entry.Key, false)
			return m, textinput.Blink
		}
		m.openRenameKeyModal(entry.Key)
		return m, textinput.Blink

	case key.Matches(msg, m.keyMap.RenameBucket):
		if cmd, ok := m.requireWritable(); !ok {
			return m, cmd
		}
		if len(m.currentPath) == 0 {
			return m, nil
		}
		var parent store.BucketPath
		if len(m.currentPath) > 1 {
			parent = m.currentPath[:len(m.currentPath)-1].Clone()
		}
		m.openRenameBucketModal(parent, m.currentPath[len(m.currentPath)-1], true)
		return m, textinput.Blink

	case key.Matches(msg, m.keyMap.Delete):
		if cmd, ok := m.requireWritable(); !ok {
			return m, cmd
		}
		if m.focus == focusBuckets {
			if len(m.rootBuckets) == 0 {
				return m, nil
			}
			m.err = nil
			m.deleteIsBucket = true
			m.deleteBucketPath = store.BucketPath{bytes.Clone(m.rootBuckets[m.activeTab])}
			m.state = stateConfirmDelete
			return m, nil
		}
		entry, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		m.err = nil
		if entry.IsBucket {
			m.deleteIsBucket = true
			m.deleteBucketPath = append(m.currentPath.Clone(), bytes.Clone(entry.Key))
			m.state = stateConfirmDelete
			return m, nil
		}
		m.deleteIsBucket = false
		m.deleteKey = bytes.Clone(entry.Key)
		m.state = stateConfirmDelete
		return m, nil

	case key.Matches(msg, m.keyMap.DeleteBucket):
		if cmd, ok := m.requireWritable(); !ok {
			return m, cmd
		}
		if len(m.currentPath) == 0 {
			return m, nil
		}
		m.err = nil
		m.deleteIsBucket = true
		m.deleteBucketPath = m.currentPath.Clone()
		m.state = stateConfirmDelete
		return m, nil

	case key.Matches(msg, m.keyMap.YankValue):
		return m, m.yankSelectedValue()

	case key.Matches(msg, m.keyMap.YankKey):
		return m, m.yankSelectedKey()

	case key.Matches(msg, m.keyMap.PrevPage):
		if len(m.currentPath) > 0 && len(m.pageHistory) > 0 {
			m.err = nil
			prevStart := m.pageHistory[len(m.pageHistory)-1]
			m.pageHistory = m.pageHistory[:len(m.pageHistory)-1]
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, prevStart)
		}
		return m, nil

	case key.Matches(msg, m.keyMap.NextPage):
		if len(m.currentPath) > 0 && m.hasMore && len(m.nextCursor) > 0 {
			m.err = nil
			m.pageHistory = append(m.pageHistory, bytes.Clone(m.currentStartKey))
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, m.nextCursor)
		}
		return m, nil
	}

	switch m.focus {
	case focusBuckets:
		return m.handleBucketsPaneNav(msg)
	case focusPreview:
		return m.handlePreviewPaneNav(msg)
	default:
		return m.handleKeysPaneNav(msg)
	}
}

func (m *Model) handleBucketsPaneNav(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keyMap.Down):
		if len(m.rootBuckets) > 0 && m.activeTab < len(m.rootBuckets)-1 {
			return m, m.selectRootBucket(m.activeTab + 1)
		}
	case key.Matches(msg, m.keyMap.Up):
		if len(m.rootBuckets) > 0 && m.activeTab > 0 {
			return m, m.selectRootBucket(m.activeTab - 1)
		}
	case key.Matches(msg, m.keyMap.Enter), key.Matches(msg, m.keyMap.Right):
		m.setFocus(focusKeys)
	}
	return m, nil
}

func (m *Model) handleKeysPaneNav(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keyMap.Back):
		if len(m.currentPath) > 1 {
			m.err = nil
			m.currentPath = m.currentPath[:len(m.currentPath)-1]
			m.resetPagination()
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, nil)
		}
		return m, nil

	case key.Matches(msg, m.keyMap.Left):
		if len(m.currentPath) > 1 {
			m.err = nil
			m.currentPath = m.currentPath[:len(m.currentPath)-1]
			m.resetPagination()
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, nil)
		}
		if m.showBucketsPane {
			m.setFocus(focusBuckets)
		}
		return m, nil

	case key.Matches(msg, m.keyMap.Right):
		if len(m.currentPath) == 0 {
			return m, nil
		}
		if entry, ok := m.selectedEntry(); ok && entry.IsBucket {
			m.err = nil
			m.currentPath = append(m.currentPath, bytes.Clone(entry.Key))
			m.resetPagination()
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, nil)
		}
		if m.showPreviewPane {
			m.setFocus(focusPreview)
		}
		return m, nil

	case key.Matches(msg, m.keyMap.Enter):
		if len(m.currentPath) == 0 {
			return m, nil
		}
		entry, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		if entry.IsBucket {
			m.err = nil
			m.currentPath = append(m.currentPath, bytes.Clone(entry.Key))
			m.resetPagination()
			m.table.GotoTop()
			return m, m.loadEntries(m.currentPath, nil)
		}
		if m.db.IsReadOnly() {
			m.setFocus(focusPreview)
			return m, nil
		}
		return m.openValueEditor(entry)
	}

	prev := m.table.Cursor()
	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	if m.table.Cursor() != prev {
		m.syncPreview()
	}
	return m, cmd
}

func (m *Model) handlePreviewPaneNav(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keyMap.Left):
		m.setFocus(focusKeys)
		return m, nil
	case key.Matches(msg, m.keyMap.Edit):
		if cmd, ok := m.requireWritable(); !ok {
			return m, cmd
		}
		if entry, ok := m.selectedEntry(); ok && !entry.IsBucket {
			return m.openValueEditor(entry)
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.previewViewport, cmd = m.previewViewport.Update(msg)
	return m, cmd
}

func (m *Model) openValueEditor(entry *store.Entry) (tea.Model, tea.Cmd) {
	value, err := m.db.GetValue(m.currentPath, entry.Key)
	if err != nil {
		m.err = err
		return m, m.setToast(err.Error(), true)
	}

	text, usedMode, autoHex := decoder.EncodeForEdit(value, m.displayMode, true)
	m.err = nil
	m.currentKey = bytes.Clone(entry.Key)
	m.editOriginalRaw = bytes.Clone(value)
	m.editHint = ""
	m.state = stateEditValue

	m.loadEditWidget(text)
	if decoded, err := decoder.DecodeFromEdit(m.editInitialText, usedMode); err != nil || !bytes.Equal(decoded, value) {
		// The Bubbles widgets sanitize what they are given (tabs, CRs, U+FFFD,
		// line limits, ...). If the text shown would not decode back to the
		// stored bytes, edit the value as hex instead of silently changing it.
		text, usedMode, _ = decoder.EncodeForEdit(value, decoder.ModeHex, true)
		autoHex = true
		m.loadEditWidget(text)
	}
	m.editEncoding = usedMode
	m.editAutoHex = autoHex

	if autoHex && decoder.IsPrintableUTF8(value, true) {
		if decoder.HasTabOrCR(value) {
			m.editHint = "value contains tab/CR — esc, then E to edit as text in $EDITOR"
		} else {
			m.editHint = "value can't be edited as text inline — esc, then E to edit in $EDITOR"
		}
	}

	if m.editMultiline {
		return m, textarea.Blink
	}
	return m, textinput.Blink
}

// loadEditWidget puts text into the textarea (multi-line) or textinput and
// records what the widget actually holds as the edit's initial text.
func (m *Model) loadEditWidget(text string) {
	if strings.Contains(text, "\n") {
		m.editMultiline = true
		m.valueArea.SetValue(text)
		m.valueArea.Focus()
		m.textInput.Blur()
	} else {
		m.editMultiline = false
		m.textInput.Placeholder = "Value..."
		m.textInput.SetValue(text)
		m.textInput.CursorEnd()
		m.textInput.Focus()
		m.valueArea.Blur()
	}
	m.editInitialText = m.currentEditText()
}

func (m *Model) currentEditText() string {
	if m.editMultiline {
		return m.valueArea.Value()
	}
	return m.textInput.Value()
}

func (m *Model) closeValueEditor() {
	m.textInput.Blur()
	m.valueArea.Blur()
	m.editMultiline = false
	m.editOriginalRaw = nil
	m.editInitialText = ""
	m.editHint = ""
	m.state = stateBrowse
}

// setNameInput loads a key or bucket name into the single-line input, falling
// back to hex when the textinput would not round-trip it byte for byte.
func (m *Model) setNameInput(name []byte) {
	text, usedMode, autoHex := decoder.EncodeForEdit(name, m.displayMode, false)
	m.textInput.SetValue(text)
	if decoded, err := decoder.DecodeFromEdit(m.textInput.Value(), usedMode); err != nil || !bytes.Equal(decoded, name) {
		text, usedMode, _ = decoder.EncodeForEdit(name, decoder.ModeHex, false)
		autoHex = true
		m.textInput.SetValue(text)
	}
	m.editEncoding = usedMode
	m.editAutoHex = autoHex
	m.textInput.CursorEnd()
	m.textInput.Focus()
}

func (m *Model) openRenameBucketModal(parent store.BucketPath, oldName []byte, editingCurrent bool) {
	m.err = nil
	m.targetBucketPath = parent
	m.originalBucketName = bytes.Clone(oldName)
	m.editingCurrentBucket = editingCurrent
	m.textInput.Placeholder = "New bucket name..."
	m.setNameInput(oldName)
	m.state = stateRenameBucket
}

func (m *Model) openRenameKeyModal(oldKey []byte) {
	m.err = nil
	m.originalKeyName = bytes.Clone(oldKey)
	m.currentKey = bytes.Clone(oldKey)
	m.textInput.Placeholder = "New key name..."
	m.setNameInput(oldKey)
	m.state = stateRenameKey
}

func (m *Model) launchExternalEditor(entry *store.Entry) tea.Cmd {
	msg, err := m.prepareExternalEdit(entry)
	if err != nil {
		m.err = err
		return m.setToast(err.Error(), true)
	}

	editorCmd := os.Getenv("EDITOR")
	if editorCmd == "" {
		editorCmd = os.Getenv("VISUAL")
	}
	if editorCmd == "" {
		editorCmd = "vi"
	}
	parts := strings.Fields(editorCmd)
	args := append(parts[1:], msg.tmpPath)
	c := exec.Command(parts[0], args...)

	return tea.ExecProcess(c, func(err error) tea.Msg {
		msg.err = err
		return msg
	})
}

// prepareExternalEdit writes the selected value to a temp file and returns the
// message to deliver once the editor exits (without the editor's error).
func (m *Model) prepareExternalEdit(entry *store.Entry) (editorFinishedMsg, error) {
	value, err := m.db.GetValue(m.currentPath, entry.Key)
	if err != nil {
		return editorFinishedMsg{}, err
	}

	text, usedMode, _ := decoder.EncodeForExternalEdit(value, m.displayMode)
	ext := ".txt"
	switch {
	case usedMode == decoder.ModeHex:
		ext = ".hex"
	case usedMode == decoder.ModeString && decoder.IsJSON(value):
		ext = ".json"
	}

	tmpFile, err := os.CreateTemp("", "bolt-tui-*"+ext)
	if err != nil {
		return editorFinishedMsg{}, fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.WriteString(text); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return editorFinishedMsg{}, fmt.Errorf("failed to write temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return editorFinishedMsg{}, fmt.Errorf("failed to write temp file: %w", err)
	}

	return editorFinishedMsg{
		tmpPath:      tmpPath,
		path:         m.currentPath.Clone(),
		key:          bytes.Clone(entry.Key),
		encoding:     usedMode,
		originalText: text,
		originalRaw:  bytes.Clone(value),
	}, nil
}

func (m *Model) handleEditorFinished(msg editorFinishedMsg) (tea.Model, tea.Cmd) {
	defer func() { _ = os.Remove(msg.tmpPath) }()

	if msg.err != nil {
		m.err = msg.err
		return m, m.setToast("editor error: "+msg.err.Error(), true)
	}

	data, err := os.ReadFile(msg.tmpPath)
	if err != nil {
		m.err = err
		return m, m.setToast("failed reading edited file: "+err.Error(), true)
	}

	text := string(data)
	if text == msg.originalText {
		m.err = nil
		return m, m.setToast("No changes", false)
	}
	if msg.encoding == decoder.ModeString && !strings.HasSuffix(msg.originalText, "\n") {
		text = trimEditorFinalNewline(text)
	}

	decoded, err := decoder.DecodeFromEdit(text, msg.encoding)
	if err != nil {
		m.err = err
		return m, m.setToast(err.Error(), true)
	}
	if bytes.Equal(decoded, msg.originalRaw) {
		m.err = nil
		return m, m.setToast("No changes", false)
	}

	if err := m.db.PutValue(msg.path, msg.key, decoded); err != nil {
		m.err = err
		return m, m.setToast(err.Error(), true)
	}

	m.err = nil
	return m, tea.Batch(
		m.loadEntries(m.currentPath, m.currentStartKey),
		m.setToast("✓ Updated from editor", false),
	)
}

// trimEditorFinalNewline removes the single end-of-line that editors such as
// vim (fixeol) append on every save. Text ending in more than one newline is
// left alone, since the extra blank line was typed on purpose.
func trimEditorFinalNewline(s string) string {
	var trimmed string
	switch {
	case strings.HasSuffix(s, "\r\n"):
		trimmed = s[:len(s)-2]
	case strings.HasSuffix(s, "\n"):
		trimmed = s[:len(s)-1]
	default:
		return s
	}
	if strings.HasSuffix(trimmed, "\n") || strings.HasSuffix(trimmed, "\r") {
		return s
	}
	return trimmed
}

func (m *Model) yankSelectedValue() tea.Cmd {
	if m.focus == focusBuckets {
		if len(m.rootBuckets) == 0 {
			return nil
		}
		name := decoder.FormatBucketSegment(m.rootBuckets[m.activeTab])
		if err := clipboard.WriteAll(name); err != nil {
			return m.setToast("clipboard unavailable: "+err.Error(), true)
		}
		return m.setToast("✓ Copied bucket name to clipboard", false)
	}

	entry, ok := m.selectedEntry()
	if !ok {
		return nil
	}
	if entry.IsBucket {
		name := decoder.FormatBucketSegment(entry.Key)
		if err := clipboard.WriteAll(name); err != nil {
			return m.setToast("clipboard unavailable: "+err.Error(), true)
		}
		return m.setToast("✓ Copied sub-bucket name to clipboard", false)
	}

	// FormatForCopy, unlike the capped preview body, never truncates the value.
	payload := decoder.FormatForCopy(entry.Value, m.displayMode)
	if err := clipboard.WriteAll(payload); err != nil {
		return m.setToast("clipboard unavailable: "+err.Error(), true)
	}
	return m.setToast("✓ Copied value to clipboard", false)
}

func (m *Model) yankSelectedKey() tea.Cmd {
	if m.focus == focusBuckets {
		if len(m.rootBuckets) == 0 {
			return nil
		}
		name := decoder.FormatBucketSegment(m.rootBuckets[m.activeTab])
		if err := clipboard.WriteAll(name); err != nil {
			return m.setToast("clipboard unavailable: "+err.Error(), true)
		}
		return m.setToast("✓ Copied bucket name to clipboard", false)
	}

	entry, ok := m.selectedEntry()
	if !ok {
		return nil
	}
	label := decoder.FormatKeyLabel(entry.Key, false)
	if err := clipboard.WriteAll(label); err != nil {
		return m.setToast("clipboard unavailable: "+err.Error(), true)
	}
	return m.setToast("✓ Copied key to clipboard", false)
}

func (m *Model) handleAddBucketState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.Enter) {
		rawName, err := decoder.DecodeFromEdit(m.textInput.Value(), m.editEncoding)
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
		m.state = stateBrowse
		return m, tea.Batch(m.loadBuckets, m.setToast("✓ Bucket created", false))
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) handleAddSubBucketState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.Enter) {
		rawName, err := decoder.DecodeFromEdit(m.textInput.Value(), m.editEncoding)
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
		m.state = stateBrowse
		return m, tea.Batch(
			m.loadEntries(m.currentPath, m.currentStartKey),
			m.setToast("✓ Sub-bucket created", false),
		)
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) handleAddKeyState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.String() == "tab" || msg.String() == "shift+tab":
		if m.addKeyFocus == addFieldKey {
			m.addKeyFocus = addFieldVal
			m.addKeyInput.Blur()
			if m.editMultiline {
				m.valueArea.Focus()
				return m, textarea.Blink
			}
			m.addValInput.Focus()
			return m, textinput.Blink
		}
		m.addKeyFocus = addFieldKey
		m.addValInput.Blur()
		m.valueArea.Blur()
		m.addKeyInput.Focus()
		return m, textinput.Blink

	case msg.String() == "alt+enter" || msg.String() == "ctrl+j":
		if m.addKeyFocus == addFieldVal && !m.editMultiline {
			m.editMultiline = true
			m.valueArea.SetValue(m.addValInput.Value() + "\n")
			m.addValInput.Blur()
			m.valueArea.Focus()
			return m, textarea.Blink
		}

	case key.Matches(msg, m.keyMap.Enter):
		if len(m.currentPath) == 0 {
			return m, nil
		}
		rawKey, err := decoder.DecodeFromEdit(m.addKeyInput.Value(), m.editEncoding)
		if err != nil {
			m.err = err
			return m, nil
		}
		if len(rawKey) == 0 {
			m.err = errors.New("key cannot be empty")
			return m, nil
		}

		valText := m.addValInput.Value()
		if m.editMultiline {
			valText = m.valueArea.Value()
		}
		rawVal, err := decoder.DecodeFromEdit(valText, m.editEncoding)
		if err != nil {
			m.err = err
			return m, nil
		}

		if err := m.db.PutValue(m.currentPath, rawKey, rawVal); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.addKeyInput.Blur()
		m.addValInput.Blur()
		m.valueArea.Blur()
		m.editMultiline = false
		m.state = stateBrowse
		return m, tea.Batch(
			m.loadEntries(m.currentPath, m.currentStartKey),
			m.setToast("✓ Key saved", false),
		)
	}

	var cmd tea.Cmd
	if m.addKeyFocus == addFieldKey {
		m.addKeyInput, cmd = m.addKeyInput.Update(msg)
	} else if m.editMultiline {
		m.valueArea, cmd = m.valueArea.Update(msg)
	} else {
		m.addValInput, cmd = m.addValInput.Update(msg)
	}
	return m, cmd
}

func (m *Model) handleEditValueState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if !m.editMultiline && (msg.String() == "alt+enter" || msg.String() == "ctrl+j") {
		m.editMultiline = true
		m.valueArea.SetValue(m.textInput.Value() + "\n")
		m.textInput.Blur()
		m.valueArea.Focus()
		return m, textarea.Blink
	}

	if key.Matches(msg, m.keyMap.Enter) {
		rawText := m.currentEditText()
		if rawText == m.editInitialText {
			m.err = nil
			m.closeValueEditor()
			return m, m.setToast("No changes", false)
		}
		decoded, err := decoder.DecodeFromEdit(rawText, m.editEncoding)
		if err != nil {
			m.err = err
			return m, nil
		}
		if bytes.Equal(decoded, m.editOriginalRaw) {
			m.err = nil
			m.closeValueEditor()
			return m, m.setToast("No changes", false)
		}
		if err := m.db.PutValue(m.currentPath, m.currentKey, decoded); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.closeValueEditor()
		return m, tea.Batch(
			m.loadEntries(m.currentPath, m.currentStartKey),
			m.setToast("✓ Value saved", false),
		)
	}

	var cmd tea.Cmd
	if m.editMultiline {
		m.valueArea, cmd = m.valueArea.Update(msg)
	} else {
		m.textInput, cmd = m.textInput.Update(msg)
	}
	return m, cmd
}

func (m *Model) handleRenameBucketState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.Enter) {
		newName, err := decoder.DecodeFromEdit(m.textInput.Value(), m.editEncoding)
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
			m.state = stateBrowse
			return m, nil
		}
		if err := m.db.RenameBucket(m.targetBucketPath, m.originalBucketName, newName); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.textInput.Blur()
		m.state = stateBrowse
		if len(m.targetBucketPath) == 0 {
			m.pendingSelectBucket = bytes.Clone(newName)
			m.currentPath = nil
			m.resetPagination()
			return m, tea.Batch(m.loadBuckets, m.setToast("✓ Bucket renamed", false))
		}
		if m.editingCurrentBucket && len(m.currentPath) > 0 {
			m.currentPath[len(m.currentPath)-1] = bytes.Clone(newName)
		}
		return m, tea.Batch(
			m.loadEntries(m.currentPath, m.currentStartKey),
			m.setToast("✓ Sub-bucket renamed", false),
		)
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) handleRenameKeyState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keyMap.Enter) {
		newKey, err := decoder.DecodeFromEdit(m.textInput.Value(), m.editEncoding)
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
			m.state = stateBrowse
			return m, nil
		}
		if err := m.db.RenameKey(m.currentPath, m.originalKeyName, newKey); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.textInput.Blur()
		m.state = stateBrowse
		return m, tea.Batch(
			m.loadEntries(m.currentPath, m.currentStartKey),
			m.setToast("✓ Key renamed", false),
		)
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) handleConfirmDeleteState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "n", "N":
		m.err = nil
		m.deleteKey = nil
		m.deleteBucketPath = nil
		m.state = stateBrowse
		return m, nil
	case "enter", "y", "Y":
		if m.deleteIsBucket {
			if err := m.db.DeleteBucket(m.deleteBucketPath); err != nil {
				m.err = err
				return m, nil
			}
			m.err = nil
			deletedPath := m.deleteBucketPath
			m.deleteBucketPath = nil
			m.state = stateBrowse

			if len(deletedPath) == 1 {
				m.currentPath = nil
				m.resetPagination()
				if m.activeTab >= len(m.rootBuckets)-1 {
					m.activeTab = max(0, len(m.rootBuckets)-2)
				}
				return m, tea.Batch(m.loadBuckets, m.setToast("✓ Bucket deleted", false))
			}

			if pathsEqual(deletedPath, m.currentPath) {
				m.currentPath = m.currentPath[:len(m.currentPath)-1]
				m.resetPagination()
				m.table.GotoTop()
				return m, tea.Batch(m.loadEntries(m.currentPath, nil), m.setToast("✓ Bucket deleted", false))
			}

			return m, tea.Batch(
				m.loadEntries(m.currentPath, m.currentStartKey),
				m.setToast("✓ Sub-bucket deleted", false),
			)
		}

		if err := m.db.DeleteValue(m.currentPath, m.deleteKey); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.deleteKey = nil
		m.state = stateBrowse
		return m, tea.Batch(
			m.loadEntries(m.currentPath, m.currentStartKey),
			m.setToast("✓ Key deleted", false),
		)
	}
	return m, nil
}

func (m *Model) handleModeSelectState(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	modes := decoder.AllModes()
	switch {
	case key.Matches(msg, m.keyMap.Up):
		if m.modeSelection > 0 {
			m.modeSelection--
		}
	case key.Matches(msg, m.keyMap.Down):
		if m.modeSelection < len(modes)-1 {
			m.modeSelection++
		}
	case key.Matches(msg, m.keyMap.Enter):
		m.displayMode = modes[m.modeSelection]
		m.state = stateBrowse
		m.table.SetRows(m.buildTableRows(m.entries))
		m.syncPreview()
		return m, m.setToast("Mode: "+m.displayMode.String(), false)
	}
	return m, nil
}

func (m *Model) handleHelpState(_ tea.KeyMsg) (tea.Model, tea.Cmd) {
	return m, nil
}

func (m *Model) handleWindowResize(msg tea.WindowSizeMsg) (tea.Model, tea.Cmd) {
	m.width = msg.Width
	m.height = msg.Height
	m.applyLayout()
	return m, nil
}

func (m *Model) handleBucketsLoaded(msg bucketsLoadedMsg) (tea.Model, tea.Cmd) {
	m.rootBuckets = msg.buckets
	if len(m.rootBuckets) == 0 {
		m.activeTab = 0
		m.bucketTop = 0
		m.currentPath = nil
		m.entries = nil
		m.entrySummaries = nil
		m.resetPagination()
		m.table.SetRows(nil)
		m.syncPreview()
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
		m.activeTab = max(0, min(m.activeTab, len(m.rootBuckets)-1))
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
	m.entrySummaries = make([]string, len(m.entries))
	for i, e := range m.entries {
		m.entrySummaries[i] = decoder.DetectSummary(e.Value, e.IsBucket)
	}
	m.currentStartKey = bytes.Clone(msg.startKey)
	m.nextCursor = bytes.Clone(msg.page.NextCursor)
	m.hasMore = msg.page.HasMore

	rows := m.buildTableRows(m.entries)
	m.table.SetRows(rows)
	if len(rows) > 0 && m.table.Cursor() >= len(rows) {
		m.table.SetCursor(len(rows) - 1)
	}
	m.syncPreview()
	return m, nil
}

func fmtModeToast(mode decoder.Mode) string {
	return fmt.Sprintf("Mode: %s", mode.String())
}
