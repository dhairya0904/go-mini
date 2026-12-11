package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

// decode reads the tool input into v. Empty input means {}.
// Unknown fields are allowed: models sometimes add extras, and failing the
// whole run over that would be harsh.
func decode(input json.RawMessage, v any) error {
	if len(bytes.TrimSpace(input)) == 0 {
		return nil
	}
	if err := json.Unmarshal(input, v); err != nil {
		return fmt.Errorf("bad arguments: %w", err)
	}
	return nil
}

// required rejects an empty path. Resolve("") means the root, which is right
// for list_dir and grep but wrong for anything that reads or writes a file.
func required(name, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s is required", name)
	}
	return nil
}

// binarySniff is how much of a file we look at to decide it is binary.
const binarySniff = 8 * 1024

// isBinary reports whether the first 8 KB of f contain a zero byte. It
// rewinds f afterwards so the caller can read from the start.
func isBinary(f *os.File) (bool, error) {
	head := make([]byte, binarySniff)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return false, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	return bytes.IndexByte(head[:n], 0) >= 0, nil
}

// cutRunes shortens s to at most n runes, adding "…" when it cut. It never
// splits a UTF-8 character.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos] + "…"
		}
		i++
	}
	return s
}

// humanSize prints 120 B, 3.4 KB, 1.2 MB.
func humanSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}
