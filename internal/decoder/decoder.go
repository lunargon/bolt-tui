// Package decoder provides format detection, smart pretty-printing, canonical
// hexdumps, schema-less protobuf wire decoding, and lossless round-trip editing
// helpers for BoltDB/bbolt keys and values.
package decoder

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lunargon/bolt-tui/internal/store"
	"github.com/mr-tron/base58"
)

const (
	maxInspectBytes     = 64 * 1024
	maxGzipDecompress   = 512 * 1024
	maxTablePreviewSize = 128
	maxProtobufDepth    = 3

	// maxPrettyJSONBytes is the largest value that is validated and
	// pretty-printed as JSON; larger values are only sniffed and shown raw.
	maxPrettyJSONBytes = 256 * 1024
	// maxPreviewBodyBytes and maxPreviewBodyLines cap the formatted preview
	// body in every mode.
	maxPreviewBodyBytes = 64 * 1024
	maxPreviewBodyLines = 2000
	// maxBase58PreviewBytes bounds the Base58 preview input: Base58 encoding
	// is quadratic (64KB took ~5s, freezing the UI on a cursor move).
	maxBase58PreviewBytes = 2 * 1024
)

// Mode controls how values (and encoded keys/values) are displayed and edited.
type Mode int

const (
	// ModeAuto automatically detects Gzip, JSON, UTF-8, 8-byte integers/timestamps,
	// Protobuf wire format, or raw binary Hexdump.
	ModeAuto Mode = iota
	// ModeString displays values as raw UTF-8 text (falling back to hexdump for binary).
	ModeString
	// ModeHex displays values in canonical hexadecimal dump format.
	ModeHex
	// ModeBase64 displays values encoded as Base64.
	ModeBase64
	// ModeBase58 displays values encoded as Bitcoin-style Base58.
	ModeBase58
)

// AllModes returns all supported display modes in UI selection order.
func AllModes() []Mode {
	return []Mode{ModeAuto, ModeString, ModeHex, ModeBase64, ModeBase58}
}

// String returns the human-readable name of the Mode.
func (m Mode) String() string {
	switch m {
	case ModeAuto:
		return "Auto"
	case ModeString:
		return "String"
	case ModeHex:
		return "Hex"
	case ModeBase64:
		return "Base64"
	case ModeBase58:
		return "Base58"
	default:
		return "Auto"
	}
}

// Next returns the next display mode when cycling with the 'm' shortcut.
func (m Mode) Next() Mode {
	modes := AllModes()
	for i, candidate := range modes {
		if candidate == m {
			return modes[(i+1)%len(modes)]
		}
	}
	return ModeAuto
}

// IsPrintableUTF8 reports whether b is valid UTF-8 free of control characters
// (tabs are allowed; newlines are allowed when allowNewlines is true).
func IsPrintableUTF8(b []byte, allowNewlines bool) bool {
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

// FormatKeyLabel renders a raw key or sub-bucket name safely for display.
func FormatKeyLabel(key []byte, isBucket bool) string {
	var name string
	if IsPrintableUTF8(key, false) {
		name = string(key)
	} else {
		name = "0x" + hex.EncodeToString(key)
	}
	if isBucket {
		return "📁 " + name
	}
	return name
}

// FormatBucketSegment renders a single bucket name safely.
func FormatBucketSegment(seg []byte) string {
	return FormatKeyLabel(seg, false)
}

// FormatBucketPath joins a BucketPath into a breadcrumb string.
func FormatBucketPath(path store.BucketPath) string {
	if len(path) == 0 {
		return "(root)"
	}
	parts := make([]string, len(path))
	for i, seg := range path {
		parts[i] = FormatBucketSegment(seg)
	}
	return strings.Join(parts, " / ")
}

// FormatByteSize returns a compact human-readable byte size.
func FormatByteSize(n int) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%dB", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1fKB", float64(n)/1024.0)
	default:
		return fmt.Sprintf("%.1fMB", float64(n)/(1024.0*1024.0))
	}
}

