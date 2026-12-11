package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"clicky/internal/llm"
)

// newWS makes a workspace on a fresh temp folder.
func newWS(t *testing.T) workspace {
	t.Helper()
	ws, err := newWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

// put writes rel (slash path) under the workspace root, creating parents.
func put(t *testing.T, ws workspace, rel, content string) {
	t.Helper()
	p := filepath.Join(ws.Root(), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// mkdir makes a folder under the workspace root.
func mkdir(t *testing.T, ws workspace, rel string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(ws.Root(), filepath.FromSlash(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
}

// read returns the content of rel, or "" and false if it doesn't exist.
func read(t *testing.T, ws workspace, rel string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(ws.Root(), filepath.FromSlash(rel)))
	if os.IsNotExist(err) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b), true
}

// call runs a tool with args marshalled to JSON.
func call(t *testing.T, tool llm.Tool, args map[string]any) (string, error) {
	t.Helper()
	return callCtx(context.Background(), t, tool, args)
}

func callCtx(ctx context.Context, t *testing.T, tool llm.Tool, args map[string]any) (string, error) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return tool.Call(ctx, raw)
}

// snapshot is a tiny folder fingerprint for "nothing changed" checks:
// every path with its content. Enough for small test folders.
func snapshot(t *testing.T, ws workspace) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(ws.Root(), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := ws.Rel(p)
		if d.IsDir() {
			out[rel] = "<dir>"
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[rel] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameSnapshot(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
