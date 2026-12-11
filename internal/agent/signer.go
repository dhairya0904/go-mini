package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

type StateSigner interface {
	Sign(ctx context.Context) (string, error)
}

type folderSigner struct {
	Root string
}

// folderSigner fingerprints a folder: every file's path, mode, size and
// modification time, hashed. Any create, delete, rename or write changes at
// least one of those, so the hash changes. No depth limit (unlike the
// observer), so a write deep in the tree still counts.
func (f folderSigner) Sign(ctx context.Context) (string, error) {

	root := f.Root
	if root == "" {
		root = "."
	}

	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {

		if ctx.Err() != nil {
			return ctx.Err()
		}

		if err != nil {
			return err
		}

		if path != root && d.IsDir() && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			return filepath.SkipDir
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		// Directories: size/mtime are noisy across filesystems, path+mode is enough.
		if d.IsDir() {
			fmt.Fprintf(h, "%s\t%s\n", filepath.ToSlash(rel), info.Mode())
			return nil
		}

		fmt.Fprintf(h, "%s\t%s\t%d\t%d\n", filepath.ToSlash(rel), info.Mode(), info.Size(), info.ModTime().UnixNano())
		return nil
	})

	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