// IsJSON reports whether b looks like a JSON object or array. Values up to
// maxPrettyJSONBytes are fully validated; larger ones are only sniffed (first
// and last non-space characters are matching braces or brackets), because
// validating megabytes of JSON on every cursor move stalls the UI.
func IsJSON(b []byte) bool {
	isJSON, _ := sniffJSON(b)
	return isJSON
}

// sniffJSON reports whether b looks like a JSON object or array, and whether
// that was confirmed by json.Valid (only done up to maxPrettyJSONBytes).
func sniffJSON(b []byte) (isJSON, validated bool) {
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) < 2 {
		return false, false
	}
	first, last := trimmed[0], trimmed[len(trimmed)-1]
	if (first != '{' || last != '}') && (first != '[' || last != ']') {
		return false, false
	}
	if len(trimmed) > maxPrettyJSONBytes {
		return true, false
	}
	return json.Valid(trimmed), true
}

func prettyJSON(b []byte) (string, bool) {
	var out bytes.Buffer
	if err := json.Indent(&out, bytes.TrimSpace(b), "", "  "); err != nil {
		return "", false
	}
	return out.String(), true
}

// textSample returns the head of val used for text detection (at most
// maxInspectBytes, cut on a rune boundary) and whether it is printable UTF-8.
// Only the sample is scanned, so detection cost does not grow with the value.
func textSample(val []byte) ([]byte, bool) {
	if len(val) <= maxInspectBytes {
		return val, IsPrintableUTF8(val, true)
	}
	sample := trimPartialRune(val[:maxInspectBytes])
	return sample, IsPrintableUTF8(sample, true)
}

// DetectSummary returns a compact type-and-size summary for the keys table column.
func DetectSummary(val []byte, isBucket bool) string {
	if isBucket {
		return "sub-bucket"
	}
	if len(val) == 0 {
		return "empty • 0B"
	}

	size := FormatByteSize(len(val))

	if plain, truncated, ok := tryGunzip(val); ok {
		if truncated {
			return "Gzip (truncated) • " + size
		}
		if isJSON, validated := sniffJSON(plain); isJSON {
			if !validated {
				return "Gzip+JSON? • " + size
			}
			return "Gzip+JSON • " + size
		}
		return "Gzip • " + size
	}

	if isJSON, validated := sniffJSON(val); isJSON {
		if !validated {
			return "JSON? • " + size
		}
		return "JSON • " + size
	}

	if _, printable := textSample(val); printable {
		return "String • " + size
	}

	if fields, ok := tryDecodeProtobuf(val, 0); ok && (len(val) != 8 || hasStructuredProtoField(fields)) {
		return "Proto • " + size
	}

	if len(val) == 8 {
		return "uint64 • 8B"
	}

	return "Binary • " + size
}

// FormatTablePreview renders a single-line value preview used when the Preview pane is hidden.
func FormatTablePreview(val []byte, isBucket bool, mode Mode) string {
	if isBucket {
		return "<sub-bucket>"
	}
	if len(val) == 0 {
		return ""
	}

	truncated := len(val) > maxTablePreviewSize
	preview := val
	if truncated {
		preview = val[:maxTablePreviewSize]
	}
	suffix := ""
	if truncated {
		suffix = "…"
	}

	switch mode {
	case ModeBase64:
		return base64.StdEncoding.EncodeToString(preview) + suffix
	case ModeBase58:
		return base58.Encode(preview) + suffix
	case ModeHex:
		return hex.EncodeToString(preview) + suffix
	default:
		_, printable := textSample(val)
		if mode == ModeAuto {
			if plain, truncated, ok := tryGunzip(val); ok {
				if truncated {
					return "[gzip (truncated)] " + singleLineUTF8Preview(trimPartialRune(plain))
				}
				return "[gzip] " + singleLineUTF8Preview(plain)
			}
			if len(val) == 8 && !printable {
				be := binary.BigEndian.Uint64(val)
				return fmt.Sprintf("u64:%d (0x%x)", be, be)
			}
		}
		if !printable {
			return fmt.Sprintf("<binary %s> 0x%s%s", FormatByteSize(len(val)), hex.EncodeToString(preview), suffix)
		}
		return singleLineUTF8Preview(val)
	}
}

