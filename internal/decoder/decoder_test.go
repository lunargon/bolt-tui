package decoder

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDetectSummaryAndFormatPreview(t *testing.T) {
	// Sub-bucket and empty.
	if got := DetectSummary(nil, true); got != "sub-bucket" {
		t.Fatalf("DetectSummary(bucket) = %q, want sub-bucket", got)
	}
	if got := DetectSummary([]byte{}, false); got != "empty • 0B" {
		t.Fatalf("DetectSummary(empty) = %q, want empty • 0B", got)
	}

	// JSON pretty-printing.
	rawJSON := []byte(`{"name":"Alice","active":true}`)
	if got := DetectSummary(rawJSON, false); !strings.HasPrefix(got, "JSON •") {
		t.Fatalf("DetectSummary(JSON) = %q", got)
	}
	hdr, body := FormatPreview(rawJSON, false, ModeAuto)
	if !strings.HasPrefix(hdr, "JSON") || !strings.Contains(body, "\n  \"name\": \"Alice\"") {
		t.Fatalf("FormatPreview(JSON) hdr=%q body=%q", hdr, body)
	}

	// Gzip + JSON decompression.
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	_, _ = zw.Write(rawJSON)
	_ = zw.Close()
	if got := DetectSummary(gzBuf.Bytes(), false); !strings.HasPrefix(got, "Gzip+JSON •") {
		t.Fatalf("DetectSummary(Gzip+JSON) = %q", got)
	}
	hdr, body = FormatPreview(gzBuf.Bytes(), false, ModeAuto)
	if !strings.HasPrefix(hdr, "Gzip → JSON") || !strings.Contains(body, "\"active\": true") {
		t.Fatalf("FormatPreview(Gzip+JSON) hdr=%q body=%q", hdr, body)
	}

	// 8-byte Big-Endian timestamp.
	var tsBuf [8]byte
	binary.BigEndian.PutUint64(tsBuf[:], 1700000000) // 2023-11-14T22:13:20Z
	if got := DetectSummary(tsBuf[:], false); got != "uint64 • 8B" {
		t.Fatalf("DetectSummary(8B) = %q", got)
	}
	hdr, body = FormatPreview(tsBuf[:], false, ModeAuto)
	if !strings.HasPrefix(hdr, "8-Byte Numeric") || !strings.Contains(body, "2023-11-14T22:13:20Z") {
		t.Fatalf("FormatPreview(8B) hdr=%q body=%q", hdr, body)
	}

	// Schema-less Protobuf wire format: field #1 varint 42 (0x08 0x2a), field #2 string "bolt" (0x12 0x04 b o l t).
	protoBytes := []byte{0x08, 0x2a, 0x12, 0x04, 'b', 'o', 'l', 't'}
	if got := DetectSummary(protoBytes, false); !strings.HasPrefix(got, "Proto •") {
		t.Fatalf("DetectSummary(Proto) = %q", got)
	}
	hdr, body = FormatPreview(protoBytes, false, ModeAuto)
	if !strings.HasPrefix(hdr, "Protobuf Wire") || !strings.Contains(body, `#1 (varint): 42`) || !strings.Contains(body, `#2 (string, 4B): "bolt"`) {
		t.Fatalf("FormatPreview(Proto) hdr=%q body=%q", hdr, body)
	}

	// Canonical hexdump fallback.
	bin := []byte{0xff, 0xfe, 0x00, 0x41, 0x42}
	if got := DetectSummary(bin, false); got != "Binary • 5B" {
		t.Fatalf("DetectSummary(Binary) = %q", got)
	}
	hdr, body = FormatPreview(bin, false, ModeHex)
	if !strings.HasPrefix(hdr, "Hexdump") || !strings.Contains(body, "00000000  ff fe 00 41 42") || !strings.Contains(body, "|...AB|") {
		t.Fatalf("FormatPreview(Hex) hdr=%q body=%q", hdr, body)
	}
}

