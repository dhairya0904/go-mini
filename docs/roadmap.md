# mini roadmap

Do these in order. Each one builds on the one before.

| # | Step | Plan | What it gives mini |
|---|------|------|--------------------|
| 1 | MCP client | [mcp-plan.md](mcp-plan.md) | Tools from any MCP server |
| 2 | File tools | [file-tools-plan.md](file-tools-plan.md) | Reliable reads and edits; read-only tools run without asking |
| 3 | Context compaction | [compaction-plan.md](compaction-plan.md) | Long sessions that don't overflow the context window |
| 4 | Evals | [evals-plan.md](evals-plan.md) | A pass rate, so you know whether a change helped |
| 5 | Subagents | [subagents-plan.md](subagents-plan.md) | Searches and side jobs run in their own context |

**Small fixes, any time:**

| Fix | Plan | What it gives mini |
|---|---|---|
| Show the model's text live | [streaming-text-plan.md](streaming-text-plan.md) | Text appears as it's generated instead of after a long spinner |
| Browser tools | [browser-plan.md](browser-plan.md) | Open pages, click, type, via Playwright MCP |

After that: llama2.c in Go, and the other projects in [next-projects.md](next-projects.md).