func singleLineUTF8Preview(val []byte) string {
	if _, printable := textSample(val); !printable {
		preview := val
		if len(preview) > maxTablePreviewSize {
			preview = preview[:maxTablePreviewSize]
		}
		return fmt.Sprintf("<binary %s> 0x%s", FormatByteSize(len(val)), hex.EncodeToString(preview))
	}
	truncated := len(val) > maxTablePreviewSize
	preview := val
	if truncated {
		preview = trimPartialRune(val[:maxTablePreviewSize])
	}
	s := string(preview)
	s = strings.ReplaceAll(s, "\r\n", " ↵ ")
	s = strings.ReplaceAll(s, "\n", " ↵ ")
	s = strings.ReplaceAll(s, "\r", " ↵ ")
	if truncated {
		s += "…"
	}
	return s
}

// FormatPreview returns a human-readable format header and rich multi-line preview body
// for the Live Value Inspector pane.
//
// Detection only looks at the first maxInspectBytes of a value, JSON larger than
// maxPrettyJSONBytes is shown raw instead of pretty-printed, and the body is capped
// at maxPreviewBodyLines lines / maxPreviewBodyBytes bytes in every mode, so a
// single huge value cannot stall the UI.
func FormatPreview(val []byte, isBucket bool, mode Mode) (header string, body string) {
	header, body, note := formatPreview(val, isBucket, mode)

	var notes []string
	if capped, ok := capPreviewBody(body); ok {
		body = capped
		notes = append(notes, fmt.Sprintf("... preview limited to %d lines / %s", maxPreviewBodyLines, FormatByteSize(maxPreviewBodyBytes)))
	}
	if note != "" {
		notes = append(notes, note)
	}
	if len(notes) > 0 {
		body += "\n\n" + strings.Join(notes, "\n")
	}
	return header, body
}

// formatPreview builds the uncapped preview. note, if any, explains which part
// of the value the body covers and is appended after capping.
func formatPreview(val []byte, isBucket bool, mode Mode) (header, body, note string) {
	if isBucket {
		return "Sub-bucket", "Press Enter or l to open this sub-bucket.", ""
	}
	if len(val) == 0 {
		return "Empty (0B)", "<empty>", ""
	}

	rawSize := FormatByteSize(len(val))
	sample := val
	if len(sample) > maxInspectBytes {
		sample = val[:maxInspectBytes]
		note = sampleNote("value", len(val), len(sample))
	}
	text, printable := textSample(val)

	switch mode {
	case ModeString:
		if printable {
			return "UTF-8 String (" + rawSize + ")", string(text), note
		}
		return "Binary → Hexdump (" + rawSize + ")", FormatHexDump(sample), note

	case ModeHex:
		return "Hexdump (" + rawSize + ")", FormatHexDump(sample), note

	case ModeBase64:
		encoded := base64.StdEncoding.EncodeToString(sample)
		return "Base64 (" + rawSize + ")", wrapColumns(encoded, 76), note

	case ModeBase58:
		if len(val) > maxBase58PreviewBytes {
			encoded := base58.Encode(val[:maxBase58PreviewBytes])
			return "Base58 (" + rawSize + ")", wrapColumns(encoded, 76),
				fmt.Sprintf("... truncated (value is %s; showing Base58 of the first %s only)", rawSize, FormatByteSize(maxBase58PreviewBytes))
		}
		return "Base58 (" + rawSize + ")", wrapColumns(base58.Encode(val), 76), ""
	}

	// ModeAuto
	if plain, gzTruncated, ok := tryGunzip(val); ok {
		if gzTruncated {
			return formatTruncatedGzip(val, plain)
		}
		return formatGzip(rawSize, plain)
	}

	if isJSON, validated := sniffJSON(val); isJSON {
		if validated {
			if pretty, ok := prettyJSON(val); ok {
				return "JSON (" + rawSize + ")", pretty, ""
			}
		} else if printable {
			return fmt.Sprintf("JSON (%s — too large to pretty-print, showing first %s raw)", rawSize, FormatByteSize(len(text))), string(text), note
		}
	}

	if printable {
		return "UTF-8 String (" + rawSize + ")", string(text), note
	}

	if fields, ok := tryDecodeProtobuf(val, 0); ok && (len(val) != 8 || hasStructuredProtoField(fields)) {
		return "Protobuf Wire (" + rawSize + ")", formatProtoFields(fields, 0) + "\n--- Raw Hexdump ---\n" + FormatHexDump(sample), note
	}

	if len(val) == 8 {
		return "8-Byte Numeric / Binary (8B)", formatUint64Detail(val) + "\n\n--- Hexdump ---\n" + FormatHexDump(val), ""
	}

	return "Binary (" + rawSize + ")", FormatHexDump(sample), note
}

