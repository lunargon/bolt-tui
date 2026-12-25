package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lunargon/bolt-tui/internal/decoder"
	"github.com/lunargon/bolt-tui/internal/store"
)

func (m *Model) renderLayout() string {
	topBar := m.renderTopBar()
	bottomBar := m.renderBottomBar()

	var body string
	if m.state == stateBrowse {
		body = m.renderWorkspace()
	} else {
		bodyH := max(8, m.height-3)
		body = lipgloss.Place(m.width, bodyH, lipgloss.Center, lipgloss.Center, m.renderModal())
	}

	return lipgloss.JoinVertical(lipgloss.Left, topBar, body, bottomBar)
}

func (m *Model) renderTopBar() string {
	leftParts := []string{
		m.styles.AppBadge.Render("BOLT-TUI"),
		m.styles.FilePath.Render(" " + m.db.DisplayPath()),
	}
	left := lipgloss.JoinHorizontal(lipgloss.Center, leftParts...)

	var rightParts []string
	switch {
	case m.db.Mode() == store.ModeRemote && m.db.IsReadOnly():
		rightParts = append(rightParts, m.styles.LiveROBadge.Render("LIVE • RO"))
	case m.db.Mode() == store.ModeRemote:
		rightParts = append(rightParts, m.styles.LiveRWBadge.Render("LIVE • RW"))
	case m.db.Mode() == store.ModeSnapshot:
		rightParts = append(rightParts, m.styles.SnapshotBadge.Render("SNAPSHOT • RO"))
	case m.db.IsReadOnly():
		rightParts = append(rightParts, m.styles.ReadOnlyBadge.Render("READ-ONLY"))
	default:
		rightParts = append(rightParts, m.styles.WriteBadge.Render("WRITE"))
	}
	rightParts = append(rightParts, m.styles.ModeBadge.Render(fmt.Sprintf("[Mode: %s]", m.displayMode.String())))
	right := strings.Join(rightParts, " ")

	gap := max(1, m.width-lipgloss.Width(left)-lipgloss.Width(right))
	line := left + strings.Repeat(" ", gap) + right
	return ansi.Truncate(line, max(20, m.width), "…")
}

func (m *Model) renderWorkspace() string {
	bucketsW, keysW, prevW, topH, botH := m.computePaneDimensions()

	var panes []string
	if m.showBucketsPane {
		panes = append(panes, m.renderBucketsPane(bucketsW, topH))
	}
	panes = append(panes, m.renderKeysPane(keysW, topH))

	if botH == 0 {
		if m.showPreviewPane {
			panes = append(panes, m.renderPreviewPane(prevW, topH))
		}
		return lipgloss.JoinHorizontal(lipgloss.Top, panes...)
	}

	topRow := lipgloss.JoinHorizontal(lipgloss.Top, panes...)
	if m.showPreviewPane {
		botPane := m.renderPreviewPane(prevW, botH)
		return lipgloss.JoinVertical(lipgloss.Left, topRow, botPane)
	}
	return topRow
}

func (m *Model) paneFrame(focused bool, outerW, outerH int, title, body string) string {
	border := m.styles.InactivePaneBorder
	titleStyle := m.styles.InactivePaneTitle
	if focused {
		border = m.styles.ActivePaneBorder
		titleStyle = m.styles.ActivePaneTitle
	}

	innerW := max(10, outerW-2)
	innerH := max(3, outerH-2)
	headerLine := titleStyle.Render(ansi.Truncate(" "+title, innerW, "…"))
	content := headerLine + "\n" + body

	return border.Width(innerW).Height(innerH).Render(content)
}

