# Plan: add MCP to mini

Goal: `mini` starts MCP servers listed in a config file, and their tools show up next to `bash`. The model calls them like any other tool, and confirm mode still asks before each call.

You build the MCP client yourself, without an SDK. The protocol is small, and writing it by hand is the point. Once it works, you can compare with the official SDK (phase 8).

---

## 1. What MCP is, in one page

- **MCP is JSON-RPC 2.0** (JSON messages with an `id`, a `method` and `params`) carried over a **transport**. Start with **stdio**: `mini` starts the server as a child process, writes to its stdin and reads from its stdout. Each message is one JSON object on one line.
- **Three kinds of message:**
  - **request:** `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`. Expects a reply.
  - **response:** `{"jsonrpc":"2.0","id":1,"result":{...}}` or `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"..."}}`.
  - **notification:** has no `id` and gets no reply: `{"jsonrpc":"2.0","method":"notifications/initialized"}`.
- **Order of messages:**
  1. client → `initialize` (protocolVersion, capabilities, clientInfo)
  2. server → result (protocolVersion, capabilities, serverInfo)
  3. client → `notifications/initialized`
  4. client → `tools/list`, which returns `tools: [{name, description, inputSchema, annotations}]`, plus `nextCursor` when there are more pages
  5. client → `tools/call` with `{name, arguments}`, which returns `{content: [{type:"text", text:"..."}], isError}`
- **Two kinds of error:**
  - A JSON-RPC `error` means the protocol broke: unknown method, bad params.
  - `isError: true` in a result means the tool ran and failed. Send that text back to the model so it can try something else.
- **The server can send requests to the client too** (`ping`, `roots/list`, `sampling/createMessage`). Reply `{}` to `ping`. Reply error `-32601` (method not found) to anything else you don't support.

**Spec:** https://modelcontextprotocol.io/specification. Read "Overview", "Lifecycle", "Transports", and "Server features → Tools". For `protocolVersion`, send the latest version listed there. The server replies with the version it will use.

---

## 2. How it fits your code

You don't need to change the agent loop. Today `llm.Tool` is:

```
Name() Description() IsReadOnly() Schema() Call(ctx, input)
```

An MCP tool is just another `llm.Tool`. Its `Call` sends `tools/call` to the server and returns the text. So:

```
main.go
  ├─ load mcp config
  ├─ for each server: start it → initialize → tools/list
  ├─ wrap each tool in an adapter that implements llm.Tool
  └─ a.Tools = [bash, ...mcp tools]
```

Suggested package `internal/mcp/`:

| File | Job |
|---|---|
| `jsonrpc.go` | Request, response, notification and error types |
| `transport.go` | Start the process, write lines, a goroutine that reads lines, match each reply to its request by `id` |
| `client.go` | `Initialize`, `ListTools`, `CallTool`, `Close` |
| `tool.go` | Adapter: the MCP tool implements `llm.Tool` |
| `config.go` | Load the config file |

---

## 3. Phases

### Phase 0: try a server by hand (about 1 hour, no code)

- Install Node, then run the official test server: `npx -y @modelcontextprotocol/server-everything`
- Paste the `initialize` request, then `notifications/initialized`, then `tools/list` into its stdin as single lines. Read the replies.
- Optional: the MCP Inspector (`npx @modelcontextprotocol/inspector`) shows the same thing in a web UI.

**Done when:** you've called one tool by typing the JSON yourself.

### Phase 1: transport and JSON-RPC

- Start the server with `exec.Command`, and get pipes for stdin and stdout. Send stderr to a log file, because servers write their debug output there.
- A **reader goroutine** scans stdout line by line and decodes each line. It sorts each message:
  - It has an `id` and a `result` or `error`: it's a response. Send it to whoever is waiting for that id.
  - It has a `method` and an `id`: the server is sending a request. Reply as in section 1.
  - It has a `method` and no `id`: it's a notification. Log it, or handle `tools/list_changed` (phase 7).
- Use a **map from id to a waiting channel**, protected by a mutex. `request()` takes the next id, saves a channel, writes the line, then waits for the channel, `ctx.Done()`, or the process exiting.
- Lock writes too. Two goroutines writing at the same time can mix their lines together.

**Done when:** a test sends a request and gets back the matching reply, even when replies arrive in a different order.

### Phase 2: the opening handshake

