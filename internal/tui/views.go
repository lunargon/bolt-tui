package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/lunargon/bolt-tui/internal/tui/styles"
)

func (m *Model) renderTitle() string {
	title := "BoltDB TUI - " + m.db.Path
	if m.db.IsReadOnly() {
		title += " [READ-ONLY]"
	}
	return m.styles.Title.Render(title)
}

func (m *Model) renderError() string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color("#E53935")).Bold(true).Render(fmt.Sprintf("Error: %v", m.err))
}

func (m *Model) renderMainContent() string {
	switch m.state {
	case stateBuckets:
		return m.renderBucketsView()
	case stateCreateBucket:
		return m.renderCreateBucketView()
	case stateCreateSubBucket:
		return m.renderCreateSubBucketView()
	case stateCreateKey:
		return m.renderCreateKeyView()
	case stateEditValue:
		return m.renderEditValueView()
	case stateViewValue:
		return m.renderViewValueView()
	case stateEditBucket:
		return m.renderEditBucketView()
	case stateEditKey:
		return m.renderEditKeyView()
	case stateConfirmDelete:
		return m.renderConfirmDeleteView()
	case stateConfirmDeleteBucket:
		return m.renderConfirmDeleteBucketView()
	case stateSettings:
		return m.renderSettingsView()
	default:
		return ""
	}
}

func (m *Model) renderEncodingHint() string {
	if m.editAutoHex {
		return fmt.Sprintf("[Encoding: %s (binary auto-detected)]", m.editEncoding.String())
	}
	return fmt.Sprintf("[Encoding: %s]", m.editEncoding.String())
}

func (m *Model) renderBucketsView() string {
	if len(m.rootBuckets) == 0 {
		if m.db.IsReadOnly() {
			return "No buckets found (read-only mode)."
		}
		return "No buckets found. Press Ctrl+T to create a new bucket."
	}

	var s strings.Builder
	s.WriteString(m.renderTabs())
	s.WriteString("\n\n")

	pageNum := len(m.pageHistory) + 1
	pageLabel := fmt.Sprintf("Page: %d", pageNum)
	if m.hasMore {
		pageLabel += " (+ more)"
	}

	statusParts := []string{
		fmt.Sprintf("Bucket: %s", formatBucketPath(m.currentPath)),
		fmt.Sprintf("Mode: %s", m.displayMode.String()),
		pageLabel,
	}
	if len(m.currentPath) > 1 {
		statusParts = append(statusParts, "Backspace: ↑ parent")
	}
	s.WriteString(strings.Join(statusParts, "   •   "))
	s.WriteString("\n\n")

	s.WriteString(styles.TableStyle.Render(m.table.View()))
	return s.String()
}

func (m *Model) renderCreateBucketView() string {
	var s strings.Builder
	s.WriteString(fmt.Sprintf("Create new root bucket %s:\n\n", m.renderEncodingHint()))
	s.WriteString(m.textInput.View())
	s.WriteString("\n\nPress Enter to create, Esc to cancel")
	return s.String()
}

func (m *Model) renderCreateSubBucketView() string {
	var s strings.Builder
	s.WriteString(fmt.Sprintf("Create new sub-bucket in '%s' %s:\n\n", formatBucketPath(m.targetBucketPath), m.renderEncodingHint()))
	s.WriteString(m.textInput.View())
	s.WriteString("\n\nPress Enter to create, Esc to cancel")
	return s.String()
}

func (m *Model) renderCreateKeyView() string {
	var s strings.Builder
	s.WriteString(fmt.Sprintf("Create new key in bucket '%s' %s:\n\n", formatBucketPath(m.currentPath), m.renderEncodingHint()))
	s.WriteString(m.textInput.View())
	s.WriteString("\n\nPress Enter to create, Esc to cancel")
	return s.String()
}

func (m *Model) renderEditValueView() string {
	var s strings.Builder
	s.WriteString(fmt.Sprintf("Edit value of key '%s' in bucket '%s' %s:\n\n",
		formatKeyLabel(m.currentKey, false),
		formatBucketPath(m.currentPath),
		m.renderEncodingHint(),
	))
	s.WriteString(m.valueArea.View())
	s.WriteString("\n\nPress Ctrl+S to save, Enter for newline, Esc to cancel")
	return s.String()
}

