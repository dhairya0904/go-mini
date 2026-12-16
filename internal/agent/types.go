package agent

import "clicky/internal/llm"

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

type Agent struct {
	Model    llm.Model
	Tools    []llm.Tool
	MaxSteps int
	OnStep   func(Snapshot)

	// Trajectory: RunV2 only. If set, the whole run (history + outcome) is
	// written to this file as JSON after every step.
	Trajectory string

	// history is the whole conversation, kept across RunV2 calls until Reset.
	history []llm.Message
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
