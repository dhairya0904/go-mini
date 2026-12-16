package main

import (
	"clicky/internal/agent"
	"clicky/internal/llm"
	"clicky/internal/tools"
	"context"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	modelName := os.Getenv("MODEL")
	if modelName == "" {
		modelName = "qwen4:35b-a3b-nvfp4"
	}
	model := llm.NewQwen("http://localhost:11434/v1", "ollama", modelName)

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

	//----------session-----------------/
	session := agent.NewSession(&a)
	err := session.Start(context.Background())

	fmt.Fprintf(os.Stderr, "trajectory: %s\n", trajectory)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
