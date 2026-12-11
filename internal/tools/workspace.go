package tools

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var (
	errAbsolute = errors.New("use a path relative to the folder")
	errOutside  = errors.New("path is outside the folder")
)

type workspace struct {
	root string // absolute, symlinks resolved: build it with newWorkspace
}

// newWorkspace makes root absolute and resolves its links, so "is X inside
// root?" is a plain prefix check. (On macOS /var is a link to /private/var:
// without this every inside check fails.)
func newWorkspace(root string) (workspace, error) {
	if root == "" {
		root = "."
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return workspace{}, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return workspace{}, err
	}
	info, err := os.Stat(real)
	if err != nil {
		return workspace{}, err
	}
	if !info.IsDir() {
		return workspace{}, fmt.Errorf("workspace root is not a folder: %s", root)
	}
	return workspace{root: real}, nil
}

func (w *workspace) Rel(abs string) string {
	rel, err := filepath.Rel(w.root, abs)
	if err != nil {
		return abs
	}

	return filepath.ToSlash(rel)
}

func (w *workspace) Resolve(rel string) (string, error) {

	rel = strings.TrimSpace(rel)
	if rel == "" || rel == "." {
		return w.root, nil
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", fmt.Errorf("%w: %q", errAbsolute, rel)
	}

	cleaned := filepath.Clean(filepath.FromSlash(rel))
	if cleaned == "." {
		return w.root, nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q", errOutside, rel)
	}
	if hidden(cleaned) {
		return "", fmt.Errorf("hidden path not allowed: %q", rel)
	}

	full := filepath.Join(w.root, cleaned)

	// Symlinks: walk up to the deepest part that exists now (a file about to
	// be created doesn't exist yet), follow its links, and check the real
	// place is still inside the root and not hidden.
	existing := full
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}
	real, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", fmt.Errorf("cannot resolve %q: %w", rel, err)
	}
	if !w.inside(real) {
		return "", fmt.Errorf("%w: %q (link points outside)", errOutside, rel)
	}
	if realRel, err := filepath.Rel(w.root, real); err == nil && realRel != "." && hidden(realRel) {
		return "", fmt.Errorf("hidden path not allowed: %q (link points to a hidden path)", rel)
	}

	// Return the path as written, not the link target: delete/move act on
	// the link itself, reads follow it (target checked above).
	return full, nil
}

// inside reports whether p (absolute, link-free) is the root or under it.
func (w *workspace) inside(p string) bool {
	return p == w.root || strings.HasPrefix(p, w.root+string(filepath.Separator))
}

// hidden reports whether any part of a relative path starts with ".".
func hidden(rel string) bool {
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		if strings.HasPrefix(part, ".") && part != "." && part != ".." {
			return true
		}
	}
	return false
}