func TestEncodeAndDecodeRoundTrip(t *testing.T) {
	if !IsPrintableUTF8([]byte("hello-world_123"), false) {
		t.Error("expected ASCII string to be printable")
	}
	if !IsPrintableUTF8([]byte("line1\nline2\tcol"), true) {
		t.Error("expected multiline string to be printable when allowNewlines=true")
	}
	if IsPrintableUTF8([]byte("line1\nline2"), false) {
		t.Error("expected newline to be rejected when allowNewlines=false")
	}
	if IsPrintableUTF8([]byte{0xff, 0xfe, 0x00}, true) {
		t.Error("expected invalid UTF-8 bytes to be non-printable")
	}

	// ModeAuto behaves like ModeString for printable UTF-8, and auto-fallbacks to ModeHex for binary.
	txt, mode, autoHex := EncodeForEdit([]byte("Okao"), ModeAuto, true)
	if mode != ModeString || autoHex || txt != "Okao" {
		t.Fatalf("EncodeForEdit(ModeAuto, printable) = %q, %v, %v", txt, mode, autoHex)
	}

	bin := []byte{0x00, 0xff, 0x1b, 0x41}
	hexText, mode, autoHex := EncodeForEdit(bin, ModeAuto, true)
	if mode != ModeHex || !autoHex || hexText != "00ff1b41" {
		t.Fatalf("EncodeForEdit(ModeAuto, binary) = %q, %v, %v", hexText, mode, autoHex)
	}
	decoded, err := DecodeFromEdit("0x"+hexText, mode)
	if err != nil || !bytes.Equal(decoded, bin) {
		t.Fatalf("DecodeFromEdit(Hex) = %x, err=%v", decoded, err)
	}

	// Tabs and carriage returns would be rewritten by the Bubbles text widgets
	// (tab → spaces, CR → LF), so String/Auto editing falls back to Hex for
	// values, keys and bucket names alike.
	for _, raw := range [][]byte{
		[]byte("a\tb"),
		[]byte("line1\r\nline2"),
		[]byte("line1\rline2"),
		[]byte("x\n\ty"),
	} {
		for _, preferred := range []Mode{ModeAuto, ModeString} {
			for _, allowNewlines := range []bool{true, false} {
				txt, mode, autoHex := EncodeForEdit(raw, preferred, allowNewlines)
				if mode != ModeHex || !autoHex {
					t.Fatalf("EncodeForEdit(%q, %v, nl=%v) = %v autoHex=%v, want Hex auto", raw, preferred, allowNewlines, mode, autoHex)
				}
				back, err := DecodeFromEdit(txt, mode)
				if err != nil || !bytes.Equal(back, raw) {
					t.Fatalf("round-trip(%q) = %q, err=%v", raw, back, err)
				}
			}
		}

		// The external editor and clipboard keep tabs/CRs, so they stay text.
		txt, mode, autoHex := EncodeForExternalEdit(raw, ModeAuto)
		if mode != ModeString || autoHex || txt != string(raw) {
			t.Fatalf("EncodeForExternalEdit(%q) = %q, %v, %v", raw, txt, mode, autoHex)
		}
	}

	// Newlines alone are still edited as text (in the textarea).
	if txt, mode, autoHex := EncodeForEdit([]byte("a\nb\n"), ModeAuto, true); mode != ModeString || autoHex || txt != "a\nb\n" {
		t.Fatalf("EncodeForEdit(newlines) = %q, %v, %v", txt, mode, autoHex)
	}

	// Base64 roundtrip.
	b64, mode, autoHex := EncodeForEdit(bin, ModeBase64, true)
	if mode != ModeBase64 || autoHex {
		t.Fatalf("EncodeForEdit(Base64) = %v, %v", mode, autoHex)
	}
	decodedB64, err := DecodeFromEdit(b64, mode)
	if err != nil || !bytes.Equal(decodedB64, bin) {
		t.Fatalf("DecodeFromEdit(Base64) = %x, err=%v", decodedB64, err)
	}

	// Base58 roundtrip + empty.
	b58, mode, _ := EncodeForEdit(bin, ModeBase58, true)
	decodedB58, err := DecodeFromEdit(b58, mode)
	if err != nil || !bytes.Equal(decodedB58, bin) {
		t.Fatalf("DecodeFromEdit(Base58) = %x, err=%v", decodedB58, err)
	}
	emptyB58, err := DecodeFromEdit("", ModeBase58)
	if err != nil || len(emptyB58) != 0 {
		t.Fatalf("DecodeFromEdit(empty Base58) = %v, err=%v", emptyB58, err)
	}
}

