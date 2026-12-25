// Package styles defines Lip Gloss high-contrast styling primitives for the bolt-tui interface.
package styles

import "github.com/charmbracelet/lipgloss"

// Styles defines all UI styles used across the 3-pane workspace, modals, and status bars.
type Styles struct {
	AppBadge      lipgloss.Style
	FilePath      lipgloss.Style
	ReadOnlyBadge lipgloss.Style
	SnapshotBadge lipgloss.Style
	LiveROBadge   lipgloss.Style
	LiveRWBadge   lipgloss.Style
	WriteBadge    lipgloss.Style
	ModeBadge     lipgloss.Style

	ActivePaneBorder   lipgloss.Style
	InactivePaneBorder lipgloss.Style
	ActivePaneTitle    lipgloss.Style
	InactivePaneTitle  lipgloss.Style

	TableHeader           lipgloss.Style
	Cell                  lipgloss.Style
	SelectedFocused       lipgloss.Style
	SelectedBlurred       lipgloss.Style
	BucketItem            lipgloss.Style
	BucketSelectedFocused lipgloss.Style
	BucketSelectedBlurred lipgloss.Style

	PreviewHeader lipgloss.Style
	ModalBox      lipgloss.Style
	DangerModal   lipgloss.Style
	ModalTitle    lipgloss.Style
	FieldLabel    lipgloss.Style
	KeyHintKey    lipgloss.Style
	KeyHintDesc   lipgloss.Style
	ToastSuccess  lipgloss.Style
	ToastError    lipgloss.Style
	Muted         lipgloss.Style
}

// DefaultStyles returns the default high-contrast lazygit-inspired theme for bolt-tui.
func DefaultStyles() Styles {
	return Styles{
		AppBadge: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#0F172A")).
			Background(lipgloss.Color("#38BDF8")).
			Padding(0, 1),
		FilePath: lipgloss.NewStyle().
			Foreground(lipgloss.Color("#E2E8F0")),
		ReadOnlyBadge: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#0F172A")).
			Background(lipgloss.Color("#F59E0B")).
			Padding(0, 1),
		SnapshotBadge: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#0F172A")).
			Background(lipgloss.Color("#A78BFA")).
			Padding(0, 1),
		LiveROBadge: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#0F172A")).
			Background(lipgloss.Color("#2DD4BF")).
			Padding(0, 1),
		LiveRWBadge: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#0F172A")).
			Background(lipgloss.Color("#FB923C")).
			Padding(0, 1),
		WriteBadge: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#0F172A")).
			Background(lipgloss.Color("#FB7185")).
			Padding(0, 1),
		ModeBadge: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#38BDF8")),

		ActivePaneBorder: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#38BDF8")),
		InactivePaneBorder: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#4B5563")),
		ActivePaneTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#38BDF8")),
		InactivePaneTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#9CA3AF")),

		TableHeader: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#7DD3FC")).
			Padding(0, 1),
		Cell: lipgloss.NewStyle().
			Padding(0, 1),
		SelectedFocused: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(lipgloss.Color("#0284C7")).
			Padding(0, 1),
		SelectedBlurred: lipgloss.NewStyle().
			Foreground(lipgloss.Color("#E2E8F0")).
			Background(lipgloss.Color("#334155")).
			Padding(0, 1),

		BucketItem: lipgloss.NewStyle().
			Foreground(lipgloss.Color("#CBD5E1")),
		BucketSelectedFocused: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(lipgloss.Color("#0284C7")),
		BucketSelectedBlurred: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#E2E8F0")).
			Background(lipgloss.Color("#334155")),

		PreviewHeader: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#7DD3FC")),
		ModalBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#38BDF8")).
			Padding(1, 2),
		DangerModal: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#F87171")).
			Padding(1, 2),
		ModalTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#38BDF8")),
		FieldLabel: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#E2E8F0")),
		KeyHintKey: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#38BDF8")),
		KeyHintDesc: lipgloss.NewStyle().
			Foreground(lipgloss.Color("#9CA3AF")),
		ToastSuccess: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#34D399")),
		ToastError: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#F87171")),
		Muted: lipgloss.NewStyle().
			Foreground(lipgloss.Color("#6B7280")),
	}
}
