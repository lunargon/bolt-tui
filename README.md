# Bolt TUI ( bolt-tui)

[![License](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Go Report Card](https://goreportcard.com/badge/github.com/lunargon/bolt-tui)](https://goreportcard.com/report/github.com/lunargon/bolt-tui)

A Terminal User Interface (TUI) for viewing and managing BoltDB files. Built with Go and the Bubbletea framework.

## Features

- 🗂️ **Interactive File Picker**: Browse and select BoltDB/bbolt files regardless of extension (toggle hidden files with `.`)
- 📊 **Database Browser & Nested Buckets**: View root buckets, drill down into nested sub-buckets with breadcrumbs, and paginate large buckets with cursor pagination
- 🔒 **Read-Only Mode (`-r` / `--read-only`)**: Inspect production backups safely with concurrent read-only locking
- ✏️ **Binary-Safe & Multiline Editing**: Automatic Hex fallback for non-UTF8 binary keys/values, multiline value editor (`Ctrl+S` to save), and safe zero-copy cloning
- ⌨️ **Keyboard Navigation**: Full keyboard support with intuitive shortcuts
- 🔍 **Help System**: Built-in help to guide you through available commands
- 📑 **Tab Navigation**: Organize your work with multiple tabs
- 🎨 **Multiple Display Modes**: View data as String (default), Base64, Base58, or Hex
- ⚙️ **Settings System**: Easy-to-use settings panel for customization
- ⚠️ **Enhanced Confirmations**: Clear warning dialogs for destructive operations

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

Run the application to open the file picker in the current directory:

```bash
./bolt-tui
```

In the file picker, you can select any BoltDB/bbolt file (regardless of extension, e.g. `.db`, `.bbolt`, or extensionless `db` files) and press `.` to toggle hidden files.

### CLI Options

Open a specific BoltDB file or start the picker in a directory directly via positional argument:

```bash
./bolt-tui /path/to/your/database.db
./bolt-tui /path/to/directory
```

Or using flags:

```bash
./bolt-tui -f /path/to/your/database.db
./bolt-tui -d /path/to/directory
./bolt-tui -d .
```

Open a database in read-only mode:

```bash
./bolt-tui -r /path/to/your/database.db
./bolt-tui --read-only
```

### Display Modes

The application supports multiple data display modes:
- **String** (default): Display raw string values
- **Base64**: Base64 encoded representation
- **Base58**: Base58 encoded representation (Bitcoin-style)
- **Hex**: Hexadecimal representation

Access display mode settings with `Ctrl+o`.

### Keyboard Shortcuts

#### General Navigation
| Key | Action |
|-----|--------|
| `↑/k` | Move up |
| `↓/j` | Move down |
| `←/h` | Move left |
| `→/l` | Move right |
| `Crtl+o` | Setting display mode |
| `Enter` | Select/Confirm |
| `Esc` | Go back/Cancel |
| `Ctrl+c` | Quit |
| `?` | Toggle help |

#### Tab Management
| Key | Action |
|-----|--------|
| `Tab` | Next tab |
| `Shift+Tab` | Previous tab |
| `1-9` | Select tab by number ( Not implement this) |

#### Bucket Operations
| Key | Action |
|-----|--------|
| `Ctrl+t` | Create new root bucket |
| `N` | Create nested sub-bucket in current bucket |
| `Ctrl+b` | Rename current bucket |
| `Ctrl+r` | Remove current bucket (recursive) |
| `Backspace` | Navigate up to parent bucket |
| `[` / `PgUp` | Previous page |
| `]` / `PgDn` | Next page |

#### Key-Value Operations
| Key | Action |
|-----|--------|
| `Ctrl+n` | Create new key |
| `Ctrl+e` | Rename selected key or sub-bucket |
| `Ctrl+d` | Delete selected key or sub-bucket |
| `Enter` | Open sub-bucket / Edit or inspect value |
| `Ctrl+s` | Save value in multiline editor |

## Project Structure

```
bolt-tui/
├── main.go              # Test entry point with file picker
├── cli/
│   └── main.go          # CLI entry point
├── src/
│   ├── app/             # TUI application logic
│   │   ├── model.go     # Main application model and core functions
│   │   ├── handles.go   # State-specific key handlers
│   │   ├── views.go     # UI rendering functions
│   │   ├── keymap.go    # Key binding definitions
│   │   ├── states.go    # State definitions and display modes
│   │   ├── helper.go    # Utility functions
│   │   └── styles/      # UI styling
│   │       └── styles.go
│   ├── bolt/            # BoltDB wrapper
│   │   └── bolt.go      # Database operations
│   └── cmd/             # CLI commands
│       └── main.go      # Cobra command definitions
├── seed/                # Database seeding utilities
│   └── seed.go
├── go.mod               # Go module definition
├── go.sum               # Go module checksums
└── README.md            # This file
```

## Architecture

The application follows a clean, modular architecture:

- **`model.go`**: Core application state and main Update/View functions
- **`handles.go`**: State-specific keyboard input handlers
- **`views.go`**: UI rendering functions for different states
- **`keymap.go`**: Centralized key binding definitions
- **`states.go`**: Application state definitions and display mode types
- **`helper.go`**: Utility functions for common operations

This separation of concerns makes the codebase maintainable and easy to extend.

## Dependencies

- **[bbolt](https://github.com/etcd-io/bbolt)** (`go.etcd.io/bbolt`) - Embedded key/value database
- **[Bubbletea](https://github.com/charmbracelet/bubbletea)** - TUI framework
- **[Bubbles](https://github.com/charmbracelet/bubbles)** - TUI components
- **[Lipgloss](https://github.com/charmbracelet/lipgloss)** - Style definitions
- **[Cobra](https://github.com/spf13/cobra)** - CLI framework
- **[Base58](https://github.com/mr-tron/base58)** - Base58 encoding/decoding

## Development

### Building

Build the main CLI application:
```bash
go build -o bolt-tui .
```

### Running Tests

Run unit tests:
```bash
go test ./...
```

Seed `my.db` for manual testing:
```bash
go run seed/seed.go
```

Run the main CLI application:
```bash
go run .
```

### Building for Different Platforms

```bash
# Linux
GOOS=linux GOARCH=amd64 go build -o bolt-tui-linux .

# macOS
GOOS=darwin GOARCH=amd64 go build -o bolt-tui-macos .

# Windows
GOOS=windows GOARCH=amd64 go build -o bolt-tui-windows.exe .
```

## Recent Improvements

- ✅ **Complete Code Refactoring**: Separated concerns into multiple files for better maintainability
- ✅ **Multiple Display Modes**: String, Base64, Base58, and Hex support
- ✅ **Settings System**: Easy-to-use settings panel (Ctrl+o)
- ✅ **Enhanced Confirmations**: Clear warning dialogs for delete operations
- ✅ **Better Text Input**: Fixed keyboard input handling for all text fields
- ✅ **Improved Focus Management**: Proper focus handling between table and text inputs

## Todo

- [ ] Add feature to jump tab with number (1-9 keys)
- [ ] Export/import functionality
- [ ] Search and filter capabilities

## Example
<img width="1013" alt="image" src="https://github.com/user-attachments/assets/f080a9ea-6bc1-4127-bd17-db4e0fbde708" />

## Contributing

1. Fork the repository
2. Create a feature branch (`git checkout -b feat/amazing-feature`)
3. Commit your changes (`git commit -m 'Add some amazing feature'`)
4. Push to the branch (`git push origin feat/amazing-feature`)
5. Open a Pull Request

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.

## Acknowledgments

- Built with [Charm](https://charm.sh/) TUI libraries
- Inspired by the need for a simple, interactive BoltDB browser
- Thanks to the Go community for excellent tooling and libraries
