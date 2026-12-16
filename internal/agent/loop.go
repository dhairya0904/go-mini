package agent

import (
	"bytes"
	"clicky/internal/llm"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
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
	system := getSystemPrompt()

	// history carries over from earlier turns (until Reset); the rest is per turn.
	history := append(a.history, llm.Message{Role: llm.RoleUser, Content: task})
	var (
		step       int
		lastMillis int64
		badReplies int
		saveFailed bool
	)

	// ---------- helpers ----------

	report := func(s Snapshot) {
		if a.OnStep != nil {
			a.OnStep(s)
		}
	}

	// save writes the run so far to a.Trajectory (mini-swe-agent's save()).
	// A failed save never stops the run; it is reported once.
	save := func(out *Outcome) {
		if a.Trajectory == "" {
			return
		}
		if err := saveTrajectory(a.Trajectory, trajectory{
			Task:     task,
			Model:    a.Model.Name(),
			System:   system,
			Steps:    step,
			Outcome:  out,
			Messages: history,
		}); err != nil && !saveFailed {
			saveFailed = true
			report(Snapshot{Step: step, Task: task, Note: "couldn't save trajectory: " + err.Error()})
		}
	}

	// Single exit: every return builds the Outcome here, saves it and sends
	// the final snapshot, so the three always agree. It also keeps the
	// conversation for the next turn.
	finish := func(ok bool, reason Reason, message string) Outcome {
		a.history = history
		out := Outcome{OK: ok, Reason: reason, Message: message, Steps: step}
		save(&out)
		report(Snapshot{Step: step, Task: task, Note: message, Finished: true, Millis: lastMillis})
		return out
	}
	cancelled := func() Outcome {
		history = append(history, llm.Message{Role: llm.RoleUser, Content: "Cancelled by user. All commands were rejected and not executed."})
		return finish(false, ReasonCancelled, "Stopped.")
	}

	// ---------- loop ----------

	// maxSteps + 1: the extra pass lets the model see the last result and
	// still call finish.
	for range maxSteps + 1 {
		save(nil) // everything up to the previous step
		step++

		if ctx.Err() != nil {
			return cancelled()
		}

		// ---------- ask the model ----------

		report(Snapshot{Step: step, Task: task, Note: "thinking", Millis: lastMillis})

		start := time.Now()
		resp, err := a.Model.Chat(ctx, llm.Request{
			System:     system,
			Messages:   history,
			Tools:      tools,
			DecideOnly: true,
		})
		lastMillis = time.Since(start).Milliseconds()

		if err != nil {
			if ctx.Err() != nil {
				return cancelled()
			}
			return finish(false, ReasonModelError, "The model call failed: "+err.Error())
		}
		if resp.StopReason == "content_filter" {
			return finish(false, ReasonFiltered, "The model's reply was blocked by a content filter.")
		}

		reply := resp.Message
		reply.Role = llm.RoleAssistant
		truncated := resp.StopReason == "length"

		if thought := strings.TrimSpace(reply.Content); thought != "" {
			report(Snapshot{Step: step, Task: task, Note: "thought: " + thought, Millis: lastMillis})
		}

		// ---------- bad reply: cut off, or no tool call ----------
		// Like mini-swe-agent's format errors: tell the model what went
		// wrong and let it try again, but stop after maxBadReplies in a row.

		if truncated || len(reply.ToolCalls) == 0 {
			badReplies++

			var nudge string
			if truncated {
				// A cut-off tool call may have half its arguments: keep only
				// the text, never run it.
				reply.ToolCalls = nil
				if reply.Content == "" {
					reply.Content = "(reply cut off)"
				}
				nudge = "Your reply was cut off because it was too long. Be more concise: " +
					"a short reasoning line, then the tool call. Write long files in smaller pieces."
			} else {
				nudge = "Your reply had no tool call. Every reply must call a tool: bash to work, " +
					"finish when the task is done, give_up if it can't be done."
			}
			history = append(history, reply, llm.Message{Role: llm.RoleUser, Content: nudge})

			if badReplies >= maxBadReplies {
				if truncated {
					return finish(false, ReasonTruncated, fmt.Sprintf("The model's reply was cut off %d times in a row.", badReplies))
				}
				return finish(false, ReasonNoAction, fmt.Sprintf("The model replied %d times in a row without calling a tool.", badReplies))
			}
			continue
		}
		badReplies = 0

		// The model's turn goes into history BEFORE the tool results, so
		// every result follows the call it answers.
		history = append(history, reply)

		// ---------- ask the user ----------
		// finish/give_up don't need asking, only real tools.

		var toAsk []llm.ToolCall
		for _, call := range reply.ToolCalls {
			if call.Name != finishToolName && call.Name != giveUpToolName {
				toAsk = append(toAsk, call)
			}
		}

		if a.Confirm != nil && len(toAsk) > 0 {
			decision := a.Confirm(ctx, toAsk)
			if ctx.Err() != nil || decision.Cancel {
				return cancelled()
			}
			if !decision.OK {
				// tell the model why, and let it try again
				for _, call := range reply.ToolCalls {
					history = append(history, llm.Message{Role: llm.RoleTool, Content: "Rejected by user: " + decision.Comment, ToolCallID: call.ID})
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
				history = append(history, llm.Message{Role: llm.RoleAssistant, Content: answer})
				return finish(true, ReasonNone, answer)

			case giveUpToolName:
				reason := stringArg(call.Input, "reason")
				if reason == "" {
					reason = "The model gave up without a reason."
				}
				history = append(history, llm.Message{Role: llm.RoleAssistant, Content: reason})
				return finish(false, ReasonGaveUp, reason)
			}

			if step > maxSteps {
				return finish(false, ReasonStepBudget, fmt.Sprintf("Stopped after %d steps without finishing.", maxSteps))
			}

			action := describeCall(call)
			report(Snapshot{Step: step, Task: task, Action: action, Note: "running " + action, Millis: lastMillis})

			// RunTool finds the tool, runs it, turns an error into
			// "error: ..." and sets ToolCallID. Unknown tool = an error the
			// model can fix, not the end of the run.
			result := llm.RunTool(ctx, tools, call)
			if ctx.Err() != nil {
				return cancelled()
			}

			history = append(history, result)
		}
	}

	// Safety net: the budget check above should have caught this.
	return finish(false, ReasonStepBudget, fmt.Sprintf("Stopped after %d steps without finishing.", maxSteps))
}

// saveTrajectory writes to a temp file and renames it, so a crash mid-write
// never leaves a half-written trajectory.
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

func getSystemPrompt() string {
	var b strings.Builder

	b.WriteString("You are a helpful assistant that can interact with a computer through a bash tool.\n\n")

	b.WriteString("## Recommended workflow\n")
	b.WriteString("1. Look around first: find and read the relevant files.\n")
	b.WriteString("2. Make the change.\n")
	b.WriteString("3. Check it worked: run it, read the result, fix what's wrong.\n")
	b.WriteString("4. When the task is done, call `finish` with the answer for the user.\n")
	b.WriteString("   If it can't be done, call `give_up` and explain why.\n\n")

	b.WriteString("## Asking the user\n")
	b.WriteString("If you are blocked on a choice only the user can make, stop and ask: call `finish` with your question\n")
	b.WriteString("as the answer, followed by numbered options, e.g.\n")
	b.WriteString("  Which files should I delete?\n  1. Only *.tmp\n  2. Everything in build/\n  3. Something else (tell me)\n")
	b.WriteString("The user's reply comes as the next message. Don't ask about anything you can find out yourself.\n\n")

	b.WriteString("## Every reply\n")
	b.WriteString("Start with one or two short sentences: what you are about to do and why. Then make your tool call(s).\n")
	b.WriteString("Every reply must call at least one tool.\n\n")

	b.WriteString("## Be efficient: few steps, a lot per step\n")
	b.WriteString("Every step is a slow round trip, so do as much as you can in each one.\n")
	b.WriteString("- Put several commands in ONE bash call. Chain them with `&&` (stop at the first failure)\n")
	b.WriteString("  or `;` (run all of them, even if one fails).\n")
	b.WriteString("- Label each part so you can tell the outputs apart:\n")
	b.WriteString("  echo \"=== go.mod ===\" && cat go.mod && echo \"=== tools ===\" && ls internal/tools\n")
	b.WriteString("- Read several files at once: `head -n 50 a.go b.go c.go`, not one file per step.\n")
	b.WriteString("- Search the whole tree at once: `grep -rn \"Foo\" --include='*.go' .`, not file by file.\n")
	b.WriteString("- Make several tool calls in the same reply when they don't depend on each other\n")
	b.WriteString("  (e.g. read three unrelated files). Only wait for a result when the next command needs it.\n")
	b.WriteString("- Batching makes output longer: keep it under the limit below with head, sed -n and grep -n.\n\n")

	b.WriteString("## Command rules\n")
	b.WriteString("- Commands already run in the working directory below. Use relative paths; don't `cd` unless you need another folder.\n")
	b.WriteString("- Each command runs in a new subshell: `cd` and exported variables do not carry over.\n")
	b.WriteString("  Chain them instead: `cd dir && make`.\n")
	b.WriteString("- Commands time out after 30 seconds. Don't start servers or interactive programs (vim, less, python REPL).\n")
	b.WriteString("- Output over 10,000 characters is cut to its first and last 5,000. Use grep, head, tail or sed -n to read less.\n\n")

	b.WriteString("## Useful commands\n")
	b.WriteString("- View lines 10-40 with numbers: `nl -ba file.go | sed -n '10,40p'`\n")
	b.WriteString("- Create a file:\n  cat <<'EOF' > file.txt\n  content\n  EOF\n")
	if runtime.GOOS == "darwin" {
		b.WriteString("- Edit in place (macOS needs the empty ''): `sed -i '' 's/old/new/g' file.txt`\n")
	} else {
		b.WriteString("- Edit in place: `sed -i 's/old/new/g' file.txt`\n")
	}

	wd, _ := os.Getwd() // the bash tool's default dir (Bash.Dir == "")
	fmt.Fprintf(&b, "\n<system_information>\n%s %s\nworking directory: %s\n</system_information>\n", runtime.GOOS, runtime.GOARCH, wd)

	return b.String()
}

// describeCall turns a tool call into one line, like bash({"command":"ls"}).
func describeCall(c llm.ToolCall) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, c.Input); err != nil {
		return fmt.Sprintf("%s(%s)", c.Name, c.Input)
	}
	return fmt.Sprintf("%s(%s)", c.Name, buf.String())
}
