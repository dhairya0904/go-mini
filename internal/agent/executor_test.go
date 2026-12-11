package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"clicky/internal/llm"
)

// ---- Fakes ------------------------------------------------------------------

// writeTool is a fake tool that is NOT read-only, so the executor checks
// that the folder changed. It does nothing itself; fakeSigner decides
// whether "the folder changed".
type writeTool struct {
	err error
}

func (*writeTool) Name() string            { return "write" }
func (*writeTool) Description() string     { return "pretend to write" }
func (*writeTool) IsReadOnly() bool        { return false }
func (*writeTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (t *writeTool) Call(context.Context, json.RawMessage) (string, error) {
	if t.err != nil {
		return "", t.err
	}
	return "wrote", nil
}

// fakeSigner returns its signatures in order (before, after, ...), or err.
type fakeSigner struct {
	mu    sync.Mutex
	sigs  []string
	err   error
	calls int
}

func (s *fakeSigner) Sign(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.err != nil {
		return "", s.err
	}
	if s.calls > len(s.sigs) {
		return "", errors.New("fakeSigner: out of signatures")
	}
	return s.sigs[s.calls-1], nil
}

// cancellingTool cancels the context mid-call and fails, like Ctrl+C during
// a slow tool.
type cancellingTool struct{ cancel context.CancelFunc }

func (cancellingTool) Name() string            { return "cancel_me" }
func (cancellingTool) Description() string     { return "" }
func (cancellingTool) IsReadOnly() bool        { return true }
func (cancellingTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (t cancellingTool) Call(ctx context.Context, _ json.RawMessage) (string, error) {
	t.cancel()
	return "", ctx.Err()
}

func call(name, input string) actionRequest {
	return actionRequest{Tool: llm.ToolCall{ID: "c1", Name: name, Input: json.RawMessage(input)}}
}

// ---- Executor ---------------------------------------------------------------

func TestExecute(t *testing.T) {
	tests := []struct {
		name     string
		tools    []llm.Tool
		signer   StateSigner
		req      actionRequest
		want     ActionReason
		wantText string
	}{
		{
			name:     "read tool ok, no signature needed",
			tools:    []llm.Tool{&echoTool{}},
			signer:   &fakeSigner{err: errors.New("must not be called")},
			req:      call("echo", `{"reply":"hi back"}`),
			want:     ActionOK,
			wantText: "hi back",
		},
		{
			name:  "unknown tool",
			tools: []llm.Tool{&echoTool{}},
			req:   call("nope", `{}`),
			want:  ActionUnknownTool,
		},
		{
			name:  "invalid JSON input",
			tools: []llm.Tool{&echoTool{}},
			req:   call("echo", `{"text":`),
			want:  ActionInvalidInput,
		},
		{
			name:     "empty input becomes {}",
			tools:    []llm.Tool{&echoTool{}},
			req:      call("echo", ``),
			want:     ActionOK,
			wantText: "",
		},
		{
			name:     "tool returns error: text",
			tools:    []llm.Tool{&echoTool{}},
			req:      call("echo", `{"reply":"error: boom"}`),
			want:     ActionToolError,
			wantText: "boom",
		},
		{
			name:     "tool returns a Go error",
			tools:    []llm.Tool{&writeTool{err: errors.New("disk full")}},
			signer:   &fakeSigner{sigs: []string{"a", "b"}},
			req:      call("write", `{}`),
			want:     ActionToolError,
			wantText: "disk full",
		},
		{
			name:     "write changed the folder",
			tools:    []llm.Tool{&writeTool{}},
			signer:   &fakeSigner{sigs: []string{"a", "b"}},
			req:      call("write", `{}`),
			want:     ActionOK,
			wantText: "wrote",
		},
		{
			name:   "write changed nothing",
			tools:  []llm.Tool{&writeTool{}},
			signer: &fakeSigner{sigs: []string{"a", "a"}},
			req:    call("write", `{}`),
			want:   ActionStateUnchanged,
		},
		{
			name:   "write with no signer",
			tools:  []llm.Tool{&writeTool{}},
			signer: nil,
			req:    call("write", `{}`),
			want:   ActionStateUnread,
		},
		{
			name:   "signer fails",
			tools:  []llm.Tool{&writeTool{}},
			signer: &fakeSigner{err: errors.New("permission denied")},
			req:    call("write", `{}`),
			want:   ActionStateUnread,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := Executor{Tools: tt.tools, Signer: tt.signer}.executeTool(context.Background(), tt.req)
			if res.Reason != tt.want || res.Ok != (tt.want == ActionOK) {
				t.Fatalf("got %+v, want reason %q", res, tt.want)
			}
			if tt.wantText != "" && res.Response != tt.wantText {
				t.Errorf("text = %q, want %q", res.Response, tt.wantText)
			}
		})
	}
}

func TestExecuteCancelledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	echo := &echoTool{}
	res := Executor{Tools: []llm.Tool{echo}}.executeTool(ctx, call("echo", `{}`))
	if res.Reason != ActionCancelled || echo.calls.Load() != 0 {
		t.Fatalf("got %+v, echo ran %d times", res, echo.calls.Load())
	}
}

func TestExecuteErrorDuringCancelIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res := Executor{Tools: []llm.Tool{cancellingTool{cancel}}}.executeTool(ctx, call("cancel_me", `{}`))
	if res.Reason != ActionCancelled {
		t.Fatalf("got %+v", res)
	}
}

// ---- FolderSigner -------------------------------------------------------------

func TestFolderSigner(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sign := func() string {
		t.Helper()
		s, err := folderSigner{Root: root}.Sign(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	write("a.txt", "one")
	s1 := sign()
	if s1 != sign() {
		t.Fatal("same folder must give the same signature")
	}

	write("deep/er/still/b.txt", "x") // deeper than the observer's depth limit
	s2 := sign()
	if s2 == s1 {
		t.Error("creating a deep file did not change the signature")
	}

	write("a.txt", "one plus more")
	s3 := sign()
	if s3 == s2 {
		t.Error("rewriting a file did not change the signature")
	}

	if err := os.Rename(filepath.Join(root, "a.txt"), filepath.Join(root, "c.txt")); err != nil {
		t.Fatal(err)
	}
	s4 := sign()
	if s4 == s3 {
		t.Error("renaming a file did not change the signature")
	}

	write(".git/HEAD", "ref")
	if sign() != s4 {
		t.Error("changes inside hidden folders should be ignored")
	}
}

func TestFolderSignerMissingRoot(t *testing.T) {
	if _, err := (folderSigner{Root: filepath.Join(t.TempDir(), "nope")}).Sign(context.Background()); err == nil {
		t.Fatal("want error for a missing root")
	}
}
