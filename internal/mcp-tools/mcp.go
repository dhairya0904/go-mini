package mcptools

import (
	"clicky/internal/llm"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
)

type MCPTool struct {
	client      *client.Client
	name        string
	description string
	schema      json.RawMessage
	readOnly    bool
}

var _ llm.Tool = MCPTool{}

// GetMCPTools starts every MCP server and returns their tools plus one stop
// function that shuts them all down.
//
// Contract: on error nothing is left running, and stop is nil. Servers that
// already started are stopped here, so the caller has nothing to clean up.
func GetMCPTools(ctx context.Context, dir string) ([]llm.Tool, func() error, error) {
	var tools []llm.Tool
	var stops []func() error

	// stopAll stops servers in reverse start order and reports every failure.
	stopAll := func() error {
		var errs []error
		for _, stop := range slices.Backward(stops) {
			errs = append(errs, stop())
		}
		return errors.Join(errs...)
	}

	// file system tools
	fsTools, fsStop, err := newFS(ctx, []string{dir})
	if err != nil {
		return nil, nil, err
	}
	stops = append(stops, fsStop)
	tools = append(tools, fsTools...)

	// playwright mcp
	playwrightTools, playwrightStop, err := initPlayWrightMcp(ctx)
	if err != nil {
		return nil, nil, errors.Join(err, stopAll())
	}
	stops = append(stops, playwrightStop)
	tools = append(tools, playwrightTools...)

	return tools, stopAll, nil
}

func (t MCPTool) Name() string            { return t.name }
func (t MCPTool) Description() string     { return t.description }
func (t MCPTool) IsReadOnly() bool        { return t.readOnly }
func (t MCPTool) Schema() json.RawMessage { return t.schema }

func (t MCPTool) Call(ctx context.Context, input json.RawMessage) (string, error) {

	var args any
	if len(input) > 0 {
		args = input
	}

	request := mcp.CallToolRequest{Params: mcp.CallToolParams{
		Name:      t.name,
		Arguments: args,
	}}
	result, err := t.client.CallTool(ctx, request)
	if err != nil {
		return "", fmt.Errorf("mcp %s: %w", t.name, err)
	}

	// A result holds content parts (text, image, ...). Keep the text ones.
	var parts []string
	for _, c := range result.Content {
		if text, ok := c.(mcp.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}
	out := strings.Join(parts, "\n")

	// IsError means the tool ran but failed (bad path, denied dir, ...).
	// Return it as an error so the model sees it as a failed call.
	if result.IsError {
		return "", errors.New(out)
	}
	return out, nil
}

// handshake agrees on protocol version and exchanges names and
// capabilities. The client refuses every other request until this runs.
func handshake(ctx context.Context, c *client.Client) error {
	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{Name: "mini", Version: "0.1.0"}
	if _, err := c.Initialize(ctx, initReq); err != nil {
		return fmt.Errorf("mcp initialize: %w", err)
	}

	return nil
}

// loadTools lists every tool the server offers, page by page, and wraps
// each one as an llm.Tool. readOnly decides which tools skip approval.
func loadTools(ctx context.Context, c *client.Client, readOnly func(mcp.Tool) bool) ([]llm.Tool, error) {
	var tools []llm.Tool
	cursor := mcp.Cursor("")
	for {
		req := mcp.ListToolsRequest{}
		req.Params.Cursor = cursor
		res, err := c.ListTools(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("mcp list tools: %w", err)
		}

		for _, tool := range res.Tools {
			t, err := newMCPTool(c, tool, readOnly(tool))
			if err != nil {
				return nil, err
			}
			tools = append(tools, t)
		}

		// No next cursor means this was the last page.
		if res.NextCursor == "" {
			return tools, nil
		}
		cursor = res.NextCursor
	}
}

func toolSchema(t mcp.Tool) (json.RawMessage, error) {
	if len(t.RawInputSchema) > 0 {
		return t.RawInputSchema, nil
	}

	return json.Marshal(t.InputSchema)
}

func newMCPTool(c *client.Client, t mcp.Tool, readOnly bool) (MCPTool, error) {
	schema, err := toolSchema(t)
	if err != nil {
		return MCPTool{}, err
	}
	return MCPTool{
		client:      c,
		name:        t.Name,
		description: t.Description,
		schema:      schema,
		readOnly:    readOnly,
	}, nil
}
