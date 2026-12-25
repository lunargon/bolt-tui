package tui

import "github.com/charmbracelet/bubbles/key"

// KeyMap defines the single-key lazygit-style shortcuts used across bolt-tui.
type KeyMap struct {
	Up           key.Binding
	Down         key.Binding
	Left         key.Binding
	Right        key.Binding
	Enter        key.Binding
	Esc          key.Binding
	Back         key.Binding
	Pane1        key.Binding
	Pane2        key.Binding
	Pane3        key.Binding
	NextPane     key.Binding
	PrevPane     key.Binding
	ToggleBucket key.Binding
	TogglePrev   key.Binding
	PrevPage     key.Binding
	NextPage     key.Binding
	Add          key.Binding
	NewSubBucket key.Binding
	Edit         key.Binding
	ExtEditor    key.Binding
	Rename       key.Binding
	RenameBucket key.Binding
	Delete       key.Binding
	DeleteBucket key.Binding
	YankValue    key.Binding
	YankKey      key.Binding
	CycleMode    key.Binding
	SelectMode   key.Binding
	Refresh      key.Binding
	Help         key.Binding
	Quit         key.Binding
}

// DefaultKeyMap returns the default single-key shortcuts for bolt-tui.
func DefaultKeyMap() KeyMap {
	return KeyMap{
		Up: key.NewBinding(
			key.WithKeys("up", "k"),
			key.WithHelp("k/↑", "move up"),
		),
		Down: key.NewBinding(
			key.WithKeys("down", "j"),
			key.WithHelp("j/↓", "move down"),
		),
		Left: key.NewBinding(
			key.WithKeys("left", "h"),
			key.WithHelp("h/←", "left / parent"),
		),
		Right: key.NewBinding(
			key.WithKeys("right", "l"),
			key.WithHelp("l/→", "right / open"),
		),
		Enter: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "open / save"),
		),
		Esc: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "cancel / back"),
		),
		Back: key.NewBinding(
			key.WithKeys("backspace"),
			key.WithHelp("backspace", "up bucket"),
		),
		Pane1: key.NewBinding(
			key.WithKeys("1"),
			key.WithHelp("1", "focus buckets"),
		),
		Pane2: key.NewBinding(
			key.WithKeys("2"),
			key.WithHelp("2", "focus keys"),
		),
		Pane3: key.NewBinding(
			key.WithKeys("3"),
			key.WithHelp("3", "focus preview"),
		),
		NextPane: key.NewBinding(
			key.WithKeys("tab"),
			key.WithHelp("tab", "next pane"),
		),
		PrevPane: key.NewBinding(
			key.WithKeys("shift+tab"),
			key.WithHelp("shift+tab", "prev pane"),
		),
		ToggleBucket: key.NewBinding(
			key.WithKeys("b"),
			key.WithHelp("b", "toggle buckets pane"),
		),
		TogglePrev: key.NewBinding(
			key.WithKeys("p"),
			key.WithHelp("p", "toggle preview pane"),
		),
		PrevPage: key.NewBinding(
			key.WithKeys("[", "pgup"),
			key.WithHelp("[", "prev page"),
		),
		NextPage: key.NewBinding(
			key.WithKeys("]", "pgdown"),
			key.WithHelp("]", "next page"),
		),
		Add: key.NewBinding(
			key.WithKeys("a"),
			key.WithHelp("a", "add bucket / key+value"),
		),
		NewSubBucket: key.NewBinding(
			key.WithKeys("n", "N"),
			key.WithHelp("n", "new sub-bucket"),
		),
		Edit: key.NewBinding(
			key.WithKeys("e"),
			key.WithHelp("e", "edit value"),
		),
		ExtEditor: key.NewBinding(
			key.WithKeys("E"),
			key.WithHelp("E", "open in $EDITOR"),
		),
		Rename: key.NewBinding(
			key.WithKeys("r"),
			key.WithHelp("r", "rename selected"),
		),
		RenameBucket: key.NewBinding(
			key.WithKeys("R"),
			key.WithHelp("R", "rename current bucket"),
		),
		Delete: key.NewBinding(
			key.WithKeys("d"),
			key.WithHelp("d", "delete selected"),
		),
		DeleteBucket: key.NewBinding(
			key.WithKeys("D"),
			key.WithHelp("D", "delete current bucket"),
		),
		YankValue: key.NewBinding(
			key.WithKeys("y"),
			key.WithHelp("y", "copy value"),
		),
		YankKey: key.NewBinding(
			key.WithKeys("Y"),
			key.WithHelp("Y", "copy key"),
		),
		CycleMode: key.NewBinding(
			key.WithKeys("m"),
			key.WithHelp("m", "cycle display mode"),
		),
		SelectMode: key.NewBinding(
			key.WithKeys("M", "ctrl+o"),
			key.WithHelp("M", "choose display mode"),
		),
		Refresh: key.NewBinding(
			key.WithKeys("ctrl+r", "f5"),
			key.WithHelp("ctrl+r", "refresh view/snapshot"),
		),
		Help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "help"),
		),
		Quit: key.NewBinding(
			key.WithKeys("q", "ctrl+c"),
			key.WithHelp("q", "quit"),
		),
	}
}
