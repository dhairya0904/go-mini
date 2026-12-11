package tools

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolve(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "a/b.txt", "hi")
	put(t, ws, "inside.txt", "x")
	put(t, ws, ".env", "SECRET=1")

	// A link inside the folder pointing outside it (to another temp dir).
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "passwd"), []byte("root"), 0o644); err != nil {
		t.Fatal(err)
	}
	must(t, os.Symlink(outside, filepath.Join(ws.Root(), "escape")))
	must(t, os.Symlink(filepath.Join(outside, "passwd"), filepath.Join(ws.Root(), "escape.txt")))
	// A link inside pointing inside: fine.
	must(t, os.Symlink(filepath.Join(ws.Root(), "inside.txt"), filepath.Join(ws.Root(), "alias.txt")))
	// A link with a normal name pointing at a hidden file.
	must(t, os.Symlink(filepath.Join(ws.Root(), ".env"), filepath.Join(ws.Root(), "notes.txt")))

	ok := []struct{ in, want string }{
		{"", "."},
		{".", "."},
		{"a/b.txt", "a/b.txt"},
		{"a/./b.txt", "a/b.txt"},
		{"a/../a/b.txt", "a/b.txt"},
		{"new/file.txt", "new/file.txt"}, // doesn't exist yet: fine
		{"alias.txt", "alias.txt"},       // link that stays inside
		{"  a/b.txt  ", "a/b.txt"},
	}
	for _, c := range ok {
		got, err := ws.Resolve(c.in)
		if err != nil {
			t.Errorf("Resolve(%q) error: %v", c.in, err)
			continue
		}
		if ws.Rel(got) != c.want {
			t.Errorf("Resolve(%q) = %q, want %q", c.in, ws.Rel(got), c.want)
		}
	}

	bad := []string{
		"/etc/passwd",
		"../x",
		"a/../../x",
		"..",
		"escape/passwd", // through a link to outside
		"escape.txt",    // a link to a file outside
		"escape/new.txt",
		".git/HEAD",
		".env",
		"a/.hidden/x",
		"notes.txt", // link to a hidden file
	}
	for _, in := range bad {
		if got, err := ws.Resolve(in); err == nil {
			t.Errorf("Resolve(%q) = %q, want error", in, got)
		}
	}
}

func TestNewWorkspaceRejectsFile(t *testing.T) {
	ws := newWS(t)
	put(t, ws, "f.txt", "x")
	if _, err := newWorkspace(filepath.Join(ws.Root(), "f.txt")); err == nil {
		t.Fatal("want error for a file root")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
