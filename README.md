# bolt-tui

[![PkgGoDev](https://pkg.go.dev/badge/github.com/lunargon/bolt-tui)](https://pkg.go.dev/github.com/lunargon/bolt-tui)
[![CI](https://github.com/lunargon/bolt-tui/actions/workflows/ci.yml/badge.svg)](https://github.com/lunargon/bolt-tui/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/lunargon/bolt-tui)](https://goreportcard.com/report/github.com/lunargon/bolt-tui)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

A fast, safe Terminal User Interface (TUI) for browsing, inspecting, and managing **BoltDB / bbolt** (`go.etcd.io/bbolt`) database files — built with Go and the [Charm](https://charm.sh/) ecosystem.

![bolt-tui screenshot](https://github.com/user-attachments/assets/f080a9ea-6bc1-4127-bd17-db4e0fbde708)

## Why `bolt-tui`?

- **Modern `go.etcd.io/bbolt` Engine**: Actively maintained `bbolt` v1.5+ backend with pre-open magic-header validation (`0xED0CDAED`) so non-Bolt or empty files are rejected safely before touching disk.
- **Safe Read-Only Mode (`-r` / `--read-only`)**: Inspect production backups and shared databases concurrently with read-only locking and write-protected TUI guards.
- **Recursive Nested Buckets**: Drill down into nested sub-buckets with breadcrumb navigation (`Bucket: users / profiles / 2026`) and rename/delete buckets recursively without losing child data or bucket sequences.
- **Built for Large Databases**: Single-transaction cursor pagination (`[` / `]`) avoids N+1 reads and memory-maps safely via `bytes.Clone`.
- **Binary-Safe & Multiline Editing**: Automatically detects non-UTF8 binary keys/values and falls back to Hex editing (`String`, `Base64`, `Base58`, and `Hex` display modes supported).
- **Unrestricted File Picker**: Browse and open `.db`, `.bbolt`, `.bolt`, or extensionless files (like etcd's `db` snapshot), with `.` to toggle hidden files.

## Installation

### Prerequisites

- Go 1.25 or higher

### Install with Go

```bash
go install github.com/lunargon/bolt-tui@latest
```

### Build From Source

```bash
git clone https://github.com/lunargon/bolt-tui.git
cd bolt-tui
go build -o bolt-tui .
```

## Usage

### Basic Usage

Open the interactive file picker in the current working directory:

```bash
bolt-tui
```

Open a database file or start the picker in a specific directory directly:

```bash
bolt-tui /path/to/your/database.db
bolt-tui /path/to/directory
```

Open safely in read-only mode:

```bash
bolt-tui -r /path/to/your/database.db
bolt-tui --read-only
```

### CLI Flags

| Flag | Description |
|------|-------------|
| `[file-or-directory]` | Optional positional path to open a file directly or start the picker in a directory |
| `-f, --file string` | Path to a BoltDB/bbolt file to open directly |
| `-d, --dir string` | Starting directory for the file picker (use `.` for current directory) |
| `-r, --read-only` | Open database in read-only mode |
| `-v, --version` | Print version information |
| `-h, --help` | Show CLI help |

### Display Modes

Press `Ctrl+o` in the TUI to switch how values (and encoded keys/values during edits) are rendered:

- **String** (default): Displays printable UTF-8 text; binary values are summarized as `<binary NB> 0x...` and automatically edited in Hex.
- **Base64**: Standard Base64 encoding.
- **Base58**: Bitcoin-style Base58 encoding.
- **Hex**: Hexadecimal encoding.

### Keyboard Shortcuts

#### File Picker
| Key | Action |
|-----|--------|
| `↑/k`, `↓/j` | Move cursor |
| `Enter` | Open directory or select BoltDB file |
| `.` | Toggle hidden files |
| `q`, `Ctrl+c` | Quit |

#### Database Browser & Navigation
| Key | Action |
|-----|--------|
| `↑/k`, `↓/j` | Move cursor |
| `Tab` / `Shift+Tab` | Switch next / previous root bucket tab |
| `Enter` | Open sub-bucket or edit/inspect selected key's value |
| `Backspace` | Navigate up to parent bucket |
| `[` / `PgUp`, `]` / `PgDn` | Previous / next page |
| `Ctrl+o` | Open display mode settings |
| `?` | Toggle help |
| `Esc` | Cancel modal / navigate up from nested bucket |
| `Ctrl+c` | Quit |

#### Bucket & Key-Value Operations
| Key | Action |
|-----|--------|
| `Ctrl+t` | Create new root bucket |
| `N` | Create nested sub-bucket in current bucket |
| `Ctrl+b` | Rename current bucket |
| `Ctrl+r` | Remove current bucket (recursive) |
| `Ctrl+n` | Create new key in current bucket |
| `Ctrl+e` | Rename selected key or sub-bucket |
| `Ctrl+d` | Delete selected key or sub-bucket |
| `Ctrl+s` | Save value in multiline editor |

## Project Architecture

```text
bolt-tui/
├── .github/workflows/ci.yml   # Format, vet, race tests, and build CI
├── doc.go                     # Package GoDoc for pkg.go.dev
├── main.go                    # Root CLI entrypoint
├── internal/
│   ├── cli/                   # Cobra command, flags, and file picker
│   ├── store/                 # Memory-safe bbolt wrapper, pagination, validation
│   ├── tui/                   # Bubble Tea model, handlers, views, keymaps, encoding
│   │   └── styles/            # Lip Gloss theme definitions
│   └── seed/                  # Sample database generator for manual testing
├── go.mod
├── go.sum
└── README.md
```

## Development

```bash
# Format code
gofmt -s -w .

# Static analysis and unit tests (with race detector)
go vet ./...
go test -v -race ./...

# Seed a sample my.db with nested buckets and binary data for local testing
go run ./internal/seed

# Run from source
go run .
```

### Cross-Compiling

```bash
# Linux
GOOS=linux GOARCH=amd64 go build -o bolt-tui-linux .

# macOS (Apple Silicon)
GOOS=darwin GOARCH=arm64 go build -o bolt-tui-macos .

# Windows
GOOS=windows GOARCH=amd64 go build -o bolt-tui-windows.exe .
```

## Contributing

1. Fork the repository
2. Create a feature branch (`git checkout -b feat/amazing-feature`)
3. Commit your changes (`git commit -m 'feat: add amazing feature'`)
4. Push to the branch (`git push origin feat/amazing-feature`)
5. Open a Pull Request

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.