// formatGzip previews a gzip value whose content fit within maxGzipDecompress.
func formatGzip(rawSize string, plain []byte) (header, body, note string) {
	sizes := fmt.Sprintf("%s → %s", rawSize, FormatByteSize(len(plain)))
	sample := plain
	if len(sample) > maxInspectBytes {
		sample = plain[:maxInspectBytes]
		note = sampleNote("decompressed value", len(plain), len(sample))
	}
	text, printable := textSample(plain)

	if isJSON, validated := sniffJSON(plain); isJSON {
		if validated {
			if pretty, ok := prettyJSON(plain); ok {
				return "Gzip → JSON (" + sizes + ")", pretty, ""
			}
		} else if printable {
			return fmt.Sprintf("Gzip → JSON (%s — too large to pretty-print, showing first %s raw)", sizes, FormatByteSize(len(text))), string(text), note
		}
	}
	if printable {
		return "Gzip → UTF-8 (" + sizes + ")", string(text), note
	}
	return "Gzip → Binary (" + sizes + ")", FormatHexDump(sample), note
}

func sampleNote(what string, total, shown int) string {
	return fmt.Sprintf("... truncated (%s is %s; preview covers at most the first %s)", what, FormatByteSize(total), FormatByteSize(shown))
}

// capPreviewBody cuts body to at most maxPreviewBodyLines lines and
// maxPreviewBodyBytes bytes, on a rune boundary. ok reports whether it was cut.
func capPreviewBody(body string) (string, bool) {
	limit := min(len(body), maxPreviewBodyBytes)
	cut := limit
	for i, lines := 0, 0; i < limit; i++ {
		if body[i] == '\n' {
			lines++
			if lines == maxPreviewBodyLines {
				cut = i
				break
			}
		}
	}
	if cut == len(body) {
		return body, false
	}
	for cut > 0 && !utf8.RuneStart(body[cut]) {
		cut--
	}
	return body[:cut], true
}

// FormatForCopy returns the complete text for copying a value to the clipboard.
// In Auto mode JSON is pretty-printed (whatever its size) and text is copied
// as-is; other values and modes use the same encoding as the external editor.
// Unlike FormatPreview the result is never truncated.
func FormatForCopy(val []byte, mode Mode) string {
	if mode == ModeAuto && IsJSON(val) {
		if pretty, ok := prettyJSON(val); ok {
			return pretty
		}
	}
	text, _, _ := EncodeForExternalEdit(val, mode)
	return text
}

// tryGunzip decompresses at most maxGzipDecompress bytes of a gzip value.
// truncated reports that the stream holds more data than was returned.
func tryGunzip(val []byte) (plain []byte, truncated bool, ok bool) {
	if len(val) < 18 || val[0] != 0x1f || val[1] != 0x8b {
		return nil, false, false
	}
	zr, err := gzip.NewReader(bytes.NewReader(val))
	if err != nil {
		return nil, false, false
	}
	defer zr.Close()

	// Read one byte past the limit to tell "exactly max" from "cut at max".
	plain, err = io.ReadAll(io.LimitReader(zr, maxGzipDecompress+1))
	if err != nil {
		return nil, false, false
	}
	if len(plain) > maxGzipDecompress {
		return plain[:maxGzipDecompress], true, true
	}
	return plain, false, true
}

