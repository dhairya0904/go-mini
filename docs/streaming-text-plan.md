# Plan: show the model's text live

Goal: while the model replies, its text appears on screen word by word, instead of all at once when the reply is finished. With a slow local model this is the difference between staring at a spinner for 20 seconds and watching it think.

Effort: about half a day. A small, self-contained change, good to do between bigger steps.

---

## 1. What exists today

- `qwen.go` already streams. For every piece of text it calls `req.OnText(delta)` if it's set (`internal/llm/qwen.go:92`). `TestChatCallsOnText` in `qwen_test.go` already tests this.
- `RunV2` never sets `OnText`. It waits for the whole reply, then reports one `KindThought` snapshot with the full text.
- While it waits, the renderer shows a spinner (`KindThinking`). The spinner redraws its line from its own goroutine.

So all the pieces exist. Only the wiring between them is missing.

---

## 2. Phases

### Phase 1: a new snapshot kind

- Add `KindTextDelta` to `types.go`: "a piece of the model's reply arrived; `Note` is the piece."
- In `RunV2`, set `OnText` on the `llm.Request` to a function that reports `Snapshot{Kind: KindTextDelta, Step: a.step, Note: delta}`.
- `OnText` is called from inside `Chat`, on the same goroutine as `RunV2`, so there's no locking to add.

### Phase 2: the renderer

- On the **first** delta of a step: stop the spinner, then print the step tag and `💭 `, with no newline.
  - The spinner must be stopped first. Otherwise its redraws and your text write over each other on the same line.
- On each later delta: print it as is, dimmed, with no newline. Pieces arrive mid-word; that's fine.
- Remember that this step already streamed some text (a `streamed bool` on the renderer, reset on `KindThinking`).
- On `KindThought`: if the text was already streamed, print only the closing newline. Don't print the text a second time.
- If a reply has tool calls and no text at all, nothing changes: the spinner runs until the tool call is shown.

**Done when:** text appears as it's generated, the spinner never mixes with it, and nothing is printed twice.

### Phase 3: the edge cases

- **Ctrl-C mid-reply:** the half-printed line needs a newline before the next output. Print one on `KindDone` (or the next snapshot of any kind) if a streamed line is still open.
- **Truncated reply (`length`):** the text was already shown, which is fine. The nudge message that follows should start on a new line.
- **Empty pieces or whitespace only at the start:** skip leading newlines so the line doesn't start blank.
- **Long replies:** let the terminal wrap them. Indenting wrapped lines nicely is optional.

### Phase 4 (optional): show the model's reasoning too

- Thinking models often send their reasoning in a separate field, not in `content`. go-openai's stream delta has `ReasoningContent` (`reasoning_content`). Ollama may use a different field name, such as `reasoning`. Check what your model actually sends:

  ```sh
  curl -N http://localhost:11434/v1/chat/completions \
    -d '{"model":"<your model>","stream":true,"messages":[{"role":"user","content":"hi"}]}'
  ```

- If reasoning comes in a separate field, add `OnReasoning func(delta string)` to `llm.Request` next to `OnText`, and render it dimmer, or behind a `/think` toggle.
- If the reasoning arrives inside `content` wrapped in `<think>...</think>`, split it out while streaming instead.
- Don't add reasoning to the history unless the model needs it. It uses up context fast (see the compaction plan).

### Phase 5 (optional): show tool calls as they form

- Tool call arguments stream too. Once the tool name arrives, the renderer could show `preparing bash...` before the arguments are complete. Long `write_file` calls make this worth it.

---

## 3. Testing

- `qwen_test.go` already covers `OnText`.
- Agent: a fake `llm.Model` whose `Chat` calls `req.OnText` with a few pieces, then returns. Check the renderer received the `KindTextDelta` snapshots in order, followed by one `KindThought`.
- Renderer: `say` writes straight to `os.Stderr`. Give `Renderer` an `io.Writer` field (default `os.Stderr`) so a test can render into a buffer and check the text appears once, on one line, and ends with a newline.

---

## 4. Pitfalls

- **Spinner and text on the same line.** Always stop the spinner before the first write.
- **Printing twice.** Once from the deltas, once from `KindThought`. The `streamed` flag prevents it.
- **Slow terminals.** Writing many tiny pieces is fine for a terminal; you don't need to buffer.
- **Colors split across pieces.** Wrap each piece in its own color codes (`ui.Dim(delta)`), not one code at the start of the line, so a cancelled reply can't leave the terminal dimmed.
