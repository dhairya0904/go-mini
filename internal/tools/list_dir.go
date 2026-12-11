package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// maxListEntries caps list_dir output, like the observer's MaxEntries.
const maxListEntries = 200

// listDir lists ONE folder, one level deep.
//
// Why have it when the observer already shows the folder? The observer stops
// at 2 levels. list_dir lets the model look deeper on purpose, the way TipTour
// scrolls to reveal more targets.
type listDir struct{ workspace workspace }

func (listDir) Name() string { return "list_dir" }
func (listDir) Description() string {
	return "List one folder, one level deep. path is relative to the working folder; empty means the root. Folders end with /, files show their size."
}
func (listDir) IsReadOnly() bool { return true }
func (listDir) Schema() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "folder to list, relative to the working folder; empty for the root"}
  }
}`)
}

func (t listDir) Call(ctx context.Context, input json.RawMessage) (string, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := decode(input, &in); err != nil {
		return "", err
	}
	// Resolve first, always. Nothing touches the disk before this.
	dir, err := t.workspace.Resolve(in.Path)
	if err != nil {
		return "", err
	}

	// Check the target is the KIND of thing we expect, as it is now.
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("no such folder: %s", t.workspace.Rel(dir))
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a folder: %s (use read_file)", t.workspace.Rel(dir))
	}

	entries, err := os.ReadDir(dir) // already sorted by name
	if err != nil {
		return "", err
	}

	var b strings.Builder
	shown, skipped := 0, 0
	for _, e := range entries {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if shown == maxListEntries {
			skipped++
			continue
		}
		shown++

		switch {
		case e.IsDir():
			fmt.Fprintf(&b, "%s/\n", e.Name())
		case e.Type()&os.ModeSymlink != 0:
			fmt.Fprintf(&b, "%s  (link)\n", e.Name())
		default:
			info, err := e.Info()
			if err != nil {
				// Vanished between ReadDir and Info: just show the name.
				fmt.Fprintf(&b, "%s\n", e.Name())
				continue
			}
			fmt.Fprintf(&b, "%s  (%s)\n", e.Name(), humanSize(info.Size()))
		}
	}

	if shown == 0 {
		return "(empty)", nil
	}
	if skipped > 0 {
		fmt.Fprintf(&b, "…and %d more\n", skipped)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}
