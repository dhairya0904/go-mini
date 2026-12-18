package agent

import (
	"clicky/internal/llm"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

const maxBadReplies = 3

type trajectory struct {
	Task     string        `json:"task"`
	Model    string        `json:"model"`
	System   string        `json:"system"`
	Steps    int           `json:"steps"`
	Outcome  *Outcome      `json:"outcome"`
	Messages []llm.Message `json:"messages"`
}

func (a *Agent) Reset() {
	a.history = nil
}

func (a *Agent) RunV2(ctx context.Context, task string) Outcome {

	maxSteps := 50
	if a.MaxSteps > 0 {
		maxSteps = a.MaxSteps
	}

	tools := append(slices.Clone(a.Tools), finishTool{}, giveUpTool{})
	a.task = task
	a.system = getSystemPrompt()
	a.history = append(a.history, llm.Message{Role: llm.RoleUser, Content: task})
	a.step, a.lastMillis, a.saveFailed = 0, 0, false
	var badReplies int

	// ---------- loop ----------

	for range maxSteps + 1 {
		a.save(nil) // everything up to the previous step
		a.step++

		if ctx.Err() != nil {
			return a.cancelled()
		}

		if a.step > maxSteps {
			return a.finish(false, ReasonStepBudget, fmt.Sprintf("Stopped after %d steps without finishing.", maxSteps))
		}

		// ---------- ask the model ----------

		a.report(Snapshot{Kind: KindThinking, Step: a.step, Task: a.task, Millis: a.lastMillis})

		start := time.Now()
		resp, err := a.Model.Chat(ctx, llm.Request{
			System:     a.system,
			Messages:   a.history,
			Tools:      tools,
			DecideOnly: true,
			OnText: func(delta string) {
				a.report(Snapshot{Kind: KindStreaming, Step: a.step, Task: a.task, Note: delta})
			},
		})
		a.lastMillis = time.Since(start).Milliseconds()

		if err != nil {
			if ctx.Err() != nil {
				return a.cancelled()
			}
			return a.finish(false, ReasonModelError, "The model call failed: "+err.Error())
		}
		if resp.StopReason == "content_filter" {
			return a.finish(false, ReasonFiltered, "The model's reply was blocked by a content filter.")
		}

		reply := resp.Message
		reply.Role = llm.RoleAssistant
		truncated := resp.StopReason == "length"

		// ---------- plain-text reply: that's the answer ----------

		// No tool call but some text: the model answered directly (common in
		// chat). Take it as the final answer rather than nudging and paying
		// for another turn. The user already saw it streamed in.
		if text := strings.TrimSpace(reply.Content); !truncated && len(reply.ToolCalls) == 0 && text != "" {
			return a.finish(true, ReasonNone, text)
		}

		// ---------- truncated or empty reply ----------

		if truncated || len(reply.ToolCalls) == 0 {
			badReplies++

			var nudge string
			if truncated {
				reply.ToolCalls = nil
				if reply.Content == "" {
					reply.Content = "(reply cut off)"
				}
				nudge = "Your reply was cut off because it was too long. Be more concise: " +
					"a short reasoning line, then the tool call. Write long files in smaller pieces."
			} else {
				nudge = "Your reply was empty. Call a tool: bash to work, " +
					"finish when the task is done, give_up if it can't be done."
			}
			a.history = append(a.history, reply, llm.Message{Role: llm.RoleUser, Content: nudge})

			if badReplies >= maxBadReplies {
				if truncated {
					return a.finish(false, ReasonTruncated, fmt.Sprintf("The model's reply was cut off %d times in a row.", badReplies))
				}
				return a.finish(false, ReasonNoAction, fmt.Sprintf("The model replied %d times in a row without calling a tool.", badReplies))
			}
			continue
		}
		badReplies = 0

		// ---------- running tools ----------

		a.history = append(a.history, reply)

		// ask the user to run tools
		var toAsk []llm.ToolCall
		for _, call := range reply.ToolCalls {
			if call.Name != finishToolName && call.Name != giveUpToolName {
				toAsk = append(toAsk, call)
				a.report(Snapshot{Kind: KindToolCall, Step: a.step, Task: a.task, Action: describeCall(call), Millis: a.lastMillis})
			}
		}

		if a.Confirm != nil && len(toAsk) > 0 {
			decision := a.Confirm(ctx, toAsk)
			if ctx.Err() != nil || decision.Cancel {
				return a.cancelled()
			}

			if !decision.OK {
				// tell the model why, and let it try again
				for _, call := range reply.ToolCalls {
					a.history = append(a.history, llm.Message{Role: llm.RoleTool, Content: "Rejected by user: " + decision.Comment, ToolCallID: call.ID})
				}

				continue
			}
		}

		// ---------- run the tools ----------

		for _, call := range reply.ToolCalls {
			switch call.Name {
			case finishToolName:
				answer := stringArg(call.Input, "answer")
				if answer == "" {
					answer = "Done."
				}

				if reply.Content != "" {
					answer = "\n" + answer
				}
				a.report(Snapshot{Kind: KindStreaming, Step: a.step, Task: a.task, Note: answer})
				answer = strings.TrimSpace(answer)

				a.history = append(a.history, llm.Message{Role: llm.RoleTool, Content: "ok", ToolCallID: call.ID})
				return a.finish(true, ReasonNone, answer)

			case giveUpToolName:
				reason := stringArg(call.Input, "reason")
				if reason == "" {
					reason = "The model gave up without a reason."
				}

				a.history = append(a.history, llm.Message{Role: llm.RoleTool, Content: "ok", ToolCallID: call.ID})
				return a.finish(false, ReasonGaveUp, reason)
			}

			start := time.Now()
			result := llm.RunTool(ctx, tools, call)
			if ctx.Err() != nil {
				return a.cancelled()
			}
			a.report(Snapshot{Kind: KindToolResult, Step: a.step, Task: a.task, Action: describeCall(call), Note: result.Content, Millis: time.Since(start).Milliseconds()})

			a.history = append(a.history, result)
		}
	}

	// Safety net: the budget check above should have caught this.
	return a.finish(false, ReasonStepBudget, fmt.Sprintf("Stopped after %d steps without finishing.", maxSteps))
}

func (a *Agent) report(s Snapshot) {
	if a.Renderer != nil {
		a.Renderer.Render(s)
	}
}

func (a *Agent) save(out *Outcome) {
	if a.Trajectory == "" {
		return
	}

	if err := saveTrajectory(a.Trajectory, trajectory{
		Task:     a.task,
		Model:    a.Model.Name(),
		System:   a.system,
		Steps:    a.step,
		Outcome:  out,
		Messages: a.history,
	}); err != nil && !a.saveFailed {
		a.saveFailed = true
		a.report(Snapshot{Kind: KindWarn, Step: a.step, Task: a.task, Note: "couldn't save trajectory: " + err.Error()})
	}
}

func (a *Agent) finish(ok bool, reason Reason, message string) Outcome {
	note := "not run: the run ended"
	if reason == ReasonCancelled {
		note = "not run: cancelled by user"
	}
	a.closeOpenCalls(note)

	switch reason {
	case ReasonCancelled:
		a.history = append(a.history, llm.Message{Role: llm.RoleUser, Content: "Cancelled by user. All commands were rejected and not executed."})
	case ReasonNone, ReasonGaveUp: // finish / give_up: the answer is the reply
		a.history = append(a.history, llm.Message{Role: llm.RoleAssistant, Content: message})
	}

	out := Outcome{OK: ok, Reason: reason, Message: message, Steps: a.step}
	a.save(&out)
	a.report(Snapshot{Kind: KindDone, Step: a.step, Task: a.task, Note: message, Millis: a.lastMillis})
	return out
}

func (a *Agent) cancelled() Outcome {
	return a.finish(false, ReasonCancelled, "Stopped.")
}

func (a *Agent) closeOpenCalls(note string) {
	answered := map[string]bool{}
	for _, m := range slices.Backward(a.history) {
		if m.Role == llm.RoleTool {
			answered[m.ToolCallID] = true
			continue
		}

		// First message that isn't a result: the calls (if any) are here.
		for _, call := range m.ToolCalls {
			if !answered[call.ID] {
				a.history = append(a.history, llm.Message{Role: llm.RoleTool, Content: note, ToolCallID: call.ID})
			}
		}
		return
	}
}

func saveTrajectory(path string, t trajectory) error {
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
