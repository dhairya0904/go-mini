package agent

import (
	"clicky/internal/llm"
	"context"
	"fmt"
	"slices"
	"time"
)

func (a *Agent) Run(ctx context.Context, task string) Outcome {

	maxSteps := 12
	if a.MaxSteps > 0 {
		maxSteps = a.MaxSteps
	}

	observer := a.Observer
	if observer == nil {
		observer = FolderObserver{Root: "."}
	}

	report := func(s Snapshot) {
		if a.OnStep != nil {
			a.OnStep(s)
		}
	}

	signer := a.Signer
	if signer == nil {
		signer = folderSigner{Root: "."}
	}

	tools := append(slices.Clone(a.Tools), finishTool{}, giveUpTool{})

	// The engine that acts. Only action tools: finish and give_up are
	// decisions, the loop handles them at steps 9 and 10.
	executor := Executor{Tools: a.Tools, Signer: signer}
	system := SystemPrompt(Rules)

	var (
		history    []entry
		actions    int
		step       int
		lastMillis int64
	)

	// Single finish path: every exit builds the Outcome here and sends the
	// final snapshot, so the two always agree.
	finish := func(ok bool, reason Reason, message string) Outcome {
		out := Outcome{OK: ok, Reason: reason, Message: message, Steps: actions}
		report(Snapshot{Step: step, Task: task, Note: message, Finished: true, Millis: lastMillis})
		return out
	}

	cancelled := func() Outcome { return finish(false, ReasonCancelled, "Stopped.") }

	// MaxSteps + 1 passes: the extra pass lets the model see the result of
	// the last action and still call finish.
	for range maxSteps + 1 {
		step = len(history) + 1

		// 1. Cancelled?
		if ctx.Err() != nil {
			return cancelled()
		}

		// 2. Observe the folder fresh.
		observation, err := observer.Observe(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return cancelled()
			}
			return finish(false, ReasonObserveFailed, "Couldn't read the folder: "+err.Error())
		}
		if ctx.Err() != nil {
			return cancelled()
		}

		// 3. Build the one user message for this step.
		prompt := buildStepPrompt(task, step, history, observation)

		// 4. Snapshot: thinking.
		report(Snapshot{Step: step, Task: task, Note: "thinking", Millis: lastMillis})

		// 5. Call the model, no memory: system + one user message.
		start := time.Now()
		response, err := a.Model.Chat(ctx, llm.Request{
			System:   system,
			Messages: []llm.Message{{Role: llm.RoleUser, Content: prompt}},
			Tools:    tools,
			// Decide only: Chat returns the chosen call without running
			// it. The executor acts at step 13.
			DecideOnly: true,
		})
		lastMillis = time.Since(start).Milliseconds()

		// 6. Call result.
		if err != nil {
			if ctx.Err() != nil {
				return cancelled()
			}
			return finish(false, ReasonModelError, "The model call failed: "+err.Error())
		}

		// 7. Stop reason.
		switch response.StopReason {
		case "length":
			return finish(false, ReasonTruncated, "The model's reply was cut off (too long).")
		case "content_filter":
			return finish(false, ReasonFiltered, "The model's reply was blocked by a content filter.")
		}

		// 8. Exactly one tool call. Never guess.
		calls := response.Message.ToolCalls
		if len(calls) != 1 {
			return finish(false, ReasonNoAction, fmt.Sprintf("The model returned %d tool calls; expected exactly one.", len(calls)))
		}
		call := calls[0]

		// 9. finish, before the budget check so the extra pass can succeed.
		if call.Name == finishToolName {
			answer := stringArg(call.Input, "answer")
			if answer == "" {
				answer = "Done."
			}
			return finish(true, ReasonNone, answer)
		}

		// 10. give_up.
		if call.Name == giveUpToolName {
			reason := stringArg(call.Input, "reason")
			if reason == "" {
				reason = "The model gave up without a reason."
			}
			return finish(false, ReasonGaveUp, reason)
		}

		// 11. Budget.
		if actions >= maxSteps {
			return finish(false, ReasonStepBudget, fmt.Sprintf("Stopped after %d actions without finishing.", actions))
		}

		// 12. Snapshot: the action.
		action := describeCall(call)
		report(Snapshot{Step: step, Task: task, Action: action, Note: "running " + action, Millis: lastMillis})

		// 13. Act. The loop decided; the executor acts. Ok or ONE reason.
		res := executor.executeTool(ctx, actionRequest{Tool: call})
		if res.Reason == ActionCancelled {
			return cancelled()
		}
		// First failure ends the run: no retries, not recorded in history.
		if !res.Ok {
			return finish(false, ReasonActionFailed, fmt.Sprintf("%s failed (%s): %s", action, res.Reason, res.Response))
		}
		result := res.Response

		// Cancel check after acting (TipTour checks here too).
		if ctx.Err() != nil {
			return cancelled()
		}

		// 14. Record and loop.
		history = append(history, entry{Action: action, Result: result})
		actions++
	}

	// Safety net: step 11 should have caught this.
	return finish(false, ReasonStepBudget, fmt.Sprintf("Stopped after %d actions without finishing.", actions))
}
