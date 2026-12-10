package tui

type paneFocus int

const (
	focusBuckets paneFocus = iota
	focusKeys
	focusPreview
)

type state int

const (
	stateBrowse state = iota
	stateAddBucket
	stateAddSubBucket
	stateAddKey
	stateEditValue
	stateRenameBucket
	stateRenameKey
	stateConfirmDelete
	stateModeSelect
	stateHelp
)

type addKeyField int

const (
	addFieldKey addKeyField = iota
	addFieldVal
)
