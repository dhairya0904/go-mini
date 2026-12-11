package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// sseServer streams two tool calls, pausing between and after them, so we can
// check that tool 0 starts before the stream ends.
func sseServer(finish string, pause time.Duration, streamDone *atomic.Int64) *httptest.Server {
	chunks := []string{
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"slow","arguments":""}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"x\":1}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"b","type":"function","function":{"name":"fast","arguments":"{}"}}]}}]}`,
		"PAUSE",
		fmt.Sprintf(`{"choices":[{"index":0,"delta":{},"finish_reason":%q}]}`, finish),
	}
	return serveChunks(chunks, pause, streamDone, nil)
}

// serveChunks streams chunks as SSE. "PAUSE" sleeps for pause; "MARK" stores
// the current time in mark (the moment the next chunk is about to be sent).
func serveChunks(chunks []string, pause time.Duration, streamDone, mark *atomic.Int64) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		for _, c := range chunks {
			switch c {
			case "PAUSE":
				time.Sleep(pause)
				continue
			case "MARK":
				mark.Store(time.Now().UnixNano())
				continue
			}
			fmt.Fprintf(w, "data: %s\n\n", c)
			f.Flush()
		}
		streamDone.Store(time.Now().UnixNano())
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
}

type fakeTool struct {
	name      string
	delay     time.Duration
	startedAt atomic.Int64
	cancelled atomic.Bool
}

