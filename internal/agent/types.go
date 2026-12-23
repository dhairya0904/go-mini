package agent

import (
	"clicky/internal/llm"
	"context"
)

type Reason string

const (
	ReasonNone       Reason = ""
	ReasonCancelled  Reason = "cancelled"
	ReasonStepBudget Reason = "step_budget"
	ReasonGaveUp     Reason = "gave_up"
	ReasonNoAction   Reason = "no_action"
	ReasonTruncated  Reason = "truncated"
	ReasonFiltered   Reason = "filtered"
	ReasonModelError Reason = "model_error"
)

type Kind string

const (
	KindThinking   Kind = "thinking"    // waiting for the model
	KindStreaming  Kind = "streaming"   // text arriving from the model; Note is the raw delta
	KindThought    Kind = "thought"     // the model replied; Note is its reasoning (may be empty)
	KindToolCall   Kind = "tool_call"   // Action is the call about to run
	KindToolResult Kind = "tool_result" // Note is the tool's output; Millis is how long it ran
	KindAnswer     Kind = "answer"      // the finish tool's answer; Note is the text
	KindWarn       Kind = "warn"        // something went wrong but the run goes on
	KindDone       Kind = "done"        // the run ended; Note is the final message
)

type Decision struct {
	OK      bool   // run the calls
	Comment string // why they were rejected; sent to the model
	Cancel  bool   // stop the whole run (e.g. input ended)
}

type Agent struct {
	Model    llm.Model
	Tools    []llm.Tool
	MaxSteps int
	Renderer Renderer // shows each step to the user; nil = quiet

	Confirm    func(ctx context.Context, calls []llm.ToolCall) Decision
	Trajectory string

	history []llm.Message // the conversation; carries over between turns until Reset

	// state of the current turn, set at the start of RunV2
	task       string
	system     string
	step       int
	lastMillis int64
	saveFailed bool
}

// Renderer shows the agent's progress. The agent calls Render for every
// Snapshot (thinking, a thought, a tool call, its result...); how it looks
// is up to the implementation (cmd/mini draws a spinner and colors).
type Renderer interface {
	Render(Snapshot)
}

type Snapshot struct {
	Kind   Kind
	Step   int
	Task   string
	Action string
	Note   string
	Millis int64
}

type Outcome struct {
	OK      bool
	Reason  Reason
	Message string
	Steps   int
}