- `Initialize(ctx)`: send `initialize`, check the reply, then send the `notifications/initialized` notification.
- Save `serverInfo.name` and `version` for display.

**Done when:** `mini` prints `connected: everything v...` at startup.

### Phase 3: list the tools

- `ListTools(ctx)`: call `tools/list`, and keep calling with `cursor` while the reply has a `nextCursor`.
- Keep `inputSchema` as `json.RawMessage` and pass it through as is.

**Done when:** you can print each server's tool names and descriptions.

### Phase 4: the adapter, wired into the agent

- The `mcpTool` struct holds the client, the original name, and the description, schema and annotations.
- `Name()`: prefix with the server name, for example `everything__echo`. That avoids two servers' tools clashing. Tool names must match `^[a-zA-Z0-9_-]{1,64}$` for OpenAI-style APIs, so clean up anything else.
- `Call()` must send the **original** name to the server, not the prefixed one.
- `IsReadOnly()`: return `false`. Store `annotations.readOnlyHint` in a separate field and only display it. It comes from an untrusted server, and the file tools step will auto-approve tools that say they're read-only, so **every MCP call keeps asking**.
- In `main.go`, add the MCP tools to `a.Tools`.

**Done when:** you ask `mini` "use the echo tool to say hi", it asks for confirmation, then runs it.

### Phase 5: turn results into text

- Join every `content` item with `type: "text"`.
- For `image`, `audio` or `resource` items, add a short placeholder such as `[image: image/png, 12 KB]`.
- If `isError` is true, return the text as an error, so the model sees `error: ...`.
- Cut very long output down, the same way `bash.go` does, so it can't fill the context window.
- Add a timeout to each call, for example 60 seconds.

**Done when:** you try the `everything` server's tools that return text, an image and an error, and the model gets something useful from each.

### Phase 6: config file and more than one server

- Config file `~/.config/mini/mcp.json`, in the same shape Claude Desktop and Claude Code use:

  ```json
  {
    "mcpServers": {
      "fs": { "command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "."] },
      "everything": { "command": "npx", "args": ["-y", "@modelcontextprotocol/server-everything"] }
    }
  }
  ```

- Optional fields: `env`, and `tools` (a list of allowed tool names). Small local models get confused by too many tools, so an allow list helps.
- If one server fails to start, show a warning and continue without it. `mini` must still run.
- New slash command `/mcp`: list servers, their status, and their tools.
- On quit: close stdin, wait briefly, then kill the process.

**Done when:** two servers run side by side, and a broken entry in the config doesn't stop `mini` from starting.

### Phase 7: hardening

- **Server crash:** the reader sees end-of-file. Fail every waiting request, and make that server's later calls return `error: server fs exited`.
- **Ctrl-C during a call:** send `notifications/cancelled` with the request id, and stop waiting.
- **`notifications/tools/list_changed`:** fetch the tool list again before the next turn.
- **Schema problems:** some servers include `$schema` or other fields that Ollama or Qwen choke on. Strip them if the model returns errors.

### Phase 8 (optional): go further

- **Write an MCP server in Go** that serves your `bash` tool. Then `mini`, or Claude Code, can use it. You learn the other side of the protocol.
- **Streamable HTTP transport:** remote servers use HTTP POST, with Server-Sent Events for streaming replies. The same client code works over a second transport.
- **Compare with the official SDK**, https://github.com/modelcontextprotocol/go-sdk. Put your client next to theirs and see what they handle that you didn't.

---

## 4. Testing without Node

- Write a **fake server** inside your test file. A common Go trick is a test helper process: the test runs its own binary with an environment variable set, and that copy acts as the server.
- The fake replies to `initialize`, `tools/list` and `tools/call` with fixed JSON. Make it able to reply out of order, crash in the middle of a call, and send a `ping`.

---

## 5. Pitfalls

- The server's **stdout carries only protocol messages**. Never parse its stderr as JSON-RPC.
- **Replies can arrive in any order.** Always match them by `id`.
- **Send notifications without an `id` field at all.** `"id": null` is not the same thing.
- **Tool descriptions from servers are untrusted text** that goes into your model's context. That's one reason confirm mode stays on for MCP tools.
- **Too many tools make small models worse.** Start with one server.

---

## 6. Blog angle

"MCP from scratch in Go: it's just JSON-RPC over a pipe." Show the raw lines from phase 0, the request-matching map from phase 1, and the adapter that makes an MCP tool look like any other tool.
