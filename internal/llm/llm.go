package llm

import (
	"context"
	"encoding/json"
)

type Model interface {
	Name() string
	Chat(ctx context.Context, req Request) (Response, error)
}

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type Message struct {
	Role       Role       `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type Request struct {
	System   string
	Messages []Message
	Tools    []Tool
	OnText   func(delta string) // optional; called as text streams in

	// DecideOnly: Chat returns the tool calls the model picked but does NOT
	// run them, and Response.ToolResults is nil. The agent loop sets this so
	// deciding (the model) and acting (the executor) stay separate.
	DecideOnly bool
}

type Response struct {
	Message     Message
	StopReason  string
	ToolResults []Message // tool outputs, in call order; started while streaming
}
