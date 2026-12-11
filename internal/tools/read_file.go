package tools

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"clicky/internal/llm"
)

const limitFIleLength = 8 * 1000

var _ llm.Tool = readFile{}

type readFile struct {
	workspace workspace
}

type readFileInput struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

func (readFile) Name() string { return "read_file" }
func (readFile) Description() string {
	return "Read a text file. Lines are numbered like `12│ text`. Output is capped at about 8 KB; if it is cut short, call again with the start_line it tells you."
}
func (readFile) IsReadOnly() bool {
	return true
}

func (readFile) Schema() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "file to read, relative to the working folder"},
    "start_line": {"type": "integer", "description": "first line to return (1-based); default 1"},
	"end_line": {"type": "integer", "description": "last line to return (1-based); default max"}
  },
  "required": ["path"]
}`)
}

func (r readFile) Call(ctx context.Context, input json.RawMessage) (string, error) {

	var readFileInput readFileInput
	if err := json.Unmarshal(input, &readFileInput); err != nil {
		return "", err
	}

	path := strings.TrimSpace(readFileInput.Path)
	absolute, err := r.workspace.Resolve(path)
	if err != nil {
		return "", err
	}
	rel := r.workspace.Rel(absolute)

	info, err := os.Stat(absolute)
	if err != nil {
		return "", fmt.Errorf("no such file: %s", rel)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a folder (use list_dir)", rel)
	}

	// reading file
	f, err := os.Open(absolute)
	if err != nil {
		return "", err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	var fileContent strings.Builder
	var bytesRead int

	lineNo := 1
	for scanner.Scan() {

		if readFileInput.EndLine > 0 && lineNo > readFileInput.EndLine {
			break
		}

		if bytesRead > limitFIleLength {
			fmt.Fprintf(&fileContent, "… cut at 8 KB. Call again with start_line=%d to read more.\n", lineNo)
			break
		}

		if lineNo >= readFileInput.StartLine {
			// "12│ text": the format the Description promises the model.
			n, _ := fmt.Fprintf(&fileContent, "%d│ %s\n", lineNo, scanner.Bytes())
			bytesRead += n
		}

		lineNo++
	}

	// Err is only meaningful after Scan returns false (e.g. a line over 64 KB).
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("reading %s: %w", rel, err)
	}

	return fileContent.String(), nil
}
