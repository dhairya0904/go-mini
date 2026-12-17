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

type Decision struct {
	OK      bool   // run the calls
	Comment string // why they were rejected; sent to the model
	Cancel  bool   // stop the whole run (e.g. input ended)
}

type Agent struct {
	Model    llm.Model
	Tools    []llm.Tool
	MaxSteps int
	OnStep   func(Snapshot)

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

type Snapshot struct {
	Step     int
	Task     string
	Action   string
	Note     string
	Finished bool
	Millis   int64
}

type Outcome struct {
	OK      bool
	Reason  Reason
	Message string
	Steps   int
}