func (m *Model) renderBucketsPane(outerW, outerH int) string {
	innerW := max(10, outerW-2)
	listH := max(3, outerH-3)

	if len(m.rootBuckets) == 0 {
		return m.paneFrame(m.focus == focusBuckets, outerW, outerH, "[1] Buckets", m.styles.Muted.Render(" (empty)"))
	}

	if m.activeTab < m.bucketTop {
		m.bucketTop = m.activeTab
	}
	if m.activeTab >= m.bucketTop+listH {
		m.bucketTop = m.activeTab - listH + 1
	}
	m.bucketTop = max(0, min(m.bucketTop, max(0, len(m.rootBuckets)-listH)))

	end := min(len(m.rootBuckets), m.bucketTop+listH)
	var lines []string
	for i := m.bucketTop; i < end; i++ {
		name := decoder.FormatBucketSegment(m.rootBuckets[i])
		prefix := "  "
		if i == m.activeTab {
			prefix = "▸ "
		}
		rawLine := ansi.Truncate(prefix+name, innerW, "…")
		pad := max(0, innerW-lipgloss.Width(rawLine))
		fullLine := rawLine + strings.Repeat(" ", pad)

		if i == m.activeTab {
			if m.focus == focusBuckets {
				lines = append(lines, m.styles.BucketSelectedFocused.Render(fullLine))
			} else {
				lines = append(lines, m.styles.BucketSelectedBlurred.Render(fullLine))
			}
		} else {
			lines = append(lines, m.styles.BucketItem.Render(fullLine))
		}
	}

	title := fmt.Sprintf("[1] Buckets (%d)", len(m.rootBuckets))
	return m.paneFrame(m.focus == focusBuckets, outerW, outerH, title, strings.Join(lines, "\n"))
}

func (m *Model) renderKeysPane(outerW, outerH int) string {
	pageNum := len(m.pageHistory) + 1
	pageBadge := fmt.Sprintf("P%d", pageNum)
	if m.hasMore {
		pageBadge += "+"
	}

	var title string
	if len(m.currentPath) == 0 {
		title = "[2] Keys"
	} else {
		title = fmt.Sprintf("[2] Keys (%s) [%s]", decoder.FormatBucketPath(m.currentPath), pageBadge)
	}

	var body string
	if len(m.currentPath) == 0 {
		if m.db.IsReadOnly() {
			body = m.styles.Muted.Render(" No buckets in database.")
		} else {
			body = m.styles.Muted.Render(" No buckets yet. Press 'a' to create one.")
		}
	} else if len(m.entries) == 0 {
		if m.db.IsReadOnly() {
			body = m.styles.Muted.Render(" (empty bucket)")
		} else {
			body = m.styles.Muted.Render(" (empty) Press 'a' to add key+value or 'n' for sub-bucket.")
		}
	} else {
		body = m.table.View()
	}

	return m.paneFrame(m.focus == focusKeys, outerW, outerH, title, body)
}

func (m *Model) renderPreviewPane(outerW, outerH int) string {
	innerW := max(12, outerW-2)
	title := "[3] Preview"
	if m.previewHeader != "" {
		headerLine := m.styles.PreviewHeader.Render(ansi.Truncate(" "+m.previewHeader, innerW, "…"))
		sep := m.styles.Muted.Render(strings.Repeat("─", innerW))
		body := headerLine + "\n" + sep + "\n" + m.previewViewport.View()
		return m.paneFrame(m.focus == focusPreview, outerW, outerH, title, body)
	}
	return m.paneFrame(m.focus == focusPreview, outerW, outerH, title, m.previewViewport.View())
}

func (m *Model) renderBottomBar() string {
	var statusLine string
	switch {
	case m.toastMsg != "":
		if m.toastIsErr {
			statusLine = m.styles.ToastError.Render(m.toastMsg)
		} else {
			statusLine = m.styles.ToastSuccess.Render(m.toastMsg)
		}
	case m.err != nil:
		statusLine = m.styles.ToastError.Render("Error: " + m.err.Error())
	default:
		var parts []string
		if len(m.currentPath) > 0 {
			parts = append(parts, "Path: "+decoder.FormatBucketPath(m.currentPath))
			parts = append(parts, fmt.Sprintf("Entries: %d", len(m.entries)))
		}
		if len(m.currentPath) > 1 {
			parts = append(parts, "Backspace: ↑ parent")
		}
		statusLine = m.styles.Muted.Render(strings.Join(parts, "   •   "))
	}

	hints := m.renderKeyHints()
	w := max(20, m.width)
	return ansi.Truncate(statusLine, w, "…") + "\n" + ansi.Truncate(hints, w, "…")
}