// gzipOriginalSize estimates the uncompressed size of a truncated gzip value
// from its trailer (ISIZE: the last 4 bytes, little-endian, size mod 2^32).
// The estimate only describes the last member of a multi-member stream and
// wraps above 4GB; when it is not larger than what was already decompressed it
// is clearly wrong, and only a lower bound is returned.
func gzipOriginalSize(val []byte) string {
	isize := int64(binary.LittleEndian.Uint32(val[len(val)-4:]))
	if isize <= maxGzipDecompress {
		return ">" + FormatByteSize(maxGzipDecompress)
	}
	return "~" + FormatByteSize(int(isize))
}

// formatTruncatedGzip previews the decompressed prefix of a gzip value whose
// content exceeds maxGzipDecompress. The prefix is never parsed as JSON: a cut
// document is not valid JSON and would otherwise fall through to garbage.
func formatTruncatedGzip(val, plain []byte) (header, body, note string) {
	rawSize := FormatByteSize(len(val))
	origSize := gzipOriginalSize(val)
	limit := FormatByteSize(maxGzipDecompress)
	note = fmt.Sprintf("... truncated: decompressed the first %s of %s (size estimated from the gzip trailer); preview covers at most the first %s",
		limit, origSize, FormatByteSize(maxInspectBytes))

	if text, printable := textSample(plain); printable {
		return fmt.Sprintf("Gzip → UTF-8 (%s → %s, truncated at %s)", rawSize, origSize, limit), string(text), note
	}

	sample := plain[:min(len(plain), maxInspectBytes)]
	return fmt.Sprintf("Gzip → Binary (%s → %s, truncated at %s)", rawSize, origSize, limit), FormatHexDump(sample), note
}

// trimPartialRune drops an incomplete UTF-8 sequence left at the end of b by a
// byte-based cut. At most utf8.UTFMax-1 bytes are removed.
func trimPartialRune(b []byte) []byte {
	for i := 0; i < utf8.UTFMax-1 && len(b) > 0; i++ {
		r, size := utf8.DecodeLastRune(b)
		if r != utf8.RuneError || size != 1 {
			break
		}
		b = b[:len(b)-1]
	}
	return b
}

func formatUint64Detail(val []byte) string {
	beU := binary.BigEndian.Uint64(val)
	beI := int64(beU)
	leU := binary.LittleEndian.Uint64(val)

	var sb strings.Builder
	fmt.Fprintf(&sb, "Big-Endian    uint64: %d (int64: %d)\n", beU, beI)
	fmt.Fprintf(&sb, "Little-Endian uint64: %d\n", leU)
	fmt.Fprintf(&sb, "Hex (BE):             0x%016x", beU)

	if ts, unit, ok := interpretUnixTime(beU); ok {
		fmt.Fprintf(&sb, "\nTimestamp (BE %s):    %s", unit, ts.UTC().Format(time.RFC3339))
	} else if ts, unit, ok := interpretUnixTime(leU); ok {
		fmt.Fprintf(&sb, "\nTimestamp (LE %s):    %s", unit, ts.UTC().Format(time.RFC3339))
	}

	return sb.String()
}

func interpretUnixTime(v uint64) (time.Time, string, bool) {
	const (
		secMin = 946684800           // 2000-01-01
		secMax = 4102444800          // 2100-01-01
		msMin  = secMin * 1000       // ms
		msMax  = secMax * 1000       // ms
		nsMin  = secMin * 1000000000 // ns
		nsMax  = secMax * 1000000000 // ns
	)
	switch {
	case v >= secMin && v <= secMax:
		return time.Unix(int64(v), 0), "s", true
	case v >= msMin && v <= msMax:
		return time.UnixMilli(int64(v)), "ms", true
	case v >= nsMin && v <= nsMax:
		return time.Unix(0, int64(v)), "ns", true
	default:
		return time.Time{}, "", false
	}
}

