# Plan: context compaction for mini

Goal: `mini` keeps working in long sessions. When the conversation gets close to the model's context limit, it shrinks the history instead of failing or silently losing the start of it.

Effort: about 2–3 days.

---

## 1. The problem

- `a.history` only grows. It's cleared only by `/r`.
- Every request sends the system prompt, every tool's schema (including MCP tools), and the whole history.
- When the prompt is bigger than Ollama's context window (`num_ctx`), Ollama usually drops the oldest part without telling you. The model "forgets" the task and you don't know why.

---

## 2. Phases

### Phase 0: set the real limit

- Find your model's real context size (`ollama show <model>`).
- Make Ollama use it: set `OLLAMA_CONTEXT_LENGTH`, or create a Modelfile with `PARAMETER num_ctx`. The OpenAI-compatible API can't set it per request.
- Give `mini` the same number: a `CONTEXT_TOKENS` environment variable, stored as a field on `Agent`.

**Done when:** you know the window size, and Ollama and `mini` agree on it.

### Phase 1: measure

- **Exact:** turn on usage in the stream (`StreamOptions{IncludeUsage: true}` in go-openai). The last chunk then carries `prompt_tokens`. Add a `Usage` field to `llm.Response`. Check that Ollama actually fills it in.
- **Estimate**, for before you send: characters ÷ 4, counting the system prompt, the tool schemas and every message. Use the exact number when you have it, and the estimate otherwise.
- Show it in the UI after each step, for example `ctx 12.4k / 32k`, and save it in the trajectory file.

**Done when:** you can watch the number grow during a session.

### Phase 2: clear old tool outputs (cheap, no model call)

- Tool outputs are the biggest part of the history, and old ones are rarely needed again.
- When usage passes about 60%: replace the content of tool results older than the last N steps (say 5) with `[output cleared to save space: bash, 8,214 chars]`.
- Keep the messages themselves, so every tool call still has a result. Only the content shrinks.
- This is called micro-compaction. It often buys a lot of space for free.

**Done when:** a long session clears old outputs and keeps going.

### Phase 3: summarize (full compaction)

When usage is still above about 75% after phase 2:

1. **Pick the cut point.** Keep the recent part of the history as it is, for example the last 4 steps. Summarize everything before it.
   - Never cut between an assistant message with tool calls and its tool results. `closeOpenCalls` already handles this pairing; reuse the idea.
   - Cutting just before a user message is cleanest. If the current task alone is too big, cut before an assistant message instead.
2. **Ask the model for a summary.** A separate call with no tools:
   - System prompt: "Summarize this conversation for yourself, so you can keep working on it."
   - Ask for: the user's requests (quote them exactly), decisions made, files read and changed, commands that worked or failed, the current state, and the next steps.
3. **Replace the old part** with one user message: `Summary of the earlier conversation: ...`. Then the recent messages follow, unchanged.
4. **Check the result fits.** If it still doesn't, keep fewer recent steps and summarize again. Stop after 2 tries and end with a clear error.

**Done when:** a session that would overflow keeps going, and the model can still say what it was doing.

### Phase 4: when to run it

- **Automatically:** in `RunV2`, before each model call. Check the size, then run phase 2, and phase 3 if needed.
- **Manually:** a `/compact` command in the session.
- **On error:** if the model call fails with a "context length" error, compact and retry once.
- Show it: `compacted: 28.1k → 6.3k tokens`.

### Phase 5: don't lose the record

- The trajectory file should keep the full history, not the compacted one. Keep a second list, `fullLog`, that only grows. Save that, plus a record of each compaction with its summary and before/after sizes.
- Then you can read exactly what the model forgot.

---

## 3. Testing

- Unit-test the cut point: build histories with parallel tool calls, rejected calls and cancelled calls, and check every tool call keeps its result.
- Integration: set `CONTEXT_TOKENS=4000` so compaction triggers quickly, then run a long task.
- Later, with evals: run long tasks with compaction on and off, and compare pass rates.

---

## 4. Pitfalls

- **Losing the user's exact words.** Summaries blur them. Always ask for the user's requests to be quoted exactly.
- **Repeating work.** After compaction the model may re-read files it already read. That's normal. Listing "files already read" in the summary helps.
- **The summary call overflows too.** If the history is already too big to summarize, clear tool outputs first (phase 2), or summarize in chunks.
- **Tool schemas count.** Ten MCP tools can take thousands of tokens. Count them in your estimate.

---

## 5. Blog angle

"What my agent forgets": show a real summary next to the full history it replaced, and how the agent behaved afterward.