func (m *Model) renderKeyHints() string {
	type hint struct{ k, d string }
	var items []hint

	switch m.state {
	case stateBrowse:
		if m.db.IsReadOnly() {
			items = []hint{
				{"1-3/tab", "panes"},
				{"j/k", "nav"},
				{"enter", "open"},
				{"backspace", "up"},
				{"[/]", "page"},
				{"y", "copy"},
				{"m", "mode"},
				{"ctrl+r", "refresh"},
				{"b/p", "toggle"},
				{"?", "help"},
				{"q", "quit"},
			}
		} else {
			items = []hint{
				{"1-3/tab", "panes"},
				{"a", "add"},
				{"n", "sub-bucket"},
				{"e/enter", "edit"},
				{"E", "$EDITOR"},
				{"r", "rename"},
				{"d", "delete"},
				{"y", "copy"},
				{"m", "mode"},
				{"?", "help"},
				{"q", "quit"},
			}
		}
	case stateEditValue:
		items = []hint{{"enter", "save"}, {"alt+enter", "newline"}, {"esc", "cancel"}}
	case stateAddKey:
		items = []hint{{"tab", "switch field"}, {"enter", "save"}, {"alt+enter", "newline"}, {"esc", "cancel"}}
	case stateConfirmDelete:
		items = []hint{{"y/enter", "confirm delete"}, {"n/esc", "cancel"}}
	default:
		items = []hint{{"enter", "confirm"}, {"esc", "cancel"}}
	}

	var parts []string
	for _, it := range items {
		parts = append(parts, m.styles.KeyHintKey.Render(it.k)+" "+m.styles.KeyHintDesc.Render(it.d))
	}
	return strings.Join(parts, m.styles.Muted.Render(" • "))
}

func (m *Model) renderModal() string {
	modalW := min(88, max(36, m.width-12))

	switch m.state {
	case stateAddBucket:
		return m.renderSingleInputModal(
			"Create Root Bucket",
			fmt.Sprintf("Name %s:", m.renderEncodingBadge()),
			m.textInput.View(),
			"enter create • esc cancel",
			modalW,
		)
	case stateAddSubBucket:
		return m.renderSingleInputModal(
			"Create Sub-Bucket",
			fmt.Sprintf("Parent: %s  %s", decoder.FormatBucketPath(m.targetBucketPath), m.renderEncodingBadge()),
			m.textInput.View(),
			"enter create • esc cancel",
			modalW,
		)
	case stateAddKey:
		return m.renderAddKeyModal(modalW)
	case stateEditValue:
		return m.renderEditValueModal(modalW)
	case stateRenameBucket:
		return m.renderSingleInputModal(
			"Rename Bucket",
			fmt.Sprintf("Renaming '%s' %s:", decoder.FormatBucketSegment(m.originalBucketName), m.renderEncodingBadge()),
			m.textInput.View(),
			"enter save • esc cancel",
			modalW,
		)
	case stateRenameKey:
		return m.renderSingleInputModal(
			"Rename Key",
			fmt.Sprintf("Key '%s' in %s %s:", decoder.FormatKeyLabel(m.originalKeyName, false), decoder.FormatBucketPath(m.currentPath), m.renderEncodingBadge()),
			m.textInput.View(),
			"enter save • esc cancel",
			modalW,
		)
	case stateConfirmDelete:
		return m.renderDeleteModal(modalW)
	case stateModeSelect:
		return m.renderModeSelectModal(modalW)
	case stateHelp:
		return m.renderHelpModal(modalW)
	default:
		return ""
	}
}

func (m *Model) renderEncodingBadge() string {
	if m.editAutoHex {
		return m.styles.ModeBadge.Render(fmt.Sprintf("[%s • binary auto-detected]", m.editEncoding.String()))
	}
	return m.styles.ModeBadge.Render(fmt.Sprintf("[%s]", m.editEncoding.String()))
}

