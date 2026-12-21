# Plan: evals for mini

Goal: one command runs `mini` on a fixed set of tasks and prints a pass rate. You run it before and after a change (a new prompt, model, tool or compaction setting) and see whether it helped.

Effort: about 2–3 days, plus time to write good tasks.

---

## 1. Shape

```
evals/
  tasks/
    fix-failing-test/
      task.md        what you'd type at the > prompt
      repo/          the starting files, copied fresh for every run
      check.sh       exits 0 if the task was done right
      hidden/        optional: test files copied in only after the run
    add-cli-flag/
    ...
  results/           one folder per run, kept for comparing later
cmd/eval/main.go     the runner
```

A task passes when `check.sh` exits 0. That's the whole grading rule, and it stays the same however you change `mini`.

---

## 2. Phases

### Phase 1: make mini runnable without a person

- Today the system prompt uses `os.Getwd()` and `bash` runs in the current folder. Add a `WorkDir` field to `Agent`, used by both the prompt and the tools, so the runner can point `mini` at a temporary folder without changing folders itself.
- Non-interactive mode: no `Confirm` (everything runs), and no session. Call `RunV2` once with the text from `task.md`.
- A time limit per task, for example 10 minutes, through `context.WithTimeout`.

**Done when:** a 20-line Go program runs one task in a temp folder and prints the outcome.

### Phase 2: the runner

For each task, for each repeat:

1. Copy `repo/` into a fresh temp folder.
2. Run the agent on `task.md`.
3. Copy `hidden/` in, if it exists. Tests the agent never saw can't be edited by it to pass.
4. Run `check.sh` in that folder, with a timeout.
5. Record: task, pass or fail, agent outcome reason, steps, time, tokens (once compaction phase 1 exists), and the trajectory file path.

Flags: `-tasks` (which tasks; default all), `-n` (repeats per task), `-model`, `-label` (a name for the run, like `baseline` or `edit-tool`).

### Phase 3: results

- Write one JSON line per attempt to `evals/results/<label>-<time>/results.jsonl`, and copy the trajectories there too.
- Print a table at the end:

  ```
  task                 pass   avg steps   avg time
  fix-failing-test     3/3    6.3         41s
  add-cli-flag         1/3    14.0        2m10s
  total                7/10 tasks, 21/30 attempts (70%)
  ```

- `-compare <runA> <runB>`: put two runs side by side and show which tasks got better or worse.

### Phase 4: write the tasks

Aim for about 10, from easy to hard. Small repos, mostly Go, each with a clear check:

| Task | Check |
|---|---|
| Answer a question about the code ("which function parses the config?") | `check.sh` looks for the right name in the agent's final answer, saved to a file by the runner |
| Fix one failing unit test | `go test ./...` passes |
| Fix a bug from a description, no failing test given | hidden test passes |
| Add a CLI flag | run the binary with the flag, compare output |
| Rename a function across several files | builds, and the old name no longer appears |
| Add a `.gitignore` for a Go project | it contains the expected entries |
| Implement a function from its doc comment | hidden test passes |
| Make a small change in a big file (500+ lines) | hidden test passes; this one tests editing |
| Fix a bug that needs reading 3+ files | hidden test passes; this one tests exploring |
| A long task that overflows the context | hidden test passes; this one tests compaction |

Write each task so a careful person would pass it. Run every task yourself once, by hand, to make sure `check.sh` is right.

### Phase 5: use it

- Run a **baseline** now, before file tools or compaction.
- Run again after each roadmap step, and write the numbers in your blog posts.
- The models are not deterministic, so use `-n 3` or more, and treat differences of one or two attempts as noise.

---

## 3. Safety

With no confirmation, the agent runs any command. Running in a temp folder doesn't stop it reaching the rest of your machine. Options, from simplest:

- Run evals as they are, and only on tasks you wrote. Fine to start with.
- Later, run each attempt inside a Docker container with the temp folder mounted. That is what SWE-bench harnesses do.

---

## 4. Pitfalls

- **Checks that are too strict** (exact output text) fail correct solutions. Check behavior, not wording.
- **Checks that are too loose** pass broken solutions. Use hidden tests.
- **Tasks the model learned in training** (famous repos) measure memory, not skill. Write your own small repos.
- **Too few repeats.** One run per task is mostly noise.

---

## 5. Blog angle

"How I measure my agent": the harness, the baseline numbers, and what each later change did to them.
