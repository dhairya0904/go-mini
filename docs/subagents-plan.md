# Plan: subagents for mini

Goal: the main agent can hand a self-contained job ("find where config is loaded", "check every test file for X") to a **subagent**. The subagent is a fresh agent with its own empty history. It works through the job, then returns only a short answer. The main agent's context gets the answer, not the 30 steps of `grep` and `cat` that produced it.

**Why:** it's another way to manage context, after compaction. Searching fills the history fastest, and a subagent keeps all of that out of the main conversation. Claude Code does this with its Task tool and Explore agents.

Effort: about 2–3 days.

---

## 1. Shape

A new tool, `agent`, in `internal/agent/`:

| Argument | Meaning |
|---|---|
| `task` | The full job description. The subagent sees nothing else, so it must say everything needed |
| `kind` (optional) | `explore` (read-only tools) or `general` (all tools). Default `explore` |

Its `Call`:

1. Builds a **new** `Agent`. Don't reuse the main one: `history`, `task`, `step` and the other fields belong to one run.
2. Gives it the same model, a tool list chosen by `kind` (never including `agent` itself), a smaller step budget, and a system prompt for subagents.
3. Runs `RunV2(ctx, task)` and returns `Outcome.Message` as the tool's result. If the outcome failed, it returns the reason as an error.

The main loop doesn't change. To it, `agent` is just another tool.

---

## 2. Phases

### Phase 1: one subagent, read-only

- Build the `agent` tool with `kind: explore` only. Tools: `read_file`, `bash`, and `list_files`/`search` if you made them.
- Should `bash` count as read-only here? It can change files. Two options: leave `bash` out of `explore`, or keep it and still ask for confirmation. Start with read-only file tools only, which is safe.
- Subagent system prompt: "You are a subagent. Do this one job and nothing else. When done, call `finish` with a short, complete answer for the agent that sent you: facts, file paths, line numbers. You can't ask the user anything."
- Step budget: about 20.

**Done when:** "use a subagent to find where tool calls are executed" returns an answer with file and line, and the main history holds only that answer.

### Phase 2: show it in the UI

- Add `Depth` (or an agent name) to `Snapshot`, so the renderer can indent subagent steps or show them dimmed under a header like `↳ subagent: find where config is loaded`.
- Keep subagent output short on screen: maybe only its tool calls, not its thinking.
- Save a separate trajectory file for each subagent, and put its path in the main trajectory.

### Phase 3: confirmation and cancelling

- Pass the main agent's `Confirm` down, so write calls inside a subagent still ask. The confirmation prompt should say it comes from a subagent.
- Ctrl-C: the subagent runs on the same `ctx`, so cancelling stops both. Check that the main history then gets a proper result for the `agent` call (`not run: cancelled by user`).

### Phase 4: `general` subagents

- `kind: general` gets every tool except `agent`, so a subagent can't start more subagents. One level is enough to start.
- Use it for side jobs that change things: "update every call site of `RunTool` to the new signature".

### Phase 5: several at once (optional)

- When the model makes several `agent` calls in one reply, run them in parallel goroutines and wait for all of them. Today the loop runs tool calls one at a time, so this needs a change there.
- Confirmation from several subagents at once gets confusing. Only allow parallel runs for `explore`.

### Phase 6: teach the main agent when to use it

- System prompt: use a subagent for broad searches, or for jobs that would need many steps and whose details you won't need afterward. Don't use one for a single `grep` or a single file read. Write the `task` as if for someone who has never seen this conversation.
- Small models over-use or under-use new tools. Check with evals.

---

## 3. Testing

- A fake model (a `llm.Model` that returns scripted replies) so you can test the `agent` tool without Ollama: the subagent finishes; the subagent gives up; the subagent hits its step budget; cancel during the subagent.
- Check that the main history gains exactly one tool result per `agent` call.

---

## 4. Pitfalls

- **The task is missing context.** The subagent doesn't see the conversation. If the main agent writes "fix the bug we discussed", the subagent has no idea what that is. Say so in the tool description.
- **Answers too long.** A subagent that pastes whole files back defeats the purpose. Ask for a short answer in the subagent prompt, and cut it if it's over a limit.
- **Slower overall.** Every subagent step is a model call. Subagents save context, not time, unless they run in parallel.
- **Recursion.** Never give a subagent the `agent` tool, at least at first.

---

## 5. Blog angle

"Subagents are just a tool that runs another agent": show the main history with and without a subagent, side by side, and the token counts.