func TestModeNextCycle(t *testing.T) {
	m := ModeAuto
	want := []Mode{ModeString, ModeHex, ModeBase64, ModeBase58, ModeAuto}
	for _, w := range want {
		m = m.Next()
		if m != w {
			t.Fatalf("Mode.Next() = %v, want %v", m, w)
		}
	}
}

func gzipBytes(t *testing.T, plain []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(plain); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

// jsonOfSize returns a valid JSON document of exactly n bytes.
func jsonOfSize(n int) []byte {
	var sb strings.Builder
	sb.WriteString(`{"items":[`)
	for i := 0; sb.Len() < n-64; i++ {
		if i > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(&sb, `{"id":%d,"name":"item-%d"}`, i, i)
	}
	sb.WriteString(`],"pad":"`)
	sb.WriteString(strings.Repeat("x", n-sb.Len()-2))
	sb.WriteString(`"}`)
	return []byte(sb.String())
}

func TestGzipTruncationReported(t *testing.T) {
	// 2MB of 'a' compresses to ~2KB and decompresses past the 512KB cap.
	bigText := gzipBytes(t, bytes.Repeat([]byte("a"), 2*1024*1024))
	hdr, body := FormatPreview(bigText, false, ModeAuto)
	for _, want := range []string{"truncated", "~2.0MB", FormatByteSize(len(bigText))} {
		if !strings.Contains(hdr, want) {
			t.Errorf("header %q missing %q", hdr, want)
		}
	}
	if !strings.Contains(body, "truncated") || !strings.Contains(body, "~2.0MB") {
		t.Errorf("body tail %q should note truncation and the estimated size", tail(body))
	}
	if got, want := DetectSummary(bigText, false), "Gzip (truncated) • "+FormatByteSize(len(bigText)); got != want {
		t.Errorf("DetectSummary = %q, want %q", got, want)
	}
	if got := FormatTablePreview(bigText, false, ModeAuto); !strings.HasPrefix(got, "[gzip (truncated)] aaaa") {
		t.Errorf("FormatTablePreview = %q", got)
	}

	// A cut JSON document must not be treated (and mangled) as JSON.
	bigJSON := jsonOfSize(5 * 512 * 1024) // 2.5MB
	if !json.Valid(bigJSON) {
		t.Fatal("test fixture is not valid JSON")
	}
	gzJSON := gzipBytes(t, bigJSON)
	hdr, body = FormatPreview(gzJSON, false, ModeAuto)
	if strings.Contains(hdr, "JSON") || !strings.Contains(hdr, "truncated") || !strings.Contains(hdr, "~2.5MB") {
		t.Errorf("header for truncated gzip JSON = %q", hdr)
	}
	if !strings.HasPrefix(body, `{"items":[{"id":0,"name":"item-0"}`) || !strings.Contains(body, "truncated") {
		t.Errorf("body for truncated gzip JSON: head=%q tail=%q", body[:min(len(body), 60)], tail(body))
	}
	if got := DetectSummary(gzJSON, false); !strings.HasPrefix(got, "Gzip (truncated) •") {
		t.Errorf("DetectSummary(gzip JSON) = %q", got)
	}

	// Small and exactly-at-the-limit payloads are not truncated.
	small := gzipBytes(t, []byte(`{"a":1}`))
	hdr, body = FormatPreview(small, false, ModeAuto)
	if strings.Contains(hdr, "truncated") || strings.Contains(body, "truncated") || !strings.HasPrefix(hdr, "Gzip → JSON") {
		t.Errorf("small gzip: hdr=%q body=%q", hdr, body)
	}
	if got := DetectSummary(small, false); !strings.HasPrefix(got, "Gzip+JSON •") {
		t.Errorf("DetectSummary(small gzip) = %q", got)
	}
	exact := gzipBytes(t, bytes.Repeat([]byte("b"), maxGzipDecompress))
	if plain, truncated, ok := tryGunzip(exact); !ok || truncated || len(plain) != maxGzipDecompress {
		t.Errorf("exact-limit gzip: len=%d truncated=%v ok=%v", len(plain), truncated, ok)
	}
	if got := DetectSummary(exact, false); strings.Contains(got, "truncated") {
		t.Errorf("DetectSummary(exact-limit gzip) = %q", got)
	}

	// Truncated text cut in the middle of a multi-byte rune is still text.
	runes := gzipBytes(t, bytes.Repeat([]byte("é"), maxGzipDecompress)) // 2 bytes each
	shifted := gzipBytes(t, append([]byte("x"), bytes.Repeat([]byte("é"), maxGzipDecompress)...))
	for _, gz := range [][]byte{runes, shifted} {
		if hdr, _ := FormatPreview(gz, false, ModeAuto); !strings.HasPrefix(hdr, "Gzip → UTF-8") || !strings.Contains(hdr, "truncated") {
			t.Errorf("multi-byte truncated header = %q", hdr)
		}
	}
}

func tail(s string) string {
	return s[max(0, len(s)-120):]
}

func BenchmarkFormatPreview5MBJSON(b *testing.B) {
	val := jsonOfSize(5 * 1024 * 1024)
	b.SetBytes(int64(len(val)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = FormatPreview(val, false, ModeAuto)
	}
}

func BenchmarkDetectSummary5MBJSON(b *testing.B) {
	val := jsonOfSize(5 * 1024 * 1024)
	b.SetBytes(int64(len(val)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = DetectSummary(val, false)
	}
}

func assertBodyCapped(t *testing.T, label, body string) {
	t.Helper()
	// Allow for the trailing notes appended after the capped content.
	const slack = 512
	if len(body) > maxPreviewBodyBytes+slack {
		t.Errorf("%s: body is %d bytes, want <= %d", label, len(body), maxPreviewBodyBytes+slack)
	}
	if lines := strings.Count(body, "\n") + 1; lines > maxPreviewBodyLines+4 {
		t.Errorf("%s: body has %d lines, want <= %d", label, lines, maxPreviewBodyLines+4)
	}
}

func TestLargeJSONNotPrettyPrinted(t *testing.T) {
	big := jsonOfSize(5 * 1024 * 1024)

	hdr, body := FormatPreview(big, false, ModeAuto)
	if !strings.HasPrefix(hdr, "JSON (5.0MB") || !strings.Contains(hdr, "too large") {
		t.Errorf("header = %q", hdr)
	}
	if !strings.HasPrefix(body, `{"items":[{"id":0,"name":"item-0"}`) {
		t.Errorf("body should start with the raw JSON, got %q", body[:min(len(body), 60)])
	}
	if !strings.Contains(body, "truncated") {
		t.Errorf("body tail %q should note truncation", tail(body))
	}
	assertBodyCapped(t, "5MB JSON", body)

	if got := DetectSummary(big, false); got != "JSON? • 5.0MB" {
		t.Errorf("DetectSummary(5MB JSON) = %q, want %q", got, "JSON? • 5.0MB")
	}
	if !IsJSON(big) {
		t.Error("IsJSON should still recognise large JSON by sniffing")
	}

	// Large values are sniffed, not validated: braces at both ends are required.
	if IsJSON(append([]byte("{"), bytes.Repeat([]byte("x"), maxPrettyJSONBytes)...)) {
		t.Error("large value without a closing brace should not look like JSON")
	}
	// Large binary that happens to be wrapped in braces is not shown as JSON.
	binBlob := append(append([]byte("{"), bytes.Repeat([]byte{0x00, 0xff}, maxPrettyJSONBytes)...), '}')
	if hdr, _ := FormatPreview(binBlob, false, ModeAuto); strings.HasPrefix(hdr, "JSON") {
		t.Errorf("binary blob previewed as %q", hdr)
	}

	// Small JSON is still validated and pretty-printed.
	small := []byte(`{"name":"Alice","tags":["a","b"]}`)
	hdr, body = FormatPreview(small, false, ModeAuto)
	if hdr != "JSON (33B)" || !strings.Contains(body, "\n  \"tags\": [\n    \"a\",") {
		t.Errorf("small JSON: hdr=%q body=%q", hdr, body)
	}
	if got := DetectSummary(small, false); got != "JSON • 33B" {
		t.Errorf("DetectSummary(small JSON) = %q", got)
	}
	if IsJSON([]byte(`{"broken":`)) || IsJSON([]byte(`{"a":1,}`)) {
		t.Error("small invalid JSON must still be rejected")
	}

	// Mid-size JSON (validated) is pretty-printed, but the output is capped.
	mid := jsonOfSize(200 * 1024)
	hdr, body = FormatPreview(mid, false, ModeAuto)
	if hdr != "JSON (200.0KB)" || !strings.Contains(body, "preview limited to") {
		t.Errorf("mid JSON: hdr=%q tail=%q", hdr, tail(body))
	}
	assertBodyCapped(t, "200KB JSON", body)
}

func TestPreviewBodyCappedInEveryMode(t *testing.T) {
	text := bytes.Repeat([]byte("line of text\n"), 100_000) // 1.2MB, 100k lines
	bin := bytes.Repeat([]byte{0x00, 0x01, 0xfe, 0xff}, 256*1024)
	for _, mode := range AllModes() {
		for name, val := range map[string][]byte{"text": text, "binary": bin} {
			_, body := FormatPreview(val, false, mode)
			assertBodyCapped(t, mode.String()+"/"+name, body)
			if !strings.Contains(body, "truncated") && !strings.Contains(body, "preview limited") {
				t.Errorf("%s/%s: capped body should say so, tail=%q", mode, name, tail(body))
			}
		}
	}

	// Short values are untouched.
	if _, body := FormatPreview([]byte("hello"), false, ModeString); body != "hello" {
		t.Errorf("short body = %q", body)
	}
	// Cutting never splits a multi-byte rune.
	capped, ok := capPreviewBody(strings.Repeat("é", maxPreviewBodyBytes))
	if !ok || !utf8.ValidString(capped) {
		t.Errorf("capPreviewBody: ok=%v valid=%v", ok, utf8.ValidString(capped))
	}
}

func TestFormatForCopyIsNeverTruncated(t *testing.T) {
	mid := jsonOfSize(200 * 1024)
	got := FormatForCopy(mid, ModeAuto)
	if !json.Valid([]byte(got)) || !strings.Contains(got, "\n  \"items\": [") {
		t.Fatalf("FormatForCopy(JSON) should be the complete pretty-printed document (len=%d)", len(got))
	}

	text := []byte(strings.Repeat("a\tb\r\n", 50_000))
	if got := FormatForCopy(text, ModeAuto); got != string(text) {
		t.Fatalf("FormatForCopy(text) changed the text (len=%d, want %d)", len(got), len(text))
	}
	if got := FormatForCopy([]byte{0x00, 0xff}, ModeAuto); got != "00ff" {
		t.Fatalf("FormatForCopy(binary) = %q", got)
	}
}

func TestBase58PreviewBounded(t *testing.T) {
	big := bytes.Repeat([]byte{0x01, 0xfe}, 32*1024) // 64KB
	hdr, body := FormatPreview(big, false, ModeBase58)
	if hdr != "Base58 (64.0KB)" || !strings.Contains(body, "Base58 of the first 2.0KB only") {
		t.Fatalf("hdr=%q tail=%q", hdr, tail(body))
	}

	// Values within the bound are encoded completely.
	small := bytes.Repeat([]byte{0x00, 0x7f, 0xff}, 100)
	_, body = FormatPreview(small, false, ModeBase58)
	decoded, err := DecodeFromEdit(body, ModeBase58)
	if err != nil || !bytes.Equal(decoded, small) {
		t.Fatalf("small Base58 preview does not decode back (err=%v)", err)
	}
}
