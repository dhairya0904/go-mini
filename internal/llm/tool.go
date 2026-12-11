package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type Tool interface {
	Name() string
	Description() string
	IsReadOnly() bool
	Schema() json.RawMessage
	Call(ctx context.Context, input json.RawMessage) (string, error)
}

func RunTool(ctx context.Context, tools []Tool, call ToolCall) Message {
	out := "error: unknown tool " + call.Name
	for _, t := range tools {
		if t.Name() == call.Name {
			res, err := t.Call(ctx, call.Input)
			if err != nil {
				res = "error: " + err.Error()
			}
			out = res
			break
		}
	}

	return Message{Role: RoleTool, Content: out, ToolCallID: call.ID}
}

func executeTool(ctx context.Context, tools []Tool, call ToolCall) Message {

	fmt.Fprintf(os.Stderr, "\n  ▶ starting %s(%s)\n", call.Name, call.Input)
	t := time.Now()
	msg := RunTool(ctx, tools, call)
	fmt.Fprintf(os.Stderr, "  ✓ %s done in %s\n", call.Name, time.Since(t).Round(time.Millisecond))

	return msg
}
