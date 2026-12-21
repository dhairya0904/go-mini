# Plan: file tools for mini via an in-process MCP server

Goal: `mini` gets file tools (read, write, modify, list, search) from an MCP server that runs **inside the mini process** and can only touch the folder mini was started in. Server first, then the client, then wiring.

This replaces the hand-rolled client in `mcp-plan.md` for now. You can still do that one later and compare.

---

## 1. Libraries

| Library | What you use from it |
|---|---|
| `github.com/mark3labs/mcp-filesystem-server` (v0.11.1) | Package `filesystemserver`: `NewFilesystemServer(allowedDirs []string) (*server.MCPServer, error)` |
| `github.com/mark3labs/mcp-go` (v0.32.0, pulled in by the one above) | `client.NewInProcessClient`, and the `mcp` types: requests, `Tool`, `CallToolResult`, content |

```
go get github.com/mark3labs/mcp-filesystem-server@latest
```

Don't also add the official `modelcontextprotocol/go-sdk`. Its types don't work with mcp-go, so stick to one library.

---

## 2. Phases

### Phase 1: the server

- New package `internal/mcp/`, file `fs.go`.
- One function, for example `NewFSServer(root string)`, that:
  1. Makes `root` absolute (`filepath.Abs`).
  2. Builds the allowed list. **Gotcha:** the server checks each path twice, once as given and once with symlinks resolved, and both must be inside an allowed folder. On macOS `/var/...` is really `/private/var/...`, so pass **both** `root` and `filepath.EvalSymlinks(root)` when they differ. Otherwise every path is "access denied". A repo reached through a symlink has the same problem.
  3. Calls `filesystemserver.NewFilesystemServer(allowed)`.

**Done when:** a test creates the server on `t.TempDir()` without an error.

### Phase 2: the client, connected in-process

- `client.NewInProcessClient(srv)` → `c.Start(ctx)` → `c.Initialize(ctx, req)`.
- `req` is an `mcp.InitializeRequest`. Set `Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION` and `Params.ClientInfo = mcp.Implementation{Name: "mini", Version: "0.1"}`.
- If `Initialize` fails, call `c.Close()` before returning the error.
- Wrap all this in something like `ConnectFS(ctx, root) (*client.Client, error)`.

**Done when:** a test connects, then calls `c.ListTools(ctx, mcp.ListToolsRequest{})` and prints the tool names.

### Phase 3: pick the tools

The server has 14 tools: `read_file`, `read_multiple_files`, `write_file`, `modify_file`, `copy_file`, `move_file`, `delete_file`, `create_directory`, `list_directory`, `tree`, `search_files`, `search_within_files`, `get_file_info`, `list_allowed_directories`.

- Keep an allow list. Leave out at least `delete_file`. `move_file` and `copy_file` are your call.
- Small models do worse with many tools, so start small: `read_file`, `write_file`, `modify_file`, `list_directory`.
- `ListTools` returns `NextCursor`. Loop while it isn't empty and set `req.Params.Cursor`. This server returns everything in one page, but the loop is correct for any server.

### Phase 4: the adapter (MCP tool → `llm.Tool`)

A struct holding the `*client.Client` and the `mcp.Tool`. It implements `internal/llm/tool.go`:

- `Name()`, `Description()`: from the `mcp.Tool`. No server prefix is needed while you have only one server.
- `Schema()`: an `mcp.Tool` has `InputSchema` (a struct) **or** `RawInputSchema` (bytes). Use the raw one if it's set, otherwise `json.Marshal(InputSchema)`.
- `IsReadOnly()`: return `false`. The server's `Annotations.ReadOnlyHint` is untrusted, so keep it only for display. Confirm mode keeps asking.
- `Call(ctx, input)`:
  1. Unmarshal `input` into `map[string]any`.
  2. Add a timeout (for example 60s).
  3. Build an `mcp.CallToolRequest` with `Params.Name` and `Params.Arguments`, then call `c.CallTool`.
  4. A Go error means the protocol failed: return it.
  5. `res.IsError == true` means the tool ran and failed (for example "access denied"). Return the text **as an error** so the model sees `error: ...`.

### Phase 5: result → text

- `res.Content` is a slice of the `mcp.Content` interface. Type-switch on it:
  - `mcp.TextContent`: take `.Text`. It arrives as a **value**, not a pointer; handle `*mcp.TextContent` too to be safe.
  - `mcp.ImageContent` and `mcp.AudioContent`: put a placeholder like `[image: image/png, 12 KB]`.
  - `mcp.EmbeddedResource`: `[embedded resource]`.
- Join the parts with newlines.
- Cut long output to the first and last 5,000 characters, like `bash.go`. Note: this server's `read_file` returns the **whole file**, with no paging and no line numbers.

### Phase 6: wire into mini

- In `cmd/mini/main.go`: `os.Getwd()` → `ConnectFS` → load tools → `append` to the `Tools` slice next to `tools.Bash{}`.
- If it fails, print a warning and continue with only `bash`.
- `defer c.Close()`. Note that `os.Exit` skips defers, which is fine here.
- Your package is named `mcp`, and so is mcp-go's. Import theirs as `mcp` inside your package; in `main.go` yours is `clicky/internal/mcp`. Or name your package `mcpfs` to avoid confusion.

**Done when:** "read README.md and summarize it" in `mini` asks for confirmation, then calls `read_file`.

### Phase 7: teach the model

- System prompt (`internal/agent/prompt.go`): use `read_file` and `modify_file` for files, and `bash` to run things. Remove the `sed -i` and heredoc tips.
- `describeCall`: show `read_file README.md` instead of raw JSON.

---

## 3. Test (`internal/mcp/fs_test.go`)

One test, on `t.TempDir()`. Since it's in-process, you don't need Node, a binary or a fake server.

1. Connect, then load tools. Check the count matches your allow list, `delete_file` is absent, and each `Schema()` is valid JSON.
2. `write_file`, then `read_file`: the content matches.
3. `read_file` on a file in the **parent** of the temp dir returns an error. That proves the limit works.

On macOS, step 2 fails with "access denied" if you skip the symlink gotcha in phase 1. That's a good way to see it happen.

---

## 4. Pitfalls

- **`bash` can still read anything.** The folder limit only applies to MCP tools.
- **Relative paths** are resolved from mini's working directory, which is the same as the root. If you ever change the root, tell the model to use absolute paths.
- **Protocol version:** mcp-go v0.32 says `2025-03-26`. That's fine in-process, because both sides are the same library.
- **The package was last released in June 2025.** If you hit a bug, read its `filesystemserver/handler.go`. It's short.
