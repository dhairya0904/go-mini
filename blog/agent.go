package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"

	"clicky/internal/llm"
)

const maxSteps = 50

type Agent struct {
	Model llm.Model
	Tools []llm.Tool
}

type Outcome struct {
	OK      bool
	Message string
	Steps   int
}

// Run is the agent loop: ask the model, run the tools it picks, feed the
// results back, repeat until it calls finish or give_up.
func (a *Agent) Run(ctx context.Context, task string) Outcome {
	tools := append(slices.Clone(a.Tools), finishTool{}, giveUpTool{})
	system := systemPrompt()
	history := []llm.Message{{Role: llm.RoleUser, Content: task}}

	for step := 1; step <= maxSteps; step++ {
		fmt.Printf("\n--- step %d ---\n", step)

		// 1. Ask the model what to do next.
		resp, err := a.Model.Chat(ctx, llm.Request{System: system, Messages: history, Tools: tools})
		if err != nil {
			return Outcome{false, "The model call failed: " + err.Error(), step}
		}
		reply := resp.Message
		fmt.Println("thought:", reply.Content)
		history = append(history, reply)

		// 2. Run every tool it picked and add the results to the history.
		for _, call := range reply.ToolCalls {
			switch call.Name {
			case "finish":
				return Outcome{true, stringArg(call.Input, "answer"), step}
			case "give_up":
				return Outcome{false, stringArg(call.Input, "reason"), step}
			}

			fmt.Printf("running %s(%s)\n", call.Name, call.Input)
			result := runTool(ctx, tools, call)
			fmt.Println(result.Content)
			history = append(history, result)
		}
	}

	return Outcome{false, fmt.Sprintf("Stopped after %d steps.", maxSteps), maxSteps}
}

// ---------- control tools ----------
// The model calls these to end the run. Their Call never runs: the loop
// reads the input itself.

type finishTool struct{}

func (finishTool) Name() string { return "finish" }
func (finishTool) Description() string {
	return "Call this when the task is complete. Put the final answer in `answer`."
}
func (finishTool) IsReadOnly() bool { return true }
func (finishTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"answer":{"type":"string"}},"required":["answer"]}`)
}
func (finishTool) Call(context.Context, json.RawMessage) (string, error) { return "ok", nil }

type giveUpTool struct{}

func (giveUpTool) Name() string { return "give_up" }
func (giveUpTool) Description() string {
	return "Call this when the task cannot be done. Explain why in `reason`."
}
func (giveUpTool) IsReadOnly() bool { return true }
func (giveUpTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"reason":{"type":"string"}},"required":["reason"]}`)
}
func (giveUpTool) Call(context.Context, json.RawMessage) (string, error) { return "ok", nil }

// runTool finds the tool the model asked for and runs it. Errors go back to
// the model as text, so it can fix its mistake on the next step.
func runTool(ctx context.Context, tools []llm.Tool, call llm.ToolCall) llm.Message {
	output := "error: unknown tool " + call.Name
	for _, t := range tools {
		if t.Name() == call.Name {
			out, err := t.Call(ctx, call.Input)
			if err != nil {
				out = "error: " + err.Error()
			}
			output = out
		}
	}
	return llm.Message{Role: llm.RoleTool, Content: output, ToolCallID: call.ID}
}

func stringArg(input json.RawMessage, key string) string {
	var m map[string]any
	json.Unmarshal(input, &m)
	s, _ := m[key].(string)
	return s
}

// ---------- system prompt ----------

func systemPrompt() string {
	var b strings.Builder

	b.WriteString("You are a helpful assistant that can interact with a computer through a bash tool.\n\n")

	b.WriteString("## Recommended workflow\n")
	b.WriteString("1. Look around first: find and read the relevant files.\n")
	b.WriteString("2. Make the change.\n")
	b.WriteString("3. Check it worked: run it, read the result, fix what's wrong.\n")
	b.WriteString("4. When the task is done, call `finish` with the answer for the user.\n")
	b.WriteString("   If it can't be done, call `give_up` and explain why.\n\n")

	b.WriteString("## Every reply\n")
	b.WriteString("Start with one or two short sentences: what you are about to do and why. Then make your tool call(s).\n")
	b.WriteString("Every reply must call at least one tool.\n\n")

	b.WriteString("## Command rules\n")
	b.WriteString("- Each command runs in a new subshell: `cd` and exported variables do not carry over.\n")
	b.WriteString("  Chain them instead: `cd dir && make`.\n")
	b.WriteString("- Commands time out after 30 seconds. Don't start servers or interactive programs (vim, less, python REPL).\n")
	b.WriteString("- Put several commands in ONE bash call with `&&` to save steps.\n")

	wd, _ := os.Getwd()
	fmt.Fprintf(&b, "\n<system_information>\n%s %s\nworking directory: %s\n</system_information>\n", runtime.GOOS, runtime.GOARCH, wd)

	return b.String()
}
