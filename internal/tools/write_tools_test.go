package tools

import (
	"strings"
	"testing"

	"clicky/internal/llm"
)

// ---- write_file -------------------------------------------------------------

func TestWriteFileCreate(t *testing.T) {
	ws := newWS(t)
	w := writeFile{workspace: ws}
	out, err := call(t, w, map[string]any{"path": "deep/new/a.txt", "content": "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if out != "wrote 5 bytes to deep/new/a.txt (created)" {
		t.Fatalf("got %q", out)
	}
	if got, _ := read(t, ws, "deep/new/a.txt"); got != "hello" {
		t.Fatalf("content %q", got)
	}
	if w.IsReadOnly() {
		t.Fatal("write_file must not be read-only outside a dry run")
	}
}

func TestWriteFileOverwriteGate(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a.txt", "old")

	_, err := call(t, writeFile{workspace: ws}, map[string]any{"path": "a.txt", "content": "new"})
	if err == nil || !strings.Contains(err.Error(), "overwrite not allowed") {
		t.Fatalf("want overwrite refused, got %v", err)
	}
	if got, _ := read(t, ws, "a.txt"); got != "old" {
		t.Fatalf("file changed to %q", got)
	}

	w := writeFile{workspace: ws, opts: Options{AllowOverwrite: true}}
	out, err := call(t, w, map[string]any{"path": "a.txt", "content": "new"})
	if err != nil || out != "wrote 3 bytes to a.txt (overwrote)" {
		t.Fatalf("got %q, %v", out, err)
	}
	if got, _ := read(t, ws, "a.txt"); got != "new" {
		t.Fatalf("content %q", got)
	}
}

func TestWriteFileSameContentTouchesNothing(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a.txt", "same")
	before := snapshot(t, ws)
	w := writeFile{workspace: ws, opts: Options{AllowOverwrite: true}}
	out, err := call(t, w, map[string]any{"path": "a.txt", "content": "same"})
	if err != nil || !strings.Contains(out, "nothing written") {
		t.Fatalf("got %q, %v", out, err)
	}
	if !sameSnapshot(before, snapshot(t, ws)) {
		t.Fatal("folder changed")
	}
}

func TestWriteFileErrors(t *testing.T) {
	ws := newWS(t)
	mkdir(t, ws, "dir")
	w := writeFile{workspace: ws, opts: Options{AllowOverwrite: true}}
	cases := []map[string]any{
		{"path": "", "content": "x"},
		{"path": "dir", "content": "x"},
		{"path": "../out.txt", "content": "x"},
		{"path": "/tmp/out.txt", "content": "x"},
		{"path": ".env", "content": "x"},
		{"path": "big.txt", "content": strings.Repeat("x", maxWriteBytes+1)},
	}
	for _, c := range cases {
		if _, err := call(t, w, c); err == nil {
			t.Errorf("write_file(path=%v): want error", c["path"])
		}
	}
	if _, ok := read(t, ws, "big.txt"); ok {
		t.Fatal("oversized file was written")
	}
}

// ---- move -------------------------------------------------------------------

func TestMove(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a.txt", "A")
	out, err := call(t, move{workspace: ws}, map[string]any{"from": "a.txt", "to": "sub/b.txt"})
	if err != nil || out != "moved a.txt → sub/b.txt" {
		t.Fatalf("got %q, %v", out, err)
	}
	if _, ok := read(t, ws, "a.txt"); ok {
		t.Fatal("from still exists")
	}
	if got, _ := read(t, ws, "sub/b.txt"); got != "A" {
		t.Fatalf("to has %q", got)
	}
}

func TestMoveErrors(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a.txt", "A")
	put(t, ws, "b.txt", "B")
	put(t, ws, "d/x.txt", "x")
	cases := []map[string]any{
		{"from": "missing.txt", "to": "c.txt"},
		{"from": "a.txt", "to": "b.txt"}, // never overwrites
		{"from": "a.txt", "to": "../c.txt"},
		{"from": "d", "to": "d/inner"}, // into itself
		{"from": "", "to": "c.txt"},
		{"from": "a.txt", "to": ""},
	}
	for _, c := range cases {
		if _, err := call(t, move{workspace: ws}, c); err == nil {
			t.Errorf("move(%v): want error", c)
		}
	}
	if got, _ := read(t, ws, "b.txt"); got != "B" {
		t.Fatal("b.txt was overwritten")
	}
}

// ---- delete -----------------------------------------------------------------

func TestDelete(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a.txt", "A")
	mkdir(t, ws, "dir")

	d := deleteFile{workspace: ws}
	out, err := call(t, d, map[string]any{"path": "a.txt"})
	if err != nil || out != "deleted a.txt" {
		t.Fatalf("got %q, %v", out, err)
	}
	if _, ok := read(t, ws, "a.txt"); ok {
		t.Fatal("still there")
	}
	for _, p := range []string{"dir", "", ".", "missing.txt", "../x"} {
		if _, err := call(t, d, map[string]any{"path": p}); err == nil {
			t.Errorf("delete(%q): want error", p)
		}
	}
}

// ---- DryRun -----------------------------------------------------------------

func TestDryRunTouchesNothing(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a.txt", "A")
	put(t, ws, "b.txt", "B")
	opts := Options{DryRun: true, AllowOverwrite: true, AllowDelete: true}
	before := snapshot(t, ws)

	steps := []struct {
		tool llm.Tool
		args map[string]any
		want string
	}{
		{writeFile{workspace: ws, opts: opts}, map[string]any{"path": "new.txt", "content": "hi"}, "dry run: would write 2 bytes to new.txt (created)"},
		{writeFile{workspace: ws, opts: opts}, map[string]any{"path": "a.txt", "content": "AA"}, "dry run: would write 2 bytes to a.txt (overwrote)"},
		{move{workspace: ws, opts: opts}, map[string]any{"from": "a.txt", "to": "c.txt"}, "dry run: would move a.txt → c.txt"},
		{deleteFile{workspace: ws, opts: opts}, map[string]any{"path": "b.txt"}, "dry run: would delete b.txt"},
	}
	for _, s := range steps {
		if !s.tool.IsReadOnly() {
			t.Errorf("%T: IsReadOnly must be true in a dry run", s.tool)
		}
		out, err := call(t, s.tool, s.args)
		if err != nil || out != s.want {
			t.Errorf("got %q, %v; want %q", out, err, s.want)
		}
	}
	if !sameSnapshot(before, snapshot(t, ws)) {
		t.Fatal("dry run changed the folder")
	}

	// Gates still apply in a dry run: no overwrite without AllowOverwrite.
	put(t, ws, "x.txt", "x")
	if _, err := call(t, writeFile{workspace: ws, opts: Options{DryRun: true}}, map[string]any{"path": "x.txt", "content": "y"}); err == nil {
		t.Fatal("dry run must still refuse an overwrite")
	}
}

// ---- New --------------------------------------------------------------------

func TestNew(t *testing.T) {
	root := t.TempDir()
	names := func(opts Options) string {
		_, list, err := New(root, opts)
		if err != nil {
			t.Fatal(err)
		}
		var n []string
		for _, tool := range list {
			n = append(n, tool.Name())
		}
		return strings.Join(n, ",")
	}

	if got := names(Options{}); got != "list_dir,read_file,grep,write_file,move" {
		t.Errorf("default: %s", got)
	}
	if got := names(Options{AllowDelete: true}); got != "list_dir,read_file,grep,write_file,move,delete" {
		t.Errorf("AllowDelete: %s", got)
	}
	if got := names(Options{ReadOnly: true, AllowDelete: true}); got != "list_dir,read_file,grep" {
		t.Errorf("ReadOnly: %s", got)
	}
}
