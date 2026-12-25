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
// Open a database file or start the picker in a directory directly (read-only by default):
//
//	bolt-tui /path/to/database.db
//	bolt-tui /path/to/directory
//	bolt-tui --write /path/to/database.db
//	bolt-tui --snapshot /path/to/database.db
//	bolt-tui --connect /tmp/myapp-bolt.sock
//
// # Flags
//
//	-f, --file string      Path to BoltDB/bbolt file to open directly
//	-d, --dir string       Starting directory for the file picker
//	-c, --connect string   Connect to a live pkg/boltdebug Unix socket or TCP address
//	-w, --write            Open the database in read-write mode (default is read-only)
//	-r, --read-only        Open the database in safe read-only mode (default)
//	    --snapshot         Open a point-in-time CoW snapshot copy (read-only)
//	    --no-snapshot      Disable automatic snapshot fallback when the file is locked
//	-v, --version          Print version information
//	-h, --help             Show help
//
// # Key Features
//
//   - Lazygit-inspired 3-pane workspace ([1] Buckets, [2] Keys, [3] Live Preview)
//   - Smart Auto-Decoder (pretty JSON, Gzip decompression, schema-less Protobuf wire, uint64/timestamps, canonical Hexdump)
//   - Single-key shortcuts (a, n, e, E, r, d, y, m, ?, q) with universal Enter-to-save editing
//   - Powered by go.etcd.io/bbolt with pre-open magic-header validation
//   - Read-only by default (-w / --write to edit) with automatic CoW snapshot fallback on locked files (Ctrl+R to refresh)
//   - Zero-copy live debugging via the lightweight pkg/boltdebug sidecar package (--connect)
//   - Recursive nested bucket drill-down and single-transaction cursor pagination
package main
