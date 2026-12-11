package agent

import (
	"context"
	"encoding/json"
)

// The loop recognises the control tools by these names.
const (
	finishToolName = "finish"
	giveUpToolName = "give_up"
)

// finishTool: the model calls finish({"answer": "..."}) when the task is done.
type finishTool struct{}

func (finishTool) Name() string { return finishToolName }
func (finishTool) Description() string {
	return "Call this when the task is complete. Put the final answer for the user in `answer`."
}
func (finishTool) IsReadOnly() bool { return true }
func (finishTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {"answer": {"type": "string", "description": "The final answer for the user."}},
		"required": ["answer"]
	}`)
}

// Call does nothing. Chat runs every tool the model picks, so it must exist;
// the loop reads `answer` from the call's input instead.
func (finishTool) Call(context.Context, json.RawMessage) (string, error) { return "ok", nil }

// giveUpTool: the model calls give_up({"reason": "..."}) when the task can't be done.
type giveUpTool struct{}

func (giveUpTool) Name() string { return giveUpToolName }
func (giveUpTool) Description() string {
	return "Call this when the task cannot be done with the available tools. Explain why in `reason`."
}
func (giveUpTool) IsReadOnly() bool { return true }
func (giveUpTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {"reason": {"type": "string", "description": "Why the task cannot be done."}},
		"required": ["reason"]
	}`)
}
func (giveUpTool) Call(context.Context, json.RawMessage) (string, error) { return "ok", nil }

func stringArg(input json.RawMessage, key string) string {
	var m map[string]any
	if json.Unmarshal(input, &m) != nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}
