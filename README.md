# go-mini

A small coding assistant for your terminal. Tell it what you want done, and it gets the work done by running shell commands in the current folder. It asks before running anything, unless you tell it not to.

> **Note:** For now it only works with models served through the OpenAI-compatible API, and it connects to Ollama at `http://localhost:11434`. Other providers (Anthropic, Gemini, etc.) aren't supported yet.

## Requirements

- [Go](https://go.dev/dl/) 1.26 or newer
- [Ollama](https://ollama.com) running on your machine, with a model pulled:

```sh
ollama pull qwen4:35b-a3b-nvfp4
```

## Build

From the project folder:

```sh
go build -o mini ./cmd/mini
```

This creates a `mini` executable in the current folder. To run it from anywhere, move it onto your `PATH`:

```sh
sudo mv mini /usr/local/bin/
```

Or install it with Go (it goes to `$(go env GOPATH)/bin`, so make sure that folder is on your `PATH`):

```sh
go install ./cmd/mini
```

## Run

Go to the folder you want it to work in and start it:

```sh
cd ~/my-project
mini
```

Then type what you want at the `>` prompt, for example:

```
> how many .go files are in this project?
> add a .gitignore for a Go project
> why does `go test ./...` fail?
```

The assistant shows each command it wants to run and asks before running it:

- Press **Enter** to run it.
- Type `/y` to run it and stop asking for the rest of the session.
- Type anything else to say no. Your words are passed back as the reason, so it can try something different.

When it's done, it prints the answer. If it needs you to pick something, it asks a question with numbered options; just reply at the prompt. It remembers the conversation, so you can keep giving follow-up instructions.

### Commands

| Type     | What it does                                  |
| -------- | --------------------------------------------- |
| `/c`     | Ask before running commands (the default)     |
| `/y`     | Run commands without asking                   |
| `/r`     | Start a fresh conversation                    |
| Ctrl-C   | Stop what it's doing right now                |
| Ctrl-D   | Quit                                          |

### Using a different model

Set `MODEL` to any model you have in Ollama:

```sh
MODEL=llama3.1 mini
```

## Good to know

- Commands run in the folder you started `mini` from, with your user's permissions. Use `/y` only when you trust what you've asked for.
- Each command can run for up to 30 seconds, so the assistant won't start servers or interactive programs.
- A log of the latest session is saved to `$TMPDIR/mini-trajectory.json` and its path is printed when you quit. Look there if you want to see exactly what happened.
