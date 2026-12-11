# Report: `internal/tools/bash.go`

## 1. What it is

`bash.go` implements the **`bash` tool** — the single, general-purpose tool the
`mini` agent uses to interact with the machine. Every other tool in
`internal/tools` (`list_dir`, `read_file`, `grep`, `write_file`, `move`,
`delete`) is a narrow, path-checked, workspace-scoped helper; `bash` is the
opposite: it runs an arbitrary shell command and hands the raw output back to
the model.

It is the tool that backs `agent.RunV2` (the "mini-swe-agent style" loop in
`internal/agent/loop_v2.go`), wired up in `cmd/mini/main.go`:

```go
a := agent.Agent{
    Model:    model,
    Tools:    []llm.Tool{tools.Bash{}},
    MaxSteps: 100,
    ...
}
```

Note that `Bash{}` is **not** part of the tool list built by `tools.New(...)`
(see `tools.go`), and it is absent from the compile-time `llm.Tool` assertions
at the top of that file. The sandboxed file tools and the unsandboxed bash tool
are two separate agent modes, and the zero value of `Bash{}` is the intended
configuration.

## 2. Public surface

| Symbol | Kind | Purpose |
|---|---|---|
| `Bash` | struct | The tool. Fields: `Dir`, `Env`, `Timeout`. |
| `BashOutput` | struct | Raw result: `Output`, `ReturnCode`, `ExceptionInfo`. |
| `DefaultBashEnv` | `map[string]string` | Non-interactive environment defaults. |
| `(Bash).Name()` | method | `"bash"` |
| `(Bash).Description()` | method | `"Execute a bash command"` |
| `(Bash).IsReadOnly()` | method | `false` — see the caveat in §5. |
| `(Bash).Schema()` | method | JSON Schema requiring a `command` string. |
| `(Bash).Call(ctx, input)` | method | `llm.Tool` entry point: parse → execute → format. |
| `(Bash).Execute(ctx, command)` | method | The actual subprocess runner; usable standalone. |

Constants that control output truncation:

```go
obsMaxChars  = 10000 // threshold for eliding
obsHeadChars = 5000  // runes kept from the start
obsTailChars = 5000  // runes kept from the end
```

## 3. How `Call` works

1. **Unmarshal** the JSON input into `{ command *string }`.
   * Malformed JSON → `bad bash arguments: ...`
   * Missing `command` → `missing 'command' argument in bash tool call`
2. **Execute** via `b.Execute(ctx, *args.Command)`.
3. **Check the context** — if the caller cancelled (`ctx.Err() != nil`) the
   result is discarded and the context error is returned instead.
4. **Build the observation** the model actually reads:
   * `{"returncode": N, "output": "..."}` when the output fits in 10,000 chars.
   * Otherwise the output is split **by rune** (so a UTF-8 character is never
     torn in half) into `output_head` (first 5,000), `output_tail` (last 5,000),
     `elided_chars` (how much was dropped) and `warning: "Output too long."`
   * `exception_info` is added only when something actually went wrong.
5. **Marshal indented** (2 spaces) and return the string.

Note this method parses arguments by hand rather than using the shared
`decode` helper in `common.go`, so it does not get `decode`'s tolerance for
empty input (`{}`) or for unknown extra fields.

## 4. How `Execute` works

**Defaults applied first** (the zero value of `Bash` is usable):

* `Dir` empty → `os.Getwd()`.
* `Env` nil → `DefaultBashEnv` (`PAGER=cat`, `MANPAGER=cat`, `LESS=-R`,
  `PIP_PROGRESS_BAR=off`, `TQDM_DISABLE=1` — i.e. nothing may page or show a
  progress bar, since there is no TTY).
* `Timeout <= 0` → `30 * time.Second`.

**Process setup:**

* `context.WithTimeout(ctx, timeout)` wraps the parent context.
* `exec.CommandContext(runCtx, "/bin/sh", "-c", command)` — note the shell is
  `/bin/sh`, despite the tool being named `bash`.