func (m *Model) renderSingleInputModal(title, subtitle, inputView, footer string, width int) string {
	var sb strings.Builder
	sb.WriteString(m.styles.ModalTitle.Render(title))
	sb.WriteString("\n\n")
	sb.WriteString(m.styles.FieldLabel.Render(subtitle))
	sb.WriteString("\n")
	sb.WriteString(inputView)
	if m.err != nil {
		sb.WriteString("\n\n")
		sb.WriteString(m.styles.ToastError.Render("Error: " + m.err.Error()))
	}
	sb.WriteString("\n\n")
	sb.WriteString(m.styles.Muted.Render(footer))
	return m.styles.ModalBox.Width(width).Render(sb.String())
}

func (m *Model) renderAddKeyModal(width int) string {
	var sb strings.Builder
	sb.WriteString(m.styles.ModalTitle.Render("Add Key + Value"))
	sb.WriteString("  ")
	sb.WriteString(m.renderEncodingBadge())
	sb.WriteString("\n")
	sb.WriteString(m.styles.Muted.Render("Bucket: " + decoder.FormatBucketPath(m.currentPath)))
	sb.WriteString("\n\n")

	keyLabel := "Key:"
	if m.addKeyFocus == addFieldKey {
		keyLabel = "▸ Key:"
	}
	sb.WriteString(m.styles.FieldLabel.Render(keyLabel))
	sb.WriteString("\n")
	sb.WriteString(m.addKeyInput.View())
	sb.WriteString("\n\n")

	valLabel := "Value:"
	if m.addKeyFocus == addFieldVal {
		valLabel = "▸ Value:"
	}
	sb.WriteString(m.styles.FieldLabel.Render(valLabel))
	sb.WriteString("\n")
	if m.editMultiline {
		sb.WriteString(m.valueArea.View())
	} else {
		sb.WriteString(m.addValInput.View())
	}

	if m.err != nil {
		sb.WriteString("\n\n")
		sb.WriteString(m.styles.ToastError.Render("Error: " + m.err.Error()))
	}
	sb.WriteString("\n\n")
	sb.WriteString(m.styles.Muted.Render("tab switch field • enter save • alt+enter newline • esc cancel"))
	return m.styles.ModalBox.Width(width).Render(sb.String())
}

func (m *Model) renderEditValueModal(width int) string {
	var sb strings.Builder
	sb.WriteString(m.styles.ModalTitle.Render("Edit Value"))
	sb.WriteString("  ")
	sb.WriteString(m.renderEncodingBadge())
	sb.WriteString("\n")
	sb.WriteString(m.styles.Muted.Render(fmt.Sprintf("%s  •  %s",
		decoder.FormatBucketPath(m.currentPath),
		decoder.FormatKeyLabel(m.currentKey, false),
	)))
	sb.WriteString("\n\n")

	if m.editMultiline {
		sb.WriteString(m.valueArea.View())
	} else {
		sb.WriteString(m.textInput.View())
	}

	if m.editHint != "" {
		sb.WriteString("\n\n")
		sb.WriteString(m.styles.FieldLabel.Render(m.editHint))
	}
	if m.err != nil {
		sb.WriteString("\n\n")
		sb.WriteString(m.styles.ToastError.Render("Error: " + m.err.Error()))
	}
	sb.WriteString("\n\n")
	sb.WriteString(m.styles.Muted.Render("enter save immediately • alt+enter insert newline • esc cancel"))
	return m.styles.ModalBox.Width(width).Render(sb.String())
}

func (m *Model) renderDeleteModal(width int) string {
	var sb strings.Builder
	sb.WriteString(m.styles.ToastError.Render("⚠ Confirm Deletion"))
	sb.WriteString("\n\n")
	if m.deleteIsBucket {
		sb.WriteString(m.styles.FieldLabel.Render("Delete bucket: " + decoder.FormatBucketPath(m.deleteBucketPath)))
		sb.WriteString("\n")
		sb.WriteString(m.styles.Muted.Render("All keys and nested sub-buckets inside it will be permanently removed."))
	} else {
		sb.WriteString(m.styles.FieldLabel.Render(fmt.Sprintf("Delete key '%s' from %s?",
			decoder.FormatKeyLabel(m.deleteKey, false),
			decoder.FormatBucketPath(m.currentPath),
		)))
	}
	if m.err != nil {
		sb.WriteString("\n\n")
		sb.WriteString(m.styles.ToastError.Render("Error: " + m.err.Error()))
	}
	sb.WriteString("\n\n")
	sb.WriteString(m.styles.Muted.Render("y / enter confirm • n / esc cancel"))
	return m.styles.DangerModal.Width(width).Render(sb.String())
}

