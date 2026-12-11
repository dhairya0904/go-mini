package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// makeTree builds:
//
//	.git/HEAD
//	a/a1.txt
//	a/sub/deep.txt
//	b/b1.txt
//	top.txt
func makeTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := []string{
		".git/HEAD",
		"a/a1.txt",
		"a/sub/deep.txt",
		"b/b1.txt",
		"top.txt",
	}
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestFolderObserver_Observe(t *testing.T) {
	root := makeTree(t)

	tests := []struct {
		name string
		obs  FolderObserver
		want string
	}{
		{
			name: "depth 1 shows only top level",
			obs:  FolderObserver{Root: root, MaxDepth: 1},
			want: "a/\nb/\ntop.txt",
		},
		{
			name: "depth 2 shows both siblings, no grandchildren",
			obs:  FolderObserver{Root: root, MaxDepth: 2},
			want: "a/\na/a1.txt\na/sub/\nb/\nb/b1.txt\ntop.txt",
		},
		{
			name: "depth 3 shows everything except .git",
			obs:  FolderObserver{Root: root, MaxDepth: 3},
			want: "a/\na/a1.txt\na/sub/\na/sub/deep.txt\nb/\nb/b1.txt\ntop.txt",
		},
		{
			name: "max entries truncates",
			obs:  FolderObserver{Root: root, MaxDepth: 2, MaxEntries: 2},
			want: "a/\na/a1.txt\n... truncated (max 2 entries)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.obs.Observe(context.Background())
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got:\n%s\n\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestFolderObserver_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := FolderObserver{Root: makeTree(t)}.Observe(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}

func TestFolderObserver_MissingRoot(t *testing.T) {
	_, err := FolderObserver{Root: filepath.Join(t.TempDir(), "nope")}.Observe(context.Background())
	if err == nil {
		t.Fatal("want error for missing root, got nil")
	}
}