type protoField struct {
	num      uint64
	wireType uint8
	varint   uint64
	fixed32  uint32
	fixed64  uint64
	rawBytes []byte
	nested   []protoField
}

func tryDecodeProtobuf(data []byte, depth int) ([]protoField, bool) {
	if len(data) == 0 || depth > maxProtobufDepth {
		return nil, false
	}
	var fields []protoField
	offset := 0
	for offset < len(data) {
		tag, n := binary.Uvarint(data[offset:])
		if n <= 0 {
			return nil, false
		}
		offset += n
		fieldNum := tag >> 3
		wireType := uint8(tag & 0x7)
		if fieldNum == 0 || fieldNum > (1<<29)-1 {
			return nil, false
		}

		f := protoField{num: fieldNum, wireType: wireType}
		switch wireType {
		case 0: // Varint
			val, vn := binary.Uvarint(data[offset:])
			if vn <= 0 {
				return nil, false
			}
			offset += vn
			f.varint = val
		case 1: // 64-bit
			if offset+8 > len(data) {
				return nil, false
			}
			f.fixed64 = binary.LittleEndian.Uint64(data[offset : offset+8])
			offset += 8
		case 2: // Length-delimited
			length, ln := binary.Uvarint(data[offset:])
			if ln <= 0 {
				return nil, false
			}
			offset += ln
			if length > uint64(len(data)-offset) {
				return nil, false
			}
			payload := data[offset : offset+int(length)]
			offset += int(length)
			f.rawBytes = payload
			if depth < maxProtobufDepth && len(payload) > 0 && !IsPrintableUTF8(payload, false) {
				if sub, ok := tryDecodeProtobuf(payload, depth+1); ok {
					f.nested = sub
				}
			}
		case 5: // 32-bit
			if offset+4 > len(data) {
				return nil, false
			}
			f.fixed32 = binary.LittleEndian.Uint32(data[offset : offset+4])
			offset += 4
		default:
			// Wire types 3/4 (deprecated groups) or 6/7 are rejected to avoid false positives.
			return nil, false
		}
		fields = append(fields, f)
	}
	return fields, len(fields) > 0
}

func hasStructuredProtoField(fields []protoField) bool {
	if len(fields) >= 2 {
		return true
	}
	for _, f := range fields {
		if f.wireType == 2 && (len(f.nested) > 0 || (len(f.rawBytes) > 0 && IsPrintableUTF8(f.rawBytes, true))) {
			return true
		}
	}
	return false
}

func formatProtoFields(fields []protoField, indent int) string {
	var sb strings.Builder
	pad := strings.Repeat("  ", indent)
	for _, f := range fields {
		switch f.wireType {
		case 0:
			fmt.Fprintf(&sb, "%s#%d (varint): %d (0x%x)\n", pad, f.num, f.varint, f.varint)
		case 1:
			fmt.Fprintf(&sb, "%s#%d (fixed64): %d (0x%016x)\n", pad, f.num, f.fixed64, f.fixed64)
		case 5:
			fmt.Fprintf(&sb, "%s#%d (fixed32): %d (0x%08x)\n", pad, f.num, f.fixed32, f.fixed32)
		case 2:
			switch {
			case len(f.nested) > 0:
				fmt.Fprintf(&sb, "%s#%d (message, %dB) {\n", pad, f.num, len(f.rawBytes))
				sb.WriteString(formatProtoFields(f.nested, indent+1))
				fmt.Fprintf(&sb, "%s}\n", pad)
			case len(f.rawBytes) > 0 && IsPrintableUTF8(f.rawBytes, true):
				fmt.Fprintf(&sb, "%s#%d (string, %dB): %q\n", pad, f.num, len(f.rawBytes), string(f.rawBytes))
			default:
				fmt.Fprintf(&sb, "%s#%d (bytes, %dB): 0x%s\n", pad, f.num, len(f.rawBytes), hex.EncodeToString(f.rawBytes))
			}
		}
	}
	return sb.String()
}

