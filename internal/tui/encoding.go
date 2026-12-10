package tui

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lunargon/bolt-tui/internal/store"
	"github.com/mr-tron/base58"
)

const maxPreviewBytes = 256

func isPrintableUTF8(b []byte, allowNewlines bool) bool {
	if !utf8.Valid(b) {
		return false
	}
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size == 1 {
			return false
		}
		if r == '\t' {
			i += size
			continue
		}
		if allowNewlines && (r == '\n' || r == '\r') {
			i += size
			continue
		}
		if unicode.IsControl(r) {
			return false
		}
		i += size
	}
	return true
}

func formatKeyLabel(key []byte, isBucket bool) string {
	var name string
	if isPrintableUTF8(key, false) {
		name = string(key)
	} else {
		name = "0x" + hex.EncodeToString(key)
	}
	if isBucket {
		return "📁 " + name
	}
	return name
}

func formatBucketSegment(seg []byte) string {
	return formatKeyLabel(seg, false)
}

func formatBucketPath(path store.BucketPath) string {
	if len(path) == 0 {
		return "(root)"
	}
	parts := make([]string, len(path))
	for i, seg := range path {
		parts[i] = formatBucketSegment(seg)
	}
	return strings.Join(parts, " / ")
}

func formatValuePreview(val []byte, isBucket bool, mode DisplayMode) string {
	if isBucket {
		return "<sub-bucket>"
	}

	truncated := len(val) > maxPreviewBytes
	preview := val
	if truncated {
		preview = val[:maxPreviewBytes]
	}
	suffix := ""
	if truncated {
		suffix = "…"
	}

	switch mode {
	case DisplayBase64:
		return base64.StdEncoding.EncodeToString(preview) + suffix
	case DisplayBase58:
		return base58.Encode(preview) + suffix
	case DisplayHex:
		return hex.EncodeToString(preview) + suffix
	default:
		if !isPrintableUTF8(val, true) {
			return fmt.Sprintf("<binary %dB> 0x%s%s", len(val), hex.EncodeToString(preview), suffix)
		}
		// Avoid splitting a multi-byte UTF-8 rune at the truncation boundary.
		for len(preview) > 0 && !utf8.Valid(preview) {
			preview = preview[:len(preview)-1]
		}
		s := string(preview)
		s = strings.ReplaceAll(s, "\r\n", " ↵ ")
		s = strings.ReplaceAll(s, "\n", " ↵ ")
		s = strings.ReplaceAll(s, "\r", " ↵ ")
		return s + suffix
	}
}

func encodeForEditor(raw []byte, preferred DisplayMode, allowNewlines bool) (text string, usedMode DisplayMode, autoHex bool) {
	if preferred == DisplayString && !isPrintableUTF8(raw, allowNewlines) {
		return hex.EncodeToString(raw), DisplayHex, true
	}

	switch preferred {
	case DisplayBase64:
		return base64.StdEncoding.EncodeToString(raw), DisplayBase64, false
	case DisplayBase58:
		return base58.Encode(raw), DisplayBase58, false
	case DisplayHex:
		return hex.EncodeToString(raw), DisplayHex, false
	default:
		return string(raw), DisplayString, false
	}
}

func stripWhitespace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

func decodeFromEditor(text string, mode DisplayMode) ([]byte, error) {
	switch mode {
	case DisplayHex:
		cleaned := stripWhitespace(text)
		cleaned = strings.TrimPrefix(cleaned, "0x")
		cleaned = strings.TrimPrefix(cleaned, "0X")
		decoded, err := hex.DecodeString(cleaned)
		if err != nil {
			return nil, fmt.Errorf("invalid hex input: %w", err)
		}
		return decoded, nil
	case DisplayBase64:
		cleaned := stripWhitespace(text)
		decoded, err := base64.StdEncoding.DecodeString(cleaned)
		if err != nil {
			return nil, fmt.Errorf("invalid base64 input: %w", err)
		}
		return decoded, nil
	case DisplayBase58:
		cleaned := stripWhitespace(text)
		if cleaned == "" {
			return []byte{}, nil
		}
		decoded, err := base58.Decode(cleaned)
		if err != nil {
			return nil, fmt.Errorf("invalid base58 input: %w", err)
		}
		return decoded, nil
	default:
		return []byte(text), nil
	}
}
