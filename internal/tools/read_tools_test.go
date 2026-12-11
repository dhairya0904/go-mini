package tools

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// ---- list_dir ---------------------------------------------------------------

func TestListDirRoot(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "go.mod", "module x\n")
	put(t, ws, "cmd/main.go", "package main")
	put(t, ws, ".env", "secret")
	mkdir(t, ws, ".git")

	out, err := call(t, listDir{ws}, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	want := "cmd/\ngo.mod  (9 B)"
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

func TestListDirSubfolderAndEmpty(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a/b/c.txt", "c")
	mkdir(t, ws, "empty")

	out, err := call(t, listDir{ws}, map[string]any{"path": "a"})
	if err != nil || out != "b/" {
		t.Fatalf("got %q, %v", out, err)
	}
	out, err = call(t, listDir{ws}, map[string]any{"path": "empty"})
	if err != nil || out != "(empty)" {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestListDirCap(t *testing.T) {
	ws := newWS(t)
	for i := range 205 {
		put(t, ws, fmt.Sprintf("f%03d.txt", i), "")
	}
	out, err := call(t, listDir{ws}, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 201 || lines[200] != "…and 5 more" {
		t.Fatalf("got %d lines, last %q", len(lines), lines[len(lines)-1])
	}
}

func TestListDirErrors(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "f.txt", "x")
	for _, p := range []string{"f.txt", "missing", "../", ".git"} {
		if _, err := call(t, listDir{ws}, map[string]any{"path": p}); err == nil {
			t.Errorf("list_dir(%q): want error", p)
		}
	}
}

// ---- read_file --------------------------------------------------------------
// These match internal/tools/read_file.go's format: "N│ text\n" per line, and
// "… cut at 8 KB. Call again with start_line=N to read more." when cut.

func TestReadFileNumbersLines(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a.txt", "one\ntwo\nthree")
	out, err := call(t, readFile{ws}, map[string]any{"path": "a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "1│ one\n2│ two\n3│ three\n"; out != want {
		t.Fatalf("got %q want %q", out, want)
	}
	out, _ = call(t, readFile{ws}, map[string]any{"path": "a.txt", "start_line": 2})
	if want := "2│ two\n3│ three\n"; out != want {
		t.Fatalf("start_line: got %q want %q", out, want)
	}
	out, _ = call(t, readFile{ws}, map[string]any{"path": "a.txt", "start_line": 2, "end_line": 2})
	if want := "2│ two\n"; out != want {
		t.Fatalf("end_line: got %q want %q", out, want)
	}
}

func TestReadFileCapAndPaging(t *testing.T) {
	ws := newWS(t)
	var b strings.Builder
	for i := 1; i <= 2000; i++ {
		fmt.Fprintf(&b, "line %d with some padding text\n", i)
	}
	put(t, ws, "big.txt", b.String())

	out, err := call(t, readFile{ws}, map[string]any{"path": "big.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) > limitFIleLength+500 {
		t.Fatalf("output %d bytes, cap is %d", len(out), limitFIleLength)
	}
	m := regexp.MustCompile(`start_line=(\d+)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no cut marker in tail %q", out[len(out)-80:])
	}
	next, _ := strconv.Atoi(m[1])

	// The last numbered line of page 1 must be next-1: no line lost or repeated.
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	lastNumbered := lines[len(lines)-2]
	if !strings.HasPrefix(lastNumbered, fmt.Sprintf("%d│ ", next-1)) {
		t.Fatalf("page 1 ends with %q but marker says start_line=%d", lastNumbered, next)
	}

	// Page 2 starts exactly where page 1 stopped.
	out2, err := call(t, readFile{ws}, map[string]any{"path": "big.txt", "start_line": next})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out2, fmt.Sprintf("%d│ line %d ", next, next)) {
		t.Fatalf("page 2 starts with %q", out2[:40])
	}
}

func TestReadFileErrors(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "bin.dat", "abc\x00def")
	mkdir(t, ws, "dir")

	cases := []map[string]any{
		{"path": "bin.dat"},
		{"path": "dir"},
		{"path": "missing.txt"},
		{"path": ""},
		{"path": "/etc/passwd"},
		{"path": "../x"},
	}
	for _, c := range cases {
		if out, err := call(t, readFile{ws}, c); err == nil {
			t.Errorf("read_file(%v) = %q, want error", c, out)
		}
	}
}

func TestReadFileEmptyInput(t *testing.T) {
	ws := newWS(t)
	// A model can send no arguments at all: that must be a clear error,
	// not a JSON parse failure.
	_, err := readFile{ws}.Call(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "path") {
		t.Fatalf("want a 'path is required' error, got %v", err)
	}
}

// ---- grep -------------------------------------------------------------------

func TestGrepMatches(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a.go", "package a\nfunc Hello() {}\n")
	put(t, ws, "sub/b.go", "package b\nfunc helper() {}\n")
	put(t, ws, ".git/config", "func Hidden()")
	put(t, ws, "node_modules/x.js", "func Nope()")
	put(t, ws, "img.png", "func\x00binary")

	out, err := call(t, grep{ws}, map[string]any{"pattern": `func\s+\w+`})
	if err != nil {
		t.Fatal(err)
	}
	want := "a.go:2: func Hello() {}\nsub/b.go:2: func helper() {}"
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}

	// Limited to a folder, and to one file.
	out, _ = call(t, grep{ws}, map[string]any{"pattern": "func", "path": "sub"})
	if out != "sub/b.go:2: func helper() {}" {
		t.Fatalf("path=sub: got %q", out)
	}
	out, _ = call(t, grep{ws}, map[string]any{"pattern": "package", "path": "a.go"})
	if out != "a.go:1: package a" {
		t.Fatalf("path=a.go: got %q", out)
	}
}

func TestGrepNoMatchesIsNotAnError(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a.txt", "hello")
	out, err := call(t, grep{ws}, map[string]any{"pattern": "zzz"})
	if err != nil || out != "no matches" {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestGrepBadPattern(t *testing.T) {
	ws := newWS(t)
	_, err := call(t, grep{ws}, map[string]any{"pattern": "func("})
	if err == nil || !strings.Contains(err.Error(), "bad pattern") {
		t.Fatalf("want bad pattern error, got %v", err)
	}
}

func TestGrepCapAndLongLines(t *testing.T) {
	ws := newWS(t)
	var b strings.Builder
	for range 60 {
		b.WriteString("match " + strings.Repeat("x", 300) + "\n")
	}
	put(t, ws, "many.txt", b.String())

	out, err := call(t, grep{ws}, map[string]any{"pattern": "match"})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 51 || lines[50] != "…more matches, narrow the pattern or path" {
		t.Fatalf("got %d lines, last %q", len(lines), lines[len(lines)-1])
	}
	// "many.txt:1: " + 200 runes + "…"
	if n := len([]rune(lines[0])); n > len("many.txt:1: ")+maxGrepLine+1 {
		t.Fatalf("line not cut: %d runes", n)
	}
}

func TestGrepCancelled(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a.txt", "hello")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := callCtx(ctx, t, grep{ws}, map[string]any{"pattern": "hello"}); err == nil {
		t.Fatal("want ctx error")
	}
}
