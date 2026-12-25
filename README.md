# bolt-tui

[![PkgGoDev](https://pkg.go.dev/badge/github.com/lunargon/bolt-tui)](https://pkg.go.dev/github.com/lunargon/bolt-tui)
[![CI](https://github.com/lunargon/bolt-tui/actions/workflows/ci.yml/badge.svg)](https://github.com/lunargon/bolt-tui/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/lunargon/bolt-tui)](https://goreportcard.com/report/github.com/lunargon/bolt-tui)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

A fast, `lazygit`-style Terminal User Interface (TUI) for browsing, inspecting, and managing **BoltDB / bbolt** (`go.etcd.io/bbolt`) database files — built with Go and the [Charm](https://charm.sh/) ecosystem.

![bolt-tui demo](./docs/assets/demo.gif)

<details>
<summary>Static workspace screenshot</summary>

![bolt-tui workspace](./docs/assets/screenshot.png)

</details>

## Why `bolt-tui`?

- **3-Pane `lazygit`-Style Workspace**: Navigate `[1] Buckets`, `[2] Keys`, and `[3] Live Preview` side-by-side (`1`/`2`/`3` or `Tab` to focus, `b`/`p` to toggle panes).
- **Smart Auto-Decoder Preview**: Automatically detects and renders **Pretty JSON**, **Gzip-compressed JSON/text**, **schema-less Protobuf wire format**, **8-byte `uint64` / Unix timestamps**, **UTF-8 strings**, and **canonical `xxd` Hexdumps** as you move the cursor.
- **Single-Key Shortcuts & Universal `Enter` = Save**: Intuitive single-key commands (`a`, `n`, `e`, `E`, `r`, `d`, `y`, `m`, `?`, `q`). Create a Key + Value in a single step, edit values with `Enter` saving immediately (`Alt+Enter` for multiline), or press `E` to edit in `$EDITOR`.
- **Modern `go.etcd.io/bbolt` Engine**: `bbolt` v1.5+ backend with pre-open magic-header validation (`0xED0CDAED`) and memory-safe `bytes.Clone` transaction isolation.
- **Safe Read-Only Mode (`-r` / `--read-only`)**: Inspect production backups and shared databases concurrently with read-only locking and write-protected TUI guards.
- **Recursive Nested Buckets & Large DB Pagination**: Drill down into nested sub-buckets with breadcrumbs and paginate large buckets (`[` / `]`) in a single transaction.
- **Unrestricted File Picker**: Open `.db`, `.bbolt`, `.bolt`, or extensionless files (like etcd's `db`), with `.` to toggle hidden files.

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

Open a database file or start the picker in a specific directory directly (read-only by default):

```bash
bolt-tui /path/to/your/database.db
bolt-tui /path/to/directory
```

Opt into read-write mode explicitly with `-w` / `--write`:

```bash
bolt-tui -w /path/to/your/database.db
```

Inspect a live database locked by another process using a point-in-time CoW snapshot (`--snapshot` is explicit; read-only mode also falls back automatically when hitting `ErrTimeout` unless `--no-snapshot` is passed):

```bash
bolt-tui --snapshot /path/to/live.db
```

### CLI Flags

| Flag | Description |
|------|-------------|
| `[file-or-directory]` | Optional positional path to open a file directly or start the picker in a directory |
| `-f, --file string` | Path to a BoltDB/bbolt file to open directly |
| `-d, --dir string` | Starting directory for the file picker (use `.` for current directory) |
| `-c, --connect string` | Connect to a live `pkg/boltdebug` Unix socket or TCP address |
| `-w, --write` | Open database in read-write mode (default is read-only) |
| `-r, --read-only` | Open database in read-only mode (default; kept for compatibility) |
| `--snapshot` | Open a point-in-time CoW snapshot copy of the database (read-only) |
| `--no-snapshot` | Disable automatic snapshot fallback when the database file is locked |
| `-v, --version` | Print version information |
| `-h, --help` | Show CLI help |

### Live Debugging (`--snapshot` & `pkg/boltdebug`)

When another Go service holds an exclusive write lock (`LOCK_EX`) on a `bbolt` database, you have two safe ways to inspect it live:

1. **Zero-config CoW Snapshot (`--snapshot` / auto-fallback)**:
   Opening a locked file in default read-only mode automatically clones a point-in-time snapshot (`clonefile` on APFS, `FICLONE` on Linux Btrfs/XFS, or stream copy elsewhere) and cleans it up on exit. Press `Ctrl+r` / `F5` to refresh.

2. **Zero-copy Live Sidecar (`pkg/boltdebug`)**:
   Embed the lightweight, zero-TUI-dependency package in your Go service (dev/troubleshooting):

   ```go
   import "github.com/lunargon/bolt-tui/pkg/boltdebug"

   srv, err := boltdebug.ListenUnix(ctx, db, "/tmp/myapp-bolt.sock", boltdebug.Options{
       AllowWrite: false, // keep read-only unless intentionally mutating dev data
   })
   if err != nil {
       log.Fatal(err)
   }
   defer srv.Close()
   ```

   Then connect directly to the open `*bbolt.DB` in real time:

   ```bash
   bolt-tui --connect /tmp/myapp-bolt.sock
   # or with loopback TCP:
   bolt-tui --connect tcp://127.0.0.1:9456
   ```

### Display & Decode Modes

Press `m` to cycle modes instantly (or `M` / `Ctrl+o` to open the mode menu):

- **Auto** (default): Auto-detects Gzip, JSON, UTF-8, 8-byte integers/timestamps, Protobuf wire format, or Hexdump.
- **String**: Displays printable UTF-8 text (falls back to Hexdump for binary).
- **Hex**: Canonical `xxd`-style Hexdump (and Hex input when editing).
- **Base64**: Standard Base64 encoding.
- **Base58**: Bitcoin-style Base58 encoding.

### Keyboard Shortcuts

#### File Picker
| Key | Action |
|-----|--------|
| `↑/k`, `↓/j` | Move cursor |
| `Enter` | Open directory or select BoltDB file |
| `.` | Toggle hidden files |
| `q`, `Ctrl+c` | Quit |

#### Workspace & Navigation
| Key | Action |
|-----|--------|
| `1`, `2`, `3` / `Tab`, `Shift+Tab` | Switch focus between Buckets, Keys, and Preview panes |
| `b` / `p` | Toggle Buckets sidebar / Live Preview pane |
| `j`/`↓`, `k`/`↑` | Move cursor (or scroll Preview when `[3]` is focused) |
| `Enter` / `l` | Open sub-bucket, edit value (or focus Preview in read-only mode) |
| `Backspace` / `h` | Navigate up to parent bucket (or focus Buckets pane) |
| `[` / `PgUp`, `]` / `PgDn` | Previous / next page |
| `m` / `M` | Cycle display mode / Open mode selector |
| `Ctrl+r` / `F5` | Refresh CoW snapshot or reload current view |
| `?` | Toggle keyboard shortcuts modal |
| `q`, `Ctrl+c` | Quit |

#### Editing & Clipboard Operations
| Key | Action |
|-----|--------|
| `a` | Add root bucket (in `[1]`) or 1-step Key + Value (in `[2]`) |
| `n` | Create nested sub-bucket inside current bucket |
| `e` | Edit selected key's value (`Enter` saves, `Alt+Enter` inserts newline) |
| `E` | Open selected key's value in external `$EDITOR` (`vim`, `nvim`, `code --wait`, ...) |
| `r` / `R` | Rename selected item / Rename current bucket |
| `d` / `D` | Delete selected item / Delete current bucket (`y`/`Enter` confirms) |
| `y` / `Y` | Copy value / Copy key to system clipboard |

## Project Architecture

```text
bolt-tui/
├── .github/workflows/ci.yml   # Format, vet, race tests, and build CI
├── doc.go                     # Package GoDoc for pkg.go.dev
├── main.go                    # Root CLI entrypoint
├── pkg/
│   └── boltdebug/             # Zero-TUI-dependency live debug sidecar server
├── internal/
│   ├── cli/                   # Cobra command, flags, and file picker
│   ├── decoder/               # Auto-decoder (JSON, Gzip, Protobuf, uint64, Hexdump)
│   ├── remote/                # boltdebug HTTP+JSON client implementing store.Backend
│   ├── store/                 # Memory-safe bbolt wrapper, CoW snapshots, validation
│   ├── tui/                   # 3-pane Bubble Tea model, handlers, views, keymaps
│   │   └── styles/            # High-contrast Lip Gloss theme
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

# Seed a sample my.db with nested buckets, JSON, Gzip, Protobuf, and binary data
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
