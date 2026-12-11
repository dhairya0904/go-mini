package agent

import (
	"clicky/internal/llm"
	"context"
	"encoding/json"
	"strings"
	"time"
)

type ActionReason string

const (
	ActionOK             ActionReason = ""
	ActionUnknownTool    ActionReason = "unknown_tool"    // no tool with that name
	ActionInvalidInput   ActionReason = "invalid_input"   // arguments aren't valid JSON
	ActionToolError      ActionReason = "tool_error"      // the tool returned an error
	ActionStateUnchanged ActionReason = "state_unchanged" // a writing tool changed nothing
	ActionStateUnread    ActionReason = "state_unread"    // couldn't take the before/after signature
	ActionCancelled      ActionReason = "cancelled"       // context cancelled during the action
)

type actionResponse struct {
	Response string // the tool's output, or the error text when it failed
	Ok       bool
	Reason   ActionReason
	Elapsed  time.Duration
}

type actionRequest struct {
	Tool    llm.ToolCall
	Payload json.RawMessage // tool input; if empty, Tool.Input is used
}

type Executor struct {
	Tools  []llm.Tool
	Signer StateSigner // only used for tools that aren't read-only
}

// executeTool is the engine: the loop decided, this acts. It returns ok or
// ONE reason. No retries.
func (e Executor) executeTool(ctx context.Context, req actionRequest) actionResponse {

	start := time.Now()

	// Every exit goes through here so Elapsed is always set, and an error
	// caused by a cancel is reported as cancelled.
	done := func(reason ActionReason, text string) actionResponse {
		if reason != ActionOK && ctx.Err() != nil {
			reason, text = ActionCancelled, "Stopped."
		}
		return actionResponse{
			Response: text,
			Ok:       reason == ActionOK,
			Reason:   reason,
			Elapsed:  time.Since(start),
		}
	}

	if ctx.Err() != nil {
		return done(ActionCancelled, "Stopped.")
	}

	// 1. Find the tool by name.
	var toolToCall llm.Tool
	for _, t := range e.Tools {
		if t.Name() == req.Tool.Name {
			toolToCall = t
			break
		}
	}

	if toolToCall == nil {
		return done(ActionUnknownTool, "no tool named "+req.Tool.Name)
	}

	// 2. Valid input. Chat no longer checks this (it doesn't run tools).
	input := req.Payload
	if len(input) == 0 {
		input = req.Tool.Input
	}
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	if !json.Valid(input) {
		return done(ActionInvalidInput, "arguments are not valid JSON: "+string(input))
	}

	// 3. Hash before it, only for tools that must change the folder.
	//    Reads change nothing, so there is nothing to compare.
	mustChange := !toolToCall.IsReadOnly()

	var before string
	if mustChange {
		if e.Signer == nil {
			return done(ActionStateUnread, "no signer to check that "+toolToCall.Name()+" changed anything")
		}
		sig, err := e.Signer.Sign(ctx)
		if err != nil {
			return done(ActionStateUnread, "before "+toolToCall.Name()+": "+err.Error())
		}
		before = sig
	}

	// 4. Act.
	out, err := toolToCall.Call(ctx, input)
	if err != nil {
		return done(ActionToolError, err.Error())
	}
	// Tools may also report failure as text starting with "error:".
	if msg, failed := strings.CutPrefix(out, "error:"); failed {
		return done(ActionToolError, strings.TrimSpace(msg))
	}

	// 5. Hash after it and compare. Same hash = the write did nothing.
	if mustChange {
		after, err := e.Signer.Sign(ctx)
		if err != nil {
			return done(ActionStateUnread, "after "+toolToCall.Name()+": "+err.Error())
		}
		if before == after {
			return done(ActionStateUnchanged, toolToCall.Name()+" reported success but the folder did not change")
		}
	}

	return done(ActionOK, out)
}
