package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// move renames a file or folder. It NEVER overwrites: if `to` exists the
// model has to delete it first, and delete is behind a flag.
type move struct {
	workspace workspace
	opts      Options
}

func (move) Name() string { return "move" }
func (move) Description() string {
	return "Move or rename a file or folder. `to` must not exist yet; missing parent folders are created."
}
func (t move) IsReadOnly() bool { return t.opts.DryRun } // see writeFile.IsReadOnly
func (move) Schema() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "properties": {
    "from": {"type": "string", "description": "existing file or folder, relative to the working folder"},
    "to": {"type": "string", "description": "new path, relative to the working folder; must not exist"}
  },
  "required": ["from", "to"]
}`)
}

func (t move) Call(ctx context.Context, input json.RawMessage) (string, error) {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := decode(input, &in); err != nil {
		return "", err
	}
	if err := required("from", in.From); err != nil {
		return "", err
	}
	if err := required("to", in.To); err != nil {
		return "", err
	}
	src, err := t.workspace.Resolve(in.From)
	if err != nil {
		return "", err
	}
	dst, err := t.workspace.Resolve(in.To)
	if err != nil {
		return "", err
	}
	if src == t.workspace.Root() || dst == t.workspace.Root() {
		return "", fmt.Errorf("cannot move the root folder")
	}
	from, to := t.workspace.Rel(src), t.workspace.Rel(dst)

	if _, err := os.Lstat(src); err != nil {
		return "", fmt.Errorf("from does not exist: %s", from)
	}
	if _, err := os.Lstat(dst); err == nil {
		return "", fmt.Errorf("to already exists: %s (move never overwrites)", to)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if src == dst {
		return "", fmt.Errorf("from and to are the same path")
	}
	if strings.HasPrefix(dst, src+string(filepath.Separator)) {
		return "", fmt.Errorf("cannot move %s into itself", from)
	}

	if t.opts.DryRun {
		return fmt.Sprintf("dry run: would move %s → %s", from, to), nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(src, dst); err != nil {
		return "", err
	}

	// Effect check: from is gone, to is there.
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		return "", fmt.Errorf("moved but %s is still there", from)
	}
	if _, err := os.Lstat(dst); err != nil {
		return "", fmt.Errorf("moved but %s is missing", to)
	}
	return fmt.Sprintf("moved %s → %s", from, to), nil
}