func (t *fakeTool) Name() string            { return t.name }
func (t *fakeTool) Description() string     { return "" }
func (t *fakeTool) IsReadOnly() bool        { return true }
func (t *fakeTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (t *fakeTool) Call(ctx context.Context, _ json.RawMessage) (string, error) {
	t.startedAt.Store(time.Now().UnixNano())
	select {
	case <-time.After(t.delay):
		return t.name + " done", nil
	case <-ctx.Done():
		t.cancelled.Store(true)
		return "", ctx.Err()
	}
}

func TestChatStartsToolsWhileStreaming(t *testing.T) {
	var streamDone atomic.Int64
	srv := sseServer("tool_calls", 50*time.Millisecond, &streamDone)
	defer srv.Close()

	slow := &fakeTool{name: "slow", delay: 80 * time.Millisecond}
	fast := &fakeTool{name: "fast", delay: time.Millisecond}
	resp, err := NewQwen(srv.URL, "k", "m").Chat(context.Background(), Request{Tools: []Tool{slow, fast}})
	if err != nil {
		t.Fatal(err)
	}

	// slow (index 0) must start as soon as index 1 appears, before the pause ends.
	if slow.startedAt.Load() >= streamDone.Load() {
		t.Error("tool 0 did not start until the stream finished")
	}
	if len(resp.Message.ToolCalls) != 2 || string(resp.Message.ToolCalls[0].Input) != `{"x":1}` {
		t.Fatalf("bad tool calls: %+v", resp.Message.ToolCalls)
	}
	r := resp.ToolResults
	if len(r) != 2 || r[0].ToolCallID != "a" || r[1].ToolCallID != "b" || r[0].Content != "slow done" {
		t.Fatalf("results wrong or out of order: %+v", r)
	}
}

func TestChatCancelsToolsOnLength(t *testing.T) {
	var streamDone atomic.Int64
	srv := sseServer("length", 10*time.Millisecond, &streamDone)
	defer srv.Close()

	slow := &fakeTool{name: "slow", delay: time.Second}
	fast := &fakeTool{name: "fast", delay: time.Second}
	resp, err := NewQwen(srv.URL, "k", "m").Chat(context.Background(), Request{Tools: []Tool{slow, fast}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.ToolResults != nil {
		t.Errorf("expected no results, got %+v", resp.ToolResults)
	}
	if !slow.cancelled.Load() || !fast.cancelled.Load() {
		t.Error("tools were not cancelled")
	}
}

// Ollama's Qwen parser sends each call whole in one chunk. Call 0 must start
// as soon as its chunk arrives, not when call 1 shows up.
func TestChatStartsWholeCallImmediately(t *testing.T) {
	chunks := []string{
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"slow","arguments":"{\"x\":1}"}}]}}]}`,
		"PAUSE",
		"MARK",
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"b","type":"function","function":{"name":"fast","arguments":"{}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
	}
	var streamDone, call1Sent atomic.Int64
	srv := serveChunks(chunks, 100*time.Millisecond, &streamDone, &call1Sent)
	defer srv.Close()

	slow := &fakeTool{name: "slow", delay: 10 * time.Millisecond}
	fast := &fakeTool{name: "fast", delay: time.Millisecond}
	resp, err := NewQwen(srv.URL, "k", "m").Chat(context.Background(), Request{Tools: []Tool{slow, fast}})
	if err != nil {
		t.Fatal(err)
	}
	if slow.startedAt.Load() >= call1Sent.Load() {
		t.Error("call 0 waited for call 1 instead of starting when its JSON was complete")
	}
	r := resp.ToolResults
	if len(r) != 2 || r[0].ToolCallID != "a" || r[1].ToolCallID != "b" {
		t.Fatalf("results wrong or out of order: %+v", r)
	}
}

// chatWithTimeout fails the test instead of hanging forever if Chat blocks.
func chatWithTimeout(t *testing.T, url string, req Request) Response {
	t.Helper()
	type result struct {
		resp Response
		err  error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := NewQwen(url, "k", "m").Chat(context.Background(), req)
		done <- result{resp, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatal(r.err)
		}
		return r.resp
	case <-time.After(2 * time.Second):
		t.Fatal("Chat hung")
		return Response{}
	}
}

// A no-arg tool streams arguments:"", which is never valid JSON. It must still
// run (with "{}") once the stream ends.
func TestChatRunsToolWithEmptyArgs(t *testing.T) {
	chunks := []string{
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"fast","arguments":""}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
	}
	var streamDone atomic.Int64
	srv := serveChunks(chunks, 0, &streamDone, nil)
	defer srv.Close()

	fast := &fakeTool{name: "fast", delay: time.Millisecond}
	resp := chatWithTimeout(t, srv.URL, Request{Tools: []Tool{fast}})

	if len(resp.Message.ToolCalls) != 1 || string(resp.Message.ToolCalls[0].Input) != "{}" {
		t.Fatalf("bad tool calls: %+v", resp.Message.ToolCalls)
	}
	r := resp.ToolResults
	if len(r) != 1 || r[0].ToolCallID != "a" || r[0].Content != "fast done" {
		t.Fatalf("bad results: %+v", r)
	}
}

// Arguments that are still broken JSON at the end get an error result, and
// the tool is never called.
func TestChatInvalidArgsReturnsError(t *testing.T) {
	chunks := []string{
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"fast","arguments":"{\"x\":"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
	}
	var streamDone atomic.Int64
	srv := serveChunks(chunks, 0, &streamDone, nil)
	defer srv.Close()

	fast := &fakeTool{name: "fast", delay: time.Millisecond}
	resp := chatWithTimeout(t, srv.URL, Request{Tools: []Tool{fast}})

	r := resp.ToolResults
	if len(r) != 1 || r[0].ToolCallID != "a" || r[0].Role != RoleTool ||
		!strings.HasPrefix(r[0].Content, "error: invalid tool arguments") {
		t.Fatalf("bad results: %+v", r)
	}
	if fast.startedAt.Load() != 0 {
		t.Error("tool ran with invalid arguments")
	}
}

func TestChatCallsOnText(t *testing.T) {
	chunks := []string{
		`{"choices":[{"index":0,"delta":{"content":"Hel"}}]}`,
		`{"choices":[{"index":0,"delta":{"content":"lo"}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
	}
	var streamDone atomic.Int64
	srv := serveChunks(chunks, 0, &streamDone, nil)
	defer srv.Close()

	var got strings.Builder
	resp := chatWithTimeout(t, srv.URL, Request{OnText: func(d string) { got.WriteString(d) }})

	if got.String() != "Hello" {
		t.Errorf("OnText got %q, want %q", got.String(), "Hello")
	}
	if resp.Message.Content != "Hello" {
		t.Errorf("message content %q, want %q", resp.Message.Content, "Hello")
	}
}
