package main

import (
	"clicky/internal/agent"
	"clicky/internal/llm"
	"clicky/internal/tools"
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
)

func main() {

	task := strings.Join(os.Args[1:], " ")
	if task == "" {
		fmt.Fprintln(os.Stderr, `usage: go run ./cmd/mini "<task>"`)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// MODEL env var picks the model; defaults to one installed locally.
	modelName := os.Getenv("MODEL")
	if modelName == "" {
		modelName = "qwen4:35b-a3b-nvfp4"
	}
	model := llm.NewQwen("http://localhost:11434/v1", "ollama", modelName)

	// The whole run is saved here after every step. Outside the working
	// directory, so the agent doesn't find it with ls or grep.
	trajectory := filepath.Join(os.TempDir(), "mini-trajectory.json")

	a := agent.Agent{
		Model:      model,
		Tools:      []llm.Tool{tools.Bash{}},
		MaxSteps:   100,
		Trajectory: trajectory,
		OnStep: func(s agent.Snapshot) {
			if s.Finished {
				return
			}
			fmt.Fprintf(os.Stderr, "step %d: %s  %s (%dms)\n", s.Step, s.Action, s.Note, s.Millis)
		},
	}

	out := a.RunV2(ctx, task)
	fmt.Fprintf(os.Stderr, "trajectory: %s\n", trajectory)
	if !out.OK {
		fmt.Fprintf(os.Stderr, "failed (%s) after %d steps: %s\n", out.Reason, out.Steps, out.Message)
		os.Exit(1)
	}
	fmt.Println(out.Message)
}
