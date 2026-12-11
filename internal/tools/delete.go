package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
)

// deleteFile removes ONE file. It is only in the tool list when
// Options.AllowDelete is set, so by default the model never even sees it.
// Folders are refused for now (deleting a folder is a later option).
type deleteFile struct {
	workspace workspace
	opts      Options
}

func (deleteFile) Name() string { return "delete" }
func (deleteFile) Description() string {
	return "Delete one file. Folders cannot be deleted."
}
func (t deleteFile) IsReadOnly() bool { return t.opts.DryRun } // see writeFile.IsReadOnly
func (deleteFile) Schema() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "file to delete, relative to the working folder"}
  },
  "required": ["path"]
}`)
}

func (t deleteFile) Call(ctx context.Context, input json.RawMessage) (string, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := decode(input, &in); err != nil {
		return "", err
	}
	if err := required("path", in.Path); err != nil {
		return "", err
	}
	p, err := t.workspace.Resolve(in.Path)
	if err != nil {
		return "", err
	}
	if p == t.workspace.Root() {
		return "", fmt.Errorf("refusing to delete the root folder")
	}
	rel := t.workspace.Rel(p)

	info, err := os.Lstat(p)
	if err != nil {
		return "", fmt.Errorf("no such file: %s", rel)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a folder; only files can be deleted", rel)
	}

	if t.opts.DryRun {
		return fmt.Sprintf("dry run: would delete %s", rel), nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	if err := os.Remove(p); err != nil {
		return "", err
	}
	// Effect check: it's gone.
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		return "", fmt.Errorf("deleted but %s is still there", rel)
	}
	return fmt.Sprintf("deleted %s", rel), nil
}
