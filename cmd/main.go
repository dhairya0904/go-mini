package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"clicky/internal/agent"
	"clicky/internal/llm"
	"clicky/internal/tools"
)

func main() {
	task := strings.Join(os.Args[1:], " ")
	if task == "" {
		fmt.Fprintln(os.Stderr, `usage: go run ./cmd "<task>"`)
		os.Exit(2)
	}

	// Ctrl-C cancels the loop cleanly.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// MODEL env var picks the model; defaults to one installed locally.
	modelName := os.Getenv("MODEL")
	if modelName == "" {
		modelName = "qwen4:35b-a3b-nvfp4"
	}
	model := llm.NewQwen("http://localhost:11434/v1", "ollama", modelName)

	// Work in the current folder. The default signer also uses ".",
	// so tools, observer and signer all see the same folder.
	root, toolset, err := tools.New(".", tools.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, "tools:", err)
		os.Exit(1)
	}

	a := agent.Agent{
		Model:    model,
		Tools:    toolset,
		MaxSteps: 12,
		Observer: agent.FolderObserver{Root: root},
		OnStep: func(s agent.Snapshot) {
			if s.Finished {
				return
			}
			fmt.Fprintf(os.Stderr, "step %d: %s  %s (%dms)\n", s.Step, s.Action, s.Note, s.Millis)
		},
	}

	out := a.Run(ctx, task)

	fmt.Println(out.Message)
	if !out.OK {
		fmt.Fprintf(os.Stderr, "stopped: %s after %d actions\n", out.Reason, out.Steps)
		os.Exit(1)
	}
}