func (m *Model) renderViewValueView() string {
	var s strings.Builder
	s.WriteString(fmt.Sprintf("Inspect value of key '%s' in bucket '%s' %s (Read-Only):\n\n",
		formatKeyLabel(m.currentKey, false),
		formatBucketPath(m.currentPath),
		m.renderEncodingHint(),
	))
	s.WriteString(styles.TableStyle.Render(m.valueViewport.View()))
	s.WriteString("\n\nUse ↑/↓ or PgUp/PgDn to scroll, Esc to go back")
	return s.String()
}

func (m *Model) renderEditBucketView() string {
	var s strings.Builder
	s.WriteString(fmt.Sprintf("Rename bucket '%s' %s:\n\n", formatBucketSegment(m.originalBucketName), m.renderEncodingHint()))
	s.WriteString(m.textInput.View())
	s.WriteString("\n\nPress Enter to save, Esc to cancel")
	return s.String()
}

func (m *Model) renderEditKeyView() string {
	var s strings.Builder
	s.WriteString(fmt.Sprintf("Rename key '%s' in bucket '%s' %s:\n\n",
		formatKeyLabel(m.originalKeyName, false),
		formatBucketPath(m.currentPath),
		m.renderEncodingHint(),
	))
	s.WriteString(m.textInput.View())
	s.WriteString("\n\nPress Enter to save, Esc to cancel")
	return s.String()
}

func (m *Model) renderConfirmDeleteView() string {
	var s strings.Builder
	s.WriteString("⚠️  DELETE CONFIRMATION ⚠️\n\n")
	s.WriteString(fmt.Sprintf("Are you sure you want to delete key '%s' from bucket '%s'?\n\n",
		formatKeyLabel(m.deleteKey, false),
		formatBucketPath(m.currentPath),
	))
	s.WriteString("This action cannot be undone.\n\n")
	s.WriteString("Press Enter to confirm deletion, Esc to cancel")
	return s.String()
}

func (m *Model) renderConfirmDeleteBucketView() string {
	var s strings.Builder
	s.WriteString("⚠️  DELETE BUCKET CONFIRMATION ⚠️\n\n")
	s.WriteString(fmt.Sprintf("Are you sure you want to delete bucket '%s'?\n\n", formatBucketPath(m.deleteBucketPath)))
	s.WriteString("This will permanently delete ALL keys and nested sub-buckets inside it.\n")
	s.WriteString("This action cannot be undone.\n\n")
	s.WriteString("Press Enter to confirm deletion, Esc to cancel")
	return s.String()
}

func (m *Model) renderSettingsView() string {
	var s strings.Builder
	s.WriteString("Settings - Data Display Mode:\n\n")

	displayModes := []DisplayMode{DisplayString, DisplayBase64, DisplayBase58, DisplayHex}

	for i, mode := range displayModes {
		prefix := "  "
		if i == m.settingsSelection {
			prefix = "→ "
		}

		current := ""
		if mode == m.displayMode {
			current = " (current)"
		}

		s.WriteString(fmt.Sprintf("%s%s%s\n", prefix, mode.String(), current))
	}

	s.WriteString("\n\nUse ↑/↓ to navigate, Enter to select, Esc to cancel")
	return s.String()
}

func (m *Model) renderHelp() string {
	if m.showHelp {
		return "\n\n" + m.help.View(m.keyMap)
	}
	return "\n\n" + m.styles.Help.Render(" Press ? for help ")
}

func (m *Model) renderTabs() string {
	var renderedTabs []string

	for i, bucket := range m.rootBuckets {
		var style lipgloss.Style
		if i == m.activeTab {
			style = m.styles.ActiveTab
		} else {
			style = m.styles.Tab
		}
		renderedTabs = append(renderedTabs, style.Render(formatBucketSegment(bucket)))
	}

	return lipgloss.JoinHorizontal(lipgloss.Top, renderedTabs...)
}
