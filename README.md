# go-mini

A tiny coding agent in Go, in the style of [mini-swe-agent](https://github.com/SWE-agent/mini-swe-agent).
It has one tool, `bash`. The model works by running shell commands until it calls `finish` (done) or `give_up` (can't be done).

## How it works

```
task ──▶ model ──▶ tool calls ──▶ run bash ──▶ results back into the chat ──┐
           ▲                                                                │
           └────────────────────────────────────────────────────────────────┘
                     repeat until the model calls finish or give_up
```

Each step:

1. Send the chat history to the model.
2. If it called `finish` or `give_up`, stop.
3. Otherwise run each `bash` call and add the output to the history.

Bad replies (no tool call, or cut off for length) get a short message telling the model what went wrong, and the run stops after 3 in a row.

## Layout

```
cmd/mini/main.go           entry point
internal/agent/loop.go     the agent loop and system prompt
internal/agent/control.go  the finish and give_up tools
internal/agent/types.go    Agent, Outcome, Snapshot
internal/llm/              model interface + OpenAI-compatible streaming client
internal/tools/bash.go     the bash tool (30s timeout, long output cut to head + tail)
```

## Run

Needs Go 1.26+ and [Ollama](https://ollama.com) running locally.

```sh
go run ./cmd/mini "how many .go files are in this repo?"
```

Pick a different model with `MODEL`:

```sh
MODEL=<ollama-model> go run ./cmd/mini "<task>"
```

Each run is saved as JSON to `$TMPDIR/mini-trajectory.json` after every step.
