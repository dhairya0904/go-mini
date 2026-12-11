package agent

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

var ignoredDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"vendor":       true,
	".vscode":      true,
	".idea":        true,
}

type Observer interface {
	Observe(ctx context.Context) (string, error)
}

type FolderObserver struct {
	Root       string
	MaxDepth   int
	MaxEntries int
}

func (o FolderObserver) Observe(ctx context.Context) (string, error) {
	root := o.Root
	if root == "" {
		root = "."
	}
	maxDepth := o.MaxDepth
	if maxDepth <= 0 {
		maxDepth = 2
	}
	maxEntries := o.MaxEntries
	if maxEntries <= 0 {
		maxEntries = 200
	}

	var out strings.Builder
	entries := 0

	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		if err != nil {
			if path == root {
				return err // root itself is unreadable: fail
			}

			return nil
		}

		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if rel == "." {
			return nil // don't list the root itself
		}
		if d.IsDir() && ignoredDirs[d.Name()] {
			return filepath.SkipDir
		}

		if entries >= maxEntries {
			fmt.Fprintf(&out, "... truncated (max %d entries)\n", maxEntries)
			return filepath.SkipAll
		}
		entries++

		rel = filepath.ToSlash(rel)
		out.WriteString(rel)
		if d.IsDir() {
			out.WriteString("/")
		}
		out.WriteString("\n")

		// Don't descend past maxDepth. SkipDir prunes only this branch,
		// so sibling directories are still visited.
		depth := strings.Count(rel, "/") + 1
		if d.IsDir() && depth >= maxDepth {
			return filepath.SkipDir
		}

		return nil
	})

	if walkErr != nil {
		return "", walkErr
	}

	return strings.TrimRight(out.String(), "\n"), nil
}
