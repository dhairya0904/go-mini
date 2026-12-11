package tools

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	maxGrepMatches = 50
	maxGrepLine    = 200 // characters per matching line
)

type grep struct{ workspace workspace }

func (grep) Name() string { return "grep" }
func (grep) Description() string {
	return "Search file contents with a Go regular expression. Returns `file:line: text`, at most 50 matches. path limits the search to a folder or one file; empty searches everything. Prefer this to reading many files."
}
func (grep) IsReadOnly() bool { return true }
func (grep) Schema() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "properties": {
    "pattern": {"type": "string", "description": "Go regular expression, e.g. func\\s+main"},
    "path": {"type": "string", "description": "folder or file to search, relative to the working folder; empty for everything"}
  },
  "required": ["pattern"]
}`)
}

// errEnough stops the walk once we have one match past the cap.
var errEnough = errors.New("enough matches")

func (t grep) Call(ctx context.Context, input json.RawMessage) (string, error) {
	var in struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
	}
	if err := decode(input, &in); err != nil {
		return "", err
	}
	if err := required("pattern", in.Pattern); err != nil {
		return "", err
	}
	// A bad pattern is an error, with the regexp's own message so the model
	// can fix it.
	re, err := regexp.Compile(in.Pattern)
	if err != nil {
		return "", fmt.Errorf("bad pattern: %w", err)
	}
	start, err := t.workspace.Resolve(in.Path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(start)
	if err != nil {
		return "", fmt.Errorf("no such file or folder: %s", t.workspace.Rel(start))
	}

	var matches []string
	more := false

	// searchFile appends matches from one file. Binary files are skipped.
	searchFile := func(path string) error {
		f, err := os.Open(path)
		if err != nil {
			return nil // unreadable file: skip it, don't fail the search
		}
		defer f.Close()
		if bin, err := isBinary(f); err != nil || bin {
			return nil
		}
		rel := t.workspace.Rel(path)
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		n := 0
		for sc.Scan() {
			n++
			if n%256 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			if !re.MatchString(sc.Text()) {
				continue
			}
			if len(matches) == maxGrepMatches {
				more = true
				return errEnough
			}
			text := cutRunes(strings.TrimSpace(sc.Text()), maxGrepLine)
			matches = append(matches, fmt.Sprintf("%s:%d: %s", rel, n, text))
		}
		// A line over 1 MB (bufio.ErrTooLong) or a read error stops this
		// file: keep what we found and move on to the next file.
		_ = sc.Err()
		return nil
	}

	if !info.IsDir() {
		if bin, _ := fileIsBinary(start); bin {
			return "", fmt.Errorf("binary file, not searched: %s", t.workspace.Rel(start))
		}
		err = searchFile(start)
	} else {
		err = filepath.WalkDir(start, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return nil // unreadable folder: skip
			}
			if path != start && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			// Only regular files. WalkDir doesn't follow links, and we don't
			// either: a link could point outside the folder.
			if !d.Type().IsRegular() {
				return nil
			}
			return searchFile(path)
		})
	}
	if err != nil && !errors.Is(err, errEnough) {
		return "", err
	}

	// No matches is a RESULT, not an error: it must not stop the run.
	if len(matches) == 0 {
		return "no matches", nil
	}
	out := strings.Join(matches, "\n")
	if more {
		out += "\n…more matches, narrow the pattern or path"
	}
	return out, nil
}

func fileIsBinary(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	return isBinary(f)
}
