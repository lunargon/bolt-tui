package tui

type state int

const (
	stateBuckets state = iota
	stateCreateBucket
	stateCreateSubBucket
	stateCreateKey
	stateEditValue
	stateViewValue
	stateEditBucket
	stateEditKey
	stateConfirmDelete
	stateConfirmDeleteBucket
	stateSettings
)

// DisplayMode represents how keys and values are formatted and edited.
type DisplayMode int

const (
	// DisplayString displays raw UTF-8 text when printable.
	DisplayString DisplayMode = iota
	// DisplayBase64 encodes bytes as standard Base64.
	DisplayBase64
	// DisplayBase58 encodes bytes as Base58.
	DisplayBase58
	// DisplayHex encodes bytes as hexadecimal.
	DisplayHex
)

// String returns the human-readable name of the DisplayMode.
func (d DisplayMode) String() string {
	switch d {
	case DisplayString:
		return "String"
	case DisplayBase64:
		return "Base64"
	case DisplayBase58:
		return "Base58"
	case DisplayHex:
		return "Hex"
	default:
		return "String"
	}
}