func (m *Model) renderModeSelectModal(width int) string {
	var sb strings.Builder
	sb.WriteString(m.styles.ModalTitle.Render("Display & Decode Mode"))
	sb.WriteString("\n\n")

	descs := map[decoder.Mode]string{
		decoder.ModeAuto:   "Auto-detect JSON, Gzip, Protobuf, uint64, UTF-8, or Hexdump",
		decoder.ModeString: "Plain UTF-8 string (Hexdump fallback for binary)",
		decoder.ModeHex:    "Canonical Hexdump (xxd style)",
		decoder.ModeBase64: "Base64 encoding",
		decoder.ModeBase58: "Bitcoin-style Base58 encoding",
	}

	for i, md := range decoder.AllModes() {
		prefix := "  "
		if i == m.modeSelection {
			prefix = "▸ "
		}
		cur := ""
		if md == m.displayMode {
			cur = " (current)"
		}
		line := fmt.Sprintf("%s%-7s — %s%s", prefix, md.String(), descs[md], cur)
		if i == m.modeSelection {
			sb.WriteString(m.styles.SelectedFocused.Render(line))
		} else {
			sb.WriteString(m.styles.FieldLabel.Render(line))
		}
		sb.WriteByte('\n')
	}

	sb.WriteString("\n")
	sb.WriteString(m.styles.Muted.Render("j/k navigate • enter select • esc cancel"))
	return m.styles.ModalBox.Width(width).Render(sb.String())
}

func (m *Model) renderHelpModal(width int) string {
	rows := [][2]string{
		{"1 / 2 / 3 / Tab", "Switch focus across Buckets, Keys, and Preview panes"},
		{"b / p", "Toggle Buckets sidebar / Live Preview pane"},
		{"j / k / ↑ / ↓", "Navigate items or scroll Preview"},
		{"Enter / l", "Open sub-bucket or edit key value (or focus Keys)"},
		{"Backspace / h", "Navigate up to parent bucket (or focus Buckets)"},
		{"[ / ]", "Previous / Next page (100 entries/page)"},
		{"a", "Add root bucket (in [1]) or 1-step Key+Value (in [2])"},
		{"n", "Create nested sub-bucket inside current bucket"},
		{"e / E", "Edit value (Enter saves!) / Open in external $EDITOR"},
		{"r / R", "Rename selected item / Rename current bucket"},
		{"d / D", "Delete selected item / Delete current bucket"},
		{"y / Y", "Copy value / Copy key to system clipboard"},
		{"m / M", "Cycle display mode / Open mode selector"},
		{"Ctrl+r / F5", "Refresh snapshot or reload current view"},
		{"? / q", "Toggle help / Quit"},
	}

	var sb strings.Builder
	sb.WriteString(m.styles.ModalTitle.Render("Keyboard Shortcuts"))
	sb.WriteString("\n\n")
	for _, r := range rows {
		sb.WriteString(fmt.Sprintf("%s  %s\n",
			m.styles.KeyHintKey.Render(fmt.Sprintf("%-16s", r[0])),
			m.styles.FieldLabel.Render(r[1]),
		))
	}
	sb.WriteString("\n")
	sb.WriteString(m.styles.Muted.Render("Press ?, Esc, Enter, or q to close"))
	return m.styles.ModalBox.Width(width).Render(sb.String())
}

func wrapPreviewLines(s string, width int) string {
	if width <= 10 || s == "" {
		return s
	}
	inLines := strings.Split(s, "\n")
	var out []string
	for _, line := range inLines {
		if ansi.StringWidth(line) <= width {
			out = append(out, line)
			continue
		}
		runes := []rune(line)
		for len(runes) > width {
			out = append(out, string(runes[:width]))
			runes = runes[width:]
		}
		if len(runes) > 0 {
			out = append(out, string(runes))
		}
	}
	return strings.Join(out, "\n")
}
