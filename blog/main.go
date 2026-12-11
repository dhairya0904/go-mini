package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"clicky/internal/llm"
)

func main() {
	task := strings.Join(os.Args[1:], " ")
	if task == "" {
		fmt.Println(`usage: go run ./blog "<task>"`)
		os.Exit(2)
	}

	// Ctrl+C cancels the run.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// A local model served by Ollama.
	model := NewQwen("http://localhost:11434/v1", "ollama", "qwen4:35b-a3b-nvfp4")

	agent := Agent{
		Model: model,
		Tools: []llm.Tool{Bash{}},
	}

	out := agent.Run(ctx, task)
	fmt.Printf("\nOK: %v, steps: %d\n%s\n", out.OK, out.Steps, out.Message)
}
