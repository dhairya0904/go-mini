package mcptools

import (
	"clicky/internal/llm"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
)

const (
	playwrightPackage      = "@playwright/mcp@0.0.88"
	playwrightStartTimeout = 60 * time.Second
)

func initPlayWrightMcp(ctx context.Context) ([]llm.Tool, func() error, error) {
	c, err := client.NewStdioMCPClient("npx", nil, playwrightPackage, "--headless")
	if err != nil {
		return nil, nil, fmt.Errorf("start playwright mcp: %w", err)
	}

	if stderr, ok := client.GetStderr(c); ok {
		go io.Copy(io.Discard, stderr)
	}

	ctx, cancel := context.WithTimeout(ctx, playwrightStartTimeout)
	defer cancel()

	// No retry loop: the pipe exists from the start, so the request waits
	// in it until the server is ready to read.
	if err := handshake(ctx, c); err != nil {
		return nil, nil, errors.Join(fmt.Errorf("playwright mcp: %w", err), c.Close())
	}

	tools, err := loadTools(ctx, c, hintReadOnly)
	if err != nil {
		return nil, nil, errors.Join(err, c.Close())
	}

	return tools, c.Close, nil
}

// hintReadOnly trusts the server's annotation. Playwright MCP sets it.
func hintReadOnly(t mcp.Tool) bool {
	h := t.Annotations.ReadOnlyHint
	return h != nil && *h
}
