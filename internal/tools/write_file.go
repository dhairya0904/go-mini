package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// maxWriteBytes caps what one write_file call may write (about 1 MB).
const maxWriteBytes = 1 << 20

// writeFile creates or overwrites one file.
//
// Two checks, like TipTour's "check the specific effect, not only that
// something changed":
//   - this tool reads the file back and compares it to content
//   - the executor compares the folder fingerprint before and after
//
// The fingerprint alone can miss a same-size rewrite whose mtime didn't
// move; the read-back can't.
type writeFile struct {
	workspace workspace
	opts      Options
}

func (writeFile) Name() string { return "write_file" }
func (t writeFile) Description() string {
	d := "Create a text file, or replace one, with exactly `content`. Missing parent folders are created."
	if !t.opts.AllowOverwrite {
		d = "Create a NEW text file with exactly `content`. Missing parent folders are created. Existing files cannot be overwritten."
	}
	return d
}

// IsReadOnly is true in a dry run: nothing changes on disk, so the executor
// must not demand a change (it would fail every dry-run write with
// state_unchanged). The executor itself never needs to know about DryRun.
func (t writeFile) IsReadOnly() bool { return t.opts.DryRun }

func (writeFile) Schema() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "file to write, relative to the working folder"},
    "content": {"type": "string", "description": "the full new content of the file"}
  },
  "required": ["path", "content"]
}`)
}

func (t writeFile) Call(ctx context.Context, input json.RawMessage) (string, error) {
	var in struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := decode(input, &in); err != nil {
		return "", err
	}
	if err := required("path", in.Path); err != nil {
		return "", err
	}
	if len(in.Content) > maxWriteBytes {
		return "", fmt.Errorf("content is %s; the limit is %s", humanSize(int64(len(in.Content))), humanSize(maxWriteBytes))
	}
	p, err := t.workspace.Resolve(in.Path)
	if err != nil {
		return "", err
	}
	if p == t.workspace.Root() {
		return "", fmt.Errorf("path is required")
	}
	rel := t.workspace.Rel(p)

	// Check what is there NOW (TipTour re-matches the target before acting).
	existed := false
	mode := os.FileMode(0o644)
	if info, err := os.Lstat(p); err == nil {
		if info.IsDir() {
			return "", fmt.Errorf("%s is a folder", rel)
		}
		if !t.opts.AllowOverwrite {
			return "", fmt.Errorf("file exists; overwrite not allowed: %s", rel)
		}
		existed = true
		mode = info.Mode().Perm()

		// Same content: don't touch the disk. The folder fingerprint then
		// stays the same and the executor reports state_unchanged, which is
		// exactly TipTour's "the click did nothing" failure.
		if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, []byte(in.Content)) {
			return fmt.Sprintf("%s already has this content; nothing written", rel), nil
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}

	verb := "created"
	if existed {
		verb = "overwrote"
	}

	if t.opts.DryRun {
		return fmt.Sprintf("dry run: would write %d bytes to %s (%s)", len(in.Content), rel, verb), nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	if err := atomicWrite(p, []byte(in.Content), mode); err != nil {
		return "", err
	}

	// Effect check: read it back.
	got, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("wrote %s but cannot read it back: %w", rel, err)
	}
	if !bytes.Equal(got, []byte(in.Content)) {
		return "", fmt.Errorf("wrote %s but the content read back is different", rel)
	}

	return fmt.Sprintf("wrote %d bytes to %s (%s)", len(in.Content), rel, verb), nil
}

// atomicWrite writes to a temp file in the same folder, then renames it over
// the target. A crash leaves either the old file or the new one, never half
// of one. Same folder matters: rename is only atomic within one filesystem.
func atomicWrite(path string, data []byte, mode os.FileMode) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".clicky-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			os.Remove(tmpName)
		}
	}()

	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Chmod(tmpName, mode); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
