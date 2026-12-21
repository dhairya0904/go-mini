package mcptools

import (
	"clicky/internal/llm"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-filesystem-server/filesystemserver"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
)

type FSTool struct {
	client      *client.Client
	name        string
	description string
	schema      json.RawMessage
	readOnly    bool
}

var _ llm.Tool = FSTool{}

// readOnlyTools lists the filesystem server's tools that never change files.
// mcp-filesystem-server sets no annotations, so the name is the only signal.
var readOnlyTools = map[string]bool{
	"read_file":                true,
	"read_multiple_files":      true,
	"list_directory":           true,
	"tree":                     true,
	"search_files":             true,
	"search_within_files":      true,
	"get_file_info":            true,
	"list_allowed_directories": true,
}

func (t FSTool) Name() string            { return t.name }
func (t FSTool) Description() string     { return t.description }
func (t FSTool) IsReadOnly() bool        { return t.readOnly }
func (t FSTool) Schema() json.RawMessage { return t.schema }

func (t FSTool) Call(ctx context.Context, input json.RawMessage) (string, error) {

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

func NewFS(ctx context.Context, dirs []string) ([]llm.Tool, error) {

	s, err := filesystemserver.NewFilesystemServer(dirs)
	if err != nil {
		return []llm.Tool{}, err
	}

	c, err := client.NewInProcessClient(s)
	if err != nil {
		return []llm.Tool{}, err
	}

	if err := c.Start(ctx); err != nil {
		return []llm.Tool{}, err
	}

	// Handshake: agree on protocol version and exchange names and
	// capabilities. The client refuses every other request until this runs.
	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{Name: "mini", Version: "0.1.0"}
	if _, err := c.Initialize(ctx, initReq); err != nil {
		c.Close()
		return []llm.Tool{}, fmt.Errorf("mcp initialize: %w", err)
	}

	listToolResult, err := c.ListTools(ctx, mcp.ListToolsRequest{PaginatedRequest: mcp.PaginatedRequest{
		Params: mcp.PaginatedParams{
			Cursor: "",
		},
	}})
	if err != nil {
		return []llm.Tool{}, err
	}
	cursor := listToolResult.NextCursor
	resultTools := []llm.Tool{}

	for {

		for _, tool := range listToolResult.Tools {
			t, err := newFSTool(c, tool, isReadOnly(tool))
			if err != nil {
				return []llm.Tool{}, err
			}

			resultTools = append(resultTools, t)
		}

		// No next cursor means this was the last page.
		if cursor == "" {
			break
		}

		listToolResult, err = c.ListTools(ctx, mcp.ListToolsRequest{PaginatedRequest: mcp.PaginatedRequest{
			Params: mcp.PaginatedParams{
				Cursor: cursor,
			},
		}})
		if err != nil {
			return []llm.Tool{}, err
		}
		cursor = listToolResult.NextCursor
	}

	return resultTools, nil
}

func isReadOnly(t mcp.Tool) bool {
	if h := t.Annotations.ReadOnlyHint; h != nil && *h {
		return true
	}
	return readOnlyTools[t.Name]
}

func toolSchema(t mcp.Tool) (json.RawMessage, error) {
	if len(t.RawInputSchema) > 0 {
		return t.RawInputSchema, nil
	}

	return json.Marshal(t.InputSchema)
}

func newFSTool(c *client.Client, t mcp.Tool, readOnly bool) (FSTool, error) {
	schema, err := toolSchema(t)
	if err != nil {
		return FSTool{}, err
	}
	return FSTool{
		client:      c,
		name:        t.Name,
		description: t.Description,
		schema:      schema,
		readOnly:    readOnly,
	}, nil
}