// FormatHexDump formats data as a canonical xxd-style hexdump (16 bytes per line).
func FormatHexDump(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	var sb strings.Builder
	for offset := 0; offset < len(data); offset += 16 {
		end := min(offset+16, len(data))
		chunk := data[offset:end]

		fmt.Fprintf(&sb, "%08x  ", offset)
		for i := 0; i < 16; i++ {
			if i == 8 {
				sb.WriteByte(' ')
			}
			if i < len(chunk) {
				fmt.Fprintf(&sb, "%02x ", chunk[i])
			} else {
				sb.WriteString("   ")
			}
		}
		sb.WriteString(" |")
		for _, b := range chunk {
			if b >= 0x20 && b <= 0x7e {
				sb.WriteByte(b)
			} else {
				sb.WriteByte('.')
			}
		}
		sb.WriteByte('|')
		if end < len(data) {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

func wrapColumns(s string, width int) string {
	if width <= 0 || len(s) <= width {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); i += width {
		end := min(i+width, len(s))
		sb.WriteString(s[i:end])
		if end < len(s) {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// EncodeForEdit converts raw bytes into an editable string under the preferred Mode
// for the in-TUI text widgets.
//
// When preferred is ModeAuto or ModeString it automatically falls back to ModeHex
// with autoHex=true if raw is not printable UTF-8, or if it contains tabs or
// carriage returns: the Bubbles textinput/textarea widgets rewrite those
// characters (tab → spaces, CR → LF), so editing them as text would silently
// change the stored bytes.
func EncodeForEdit(raw []byte, preferred Mode, allowNewlines bool) (text string, editMode Mode, autoHex bool) {
	return encodeForEdit(raw, preferred, allowNewlines, false)
}

// EncodeForExternalEdit is like EncodeForEdit for values (newlines allowed), but keeps
// tabs and carriage returns as text. Use it for destinations that preserve every
// character, such as a file opened in $EDITOR or the clipboard.
func EncodeForExternalEdit(raw []byte, preferred Mode) (text string, editMode Mode, autoHex bool) {
	return encodeForEdit(raw, preferred, true, true)
}

// HasTabOrCR reports whether b contains a tab or a carriage return.
func HasTabOrCR(b []byte) bool {
	return bytes.ContainsAny(b, "\t\r")
}

func encodeForEdit(raw []byte, preferred Mode, allowNewlines, keepTabsAndCR bool) (string, Mode, bool) {
	effective := preferred
	if effective == ModeAuto {
		effective = ModeString
	}

	if effective == ModeString {
		if !IsPrintableUTF8(raw, allowNewlines) || (!keepTabsAndCR && HasTabOrCR(raw)) {
			return hex.EncodeToString(raw), ModeHex, true
		}
	}

	switch effective {
	case ModeBase64:
		return base64.StdEncoding.EncodeToString(raw), ModeBase64, false
	case ModeBase58:
		return base58.Encode(raw), ModeBase58, false
	case ModeHex:
		return hex.EncodeToString(raw), ModeHex, false
	default:
		return string(raw), ModeString, false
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

// DecodeFromEdit parses an edited text string back into raw bytes according to editMode.
func DecodeFromEdit(text string, editMode Mode) ([]byte, error) {
	switch editMode {
	case ModeHex:
		cleaned := stripWhitespace(text)
		cleaned = strings.TrimPrefix(cleaned, "0x")
		cleaned = strings.TrimPrefix(cleaned, "0X")
		decoded, err := hex.DecodeString(cleaned)
		if err != nil {
			return nil, fmt.Errorf("invalid hex input: %w", err)
		}
		return decoded, nil
	case ModeBase64:
		cleaned := stripWhitespace(text)
		decoded, err := base64.StdEncoding.DecodeString(cleaned)
		if err != nil {
			return nil, fmt.Errorf("invalid base64 input: %w", err)
		}
		return decoded, nil
	case ModeBase58:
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
