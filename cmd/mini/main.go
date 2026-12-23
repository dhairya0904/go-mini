package main

import (
	"clicky/internal/agent"
	"clicky/internal/llm"
	mcptools "clicky/internal/mcp-tools"
	"clicky/internal/tools"
	"clicky/internal/ui"
	"clicky/internal/ui/render"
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

	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, ui.Red("error:"), err)
		os.Exit(1)
	}
	// On error GetMCPTools has already stopped whatever it started.
	mcpTools, mcpStop, err := mcptools.GetMCPTools(context.Background(), dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, ui.Red("error:"), err)
		os.Exit(1)
	}

	a := agent.Agent{
		Model:      model,
		Tools:      append([]llm.Tool{tools.Bash{}}, mcpTools...),
		MaxSteps:   100,
		Trajectory: trajectory,
		Renderer:   render.NewRenderer(),
	}

	//----------session-----------------/
	session := agent.NewSession(&a)
	err = session.Start(context.Background())

	if stopErr := mcpStop(); stopErr != nil {
		fmt.Fprintln(os.Stderr, ui.Red("mcp stop:"), stopErr)
	}

	fmt.Fprintln(os.Stderr, ui.Dim("trajectory: "+trajectory))
	if err != nil {
		fmt.Fprintln(os.Stderr, ui.Red("error:"), err)
		os.Exit(1)
	}
}
