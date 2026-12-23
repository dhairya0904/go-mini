package mcptools

import (
	"clicky/internal/llm"
	"context"
	"errors"

	"github.com/mark3labs/mcp-filesystem-server/filesystemserver"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
)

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

// newFS starts the filesystem server in-process. On error nothing is left
// open and stop is nil.
func newFS(ctx context.Context, dirs []string) ([]llm.Tool, func() error, error) {
	s, err := filesystemserver.NewFilesystemServer(dirs)
	if err != nil {
		return nil, nil, err
	}

	c, err := client.NewInProcessClient(s)
	if err != nil {
		return nil, nil, err
	}

	if err := c.Start(ctx); err != nil {
		return nil, nil, errors.Join(err, c.Close())
	}

	if err := handshake(ctx, c); err != nil {
		return nil, nil, errors.Join(err, c.Close())
	}

	tools, err := loadTools(ctx, c, isReadOnly)
	if err != nil {
		return nil, nil, errors.Join(err, c.Close())
	}

	return tools, c.Close, nil
}

func isReadOnly(t mcp.Tool) bool {
	if h := t.Annotations.ReadOnlyHint; h != nil && *h {
		return true
	}

	return readOnlyTools[t.Name]
}
