// Bolt-tui is a Terminal User Interface (TUI) for browsing, inspecting, and
// managing BoltDB / bbolt (go.etcd.io/bbolt) database files.
//
// # Installation
//
// Install directly using Go:
//
//	go install github.com/lunargon/bolt-tui@latest
//
// Or build from source:
//
//	git clone https://github.com/lunargon/bolt-tui.git
//	cd bolt-tui
//	go build -o bolt-tui .
//
// # Usage
//
// Launch the interactive file picker in the current directory:
//
//	bolt-tui
//
// Open a database file or start the picker in a directory directly:
//
//	bolt-tui /path/to/database.db
//	bolt-tui /path/to/directory
//	bolt-tui --read-only /path/to/database.db
//
// # Flags
//
//	-f, --file string   Path to BoltDB/bbolt file to open directly
//	-d, --dir string    Starting directory for the file picker
//	-r, --read-only     Open the database in safe read-only mode
//	-v, --version       Print version information
//	-h, --help          Show help
//
// # Key Features
//
//   - Lazygit-inspired 3-pane workspace ([1] Buckets, [2] Keys, [3] Live Preview)
//   - Smart Auto-Decoder (pretty JSON, Gzip decompression, schema-less Protobuf wire, uint64/timestamps, canonical Hexdump)
//   - Single-key shortcuts (a, n, e, E, r, d, y, m, ?, q) with universal Enter-to-save editing
//   - Powered by go.etcd.io/bbolt with pre-open magic-header validation
//   - Safe read-only mode (-r / --read-only) allowing concurrent inspection
//   - Recursive nested bucket drill-down and single-transaction cursor pagination
package main
