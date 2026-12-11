package llm

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// With DecideOnly, Chat returns the calls but runs no tool.
func TestChatDecideOnlyRunsNothing(t *testing.T) {
	var streamDone atomic.Int64
	srv := sseServer("tool_calls", 10*time.Millisecond, &streamDone)
	defer srv.Close()

	slow := &fakeTool{name: "slow", delay: time.Millisecond}
	fast := &fakeTool{name: "fast", delay: time.Millisecond}
	resp, err := NewQwen(srv.URL, "k", "m").Chat(context.Background(),
		Request{Tools: []Tool{slow, fast}, DecideOnly: true})
	if err != nil {
		t.Fatal(err)
	}

	if slow.startedAt.Load() != 0 || fast.startedAt.Load() != 0 {
		t.Error("a tool ran even though DecideOnly was set")
	}
	if resp.ToolResults != nil {
		t.Errorf("want no results, got %+v", resp.ToolResults)
	}
	if len(resp.Message.ToolCalls) != 2 || resp.Message.ToolCalls[0].Name != "slow" ||
		string(resp.Message.ToolCalls[0].Input) != `{"x":1}` {
		t.Fatalf("calls not returned intact: %+v", resp.Message.ToolCalls)
	}
	if resp.StopReason != "tool_calls" {
		t.Errorf("stop reason = %q", resp.StopReason)
	}
}