* Environment is `os.Environ()` **plus** the config env appended on top
  (`os.environ | config.env` semantics).
* `Stdout` and `Stderr` both go into one `bytes.Buffer`, so the two streams are
  interleaved in arrival order (equivalent to `stderr=subprocess.STDOUT`).
* `SysProcAttr{Setsid: true}` puts the command in its **own process group**.
* `cmd.Cancel` kills the whole group with `syscall.Kill(-pid, SIGKILL)`
  (equivalent to `os.killpg`), so orphaned children die with the parent.
* `cmd.WaitDelay = 2 * time.Second` bounds how long `Wait` lingers after the
  kill before giving up on stuck pipes.

**Result classification** — this is the subtle part:

| Situation | `ReturnCode` | `ExceptionInfo` |
|---|---|---|
| Timeout fired (own deadline, parent still alive) | `-1` | `An error occurred while executing the command: Command '...' timed out after 30 seconds` |
| Normal exit, code 0 | `0` | *(empty)* |
| Non-zero exit code | that exit code | *(empty)* — **a non-zero exit is not an error** |
| Command could not even start (bad `Dir`, missing shell) | `-1` | `An error occurred while executing the command: <err>` |

Output is sanitized with `strings.ToValidUTF8(buf.String(), "\uFFFD")`, i.e.
Python's `errors="replace"` — invalid byte sequences become U+FFFD instead of
making the tool fail.

The distinction between "the command returned 2" (a fact, reported to the model
as `returncode: 2`) and "the tool could not run the command" (an error carrying
`exception_info`) is what lets the agent read a failing command and react to it
rather than the run aborting.

## 5. Design notes and caveats

* **No sandbox.** Unlike the other tools, `Bash` never touches `workspace`, so
  there is no root confinement, no path resolution, and no read-only /
  overwrite / delete gate from `tools.Options`.
* **`IsReadOnly() == false` implies a signer is required.** `executor.go`
  computes `mustChange := !toolToCall.IsReadOnly()`; for a non-read-only tool
  it needs `e.Signer` and fails with `ActionStateUnread` ("no signer to check
  that bash changed anything") otherwise. This is fine for `RunV2`, which never
  constructs an `Executor`, but it would trip `Bash` up if it were ever passed
  to the executor path without a signer.
* **Safety is by prompt, not by policy.** The system prompt in
  `getSystemPrompt()` (`loop_v2.go`) tells the model about the 30 s timeout, the
  10,000-character elision, the fresh subshell per call, and to avoid
  interactive programs — these mirror the constants in this file, but the two
  are not derived from each other. Changing `obsMaxChars` or the default
  timeout here means editing the prompt too.
* **Timeout message formatting** uses `%g` on `timeout.Seconds()`, so 30 s
  prints as `30`, and e.g. 1500 ms prints as `1.5`.
* **Timeout detection** relies on `runCtx.Err() == context.DeadlineExceeded`,
  checked *before* `exec.ExitError` — important because a killed command also
  surfaces as an exit error (a signal-killed process).
* **`syscall` usage** (`Setsid`, `SIGKILL`, `Kill(-pid)`) is Unix-specific; the
  file will not build on Windows as written.
* **`Call` prefers cancellation over output**: a cancelled context returns the
  context error and throws away whatever the command printed.
* **Elision is a rune count, not a byte count**, so it can still exceed
  `obsMaxChars` in bytes for multi-byte output.

## 6. Example

Input:

```json
{ "command": "echo hi && exit 3" }
```

Result returned to the model:

```json
{
  "returncode": 3,
  "output": "hi\n"
}
```

No `error` is raised and no `exception_info` appears — the model sees the
failure and can decide what to do next.

## 7. Verification

* `go build ./...` — passes.
* `go vet ./internal/tools/` — clean.
* All claims above were checked against `bash.go`, `tools.go`, `common.go`,
  `llm/tool.go`, `agent/executor.go` and `agent/loop_v2.go`.
