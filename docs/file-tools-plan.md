# Plan: file tools for mini

Goal: give `mini` dedicated tools to read, edit and create files, so the model stops editing with `sed` and heredocs. Tools that only read run without asking; anything that writes still asks.

**Why:** small models often get `sed` wrong: escaping, macOS `sed -i ''`, regex characters in code. A find-and-replace tool with clear error messages is much harder to misuse. Claude Code, Aider and SWE-agent all have a tool like this.

Effort: about 2 days.

---

## 1. The tools

| Tool | Arguments | Read-only? | What it does |
|---|---|---|---|
| `read_file` | `path`, `offset` (optional), `limit` (optional) | yes | Returns lines with line numbers, at most 2,000 lines at a time |
| `edit` | `path`, `old_text`, `new_text`, `replace_all` (optional) | no | Replaces `old_text` with `new_text`. `old_text` must appear exactly once unless `replace_all` is true |
| `write_file` | `path`, `content` | no | Creates a file, or overwrites it completely |

Optional, later: `list_files` (glob) and `search` (grep). Both are read-only. `bash` can already do them, but as separate tools they'd run without asking.

Put them in `internal/tools/` next to `bash.go`, one file each. Each one implements `llm.Tool`.

---

## 2. Phases

### Phase 1: `read_file`

- Print lines as `   12→code here`, numbered from 1, the same format `nl` gives. Models use the numbers to talk about places in the file.
- Defaults: start at line 1, show up to 2,000 lines. Cut any single line longer than about 2,000 characters.
- When there's more, end with a hint: `(file has 5,210 lines; showing 1–2000. Use offset to read more.)`
- Errors the model can act on: `file not found: x.go`, `x is a directory; use bash ls`, `x looks binary (image/png)`.
- Paths: resolve relative paths from the working directory. Whether paths outside it are allowed is up to you. A simple rule: reading anywhere is fine, writing only inside the working directory.

**Done when:** `read_file` on a large file returns the first page with numbers and the hint.

### Phase 2: `edit`

- Read the file. Count how many times `old_text` appears.
  - 0 times: return an error. Mention the common cause: "old_text not found. It must match exactly, including spaces and tabs. Read the file again and copy the text."
  - More than once without `replace_all`: return an error: "old_text appears 3 times. Add more surrounding lines so it's unique, or set replace_all."
  - Once: replace it.
- Write safely: write to a temporary file, then rename it over the original. Keep the original file's permissions.
- Return a short confirmation plus a few numbered lines around the change, so the model sees the result without another read.
- Optional: refuse `old_text == new_text`, and refuse an empty `old_text` (that's what `write_file` is for).

**Done when:** `edit` handles all three cases, and each error message tells the model what to do next.

### Phase 3: `write_file`

- Create any missing parent folders.
- If the file already exists, still allow it, but say so in the result: `overwrote x.go (was 120 lines, now 80)`.

### Phase 4: read before edit (optional, but it catches real bugs)

- Keep a record, shared by the file tools, of which files the model has read and their modification time.
- `edit` and `write_file` on an existing file fail if the model never read it, or if the file changed since it was read: "x.go changed since you last read it. Read it again first."
- This stops the model from editing from memory, which small models do a lot.
- Clear the record on `/r`.

### Phase 5: auto-approve read-only tools

- Today `RunV2` puts every call except `finish` and `give_up` into `toAsk`. Change that: look up each call's tool, and skip asking when `IsReadOnly()` is true.
- If a reply mixes reads and writes, ask only about the writes. The reads run without asking.
- MCP tools: their read-only flag comes from an untrusted server. Make the MCP adapter's `IsReadOnly()` return `false` for now, and keep the server's hint in a separate field you only display.
- `bash` stays `false`.

**Done when:** "read main.go and tell me what it does" runs without any prompt in confirm mode.

### Phase 6: show it well and teach the model

- `describeCall`: show `read main.go (lines 1–200)`, `edit main.go`, `write docs/x.md`, instead of raw JSON.
- For `edit`, show a small diff (removed lines in red, added in green) before asking for confirmation. That makes confirm mode much easier to use.
- System prompt: say to use `read_file` and `edit` for files, and `bash` for running things. Remove the `sed -i` and heredoc tips, or the model keeps using them.

---

## 3. Testing

- Table-driven tests for `edit`: not found, found once, found several times, `replace_all`, tabs vs spaces, CRLF line endings, file missing.
- Test `read_file` paging: `offset` past the end of the file, an empty file, very long lines.
- Use `t.TempDir()` for every test file.

---

## 4. Pitfalls

- **Whitespace.** Most `edit` failures come from tabs vs spaces, or from copying the line number prefix (`12→`) into `old_text`. Say both in the error message.
- **Line endings.** If the file uses CRLF, match and write CRLF.
- **Huge files.** Never return a whole multi-megabyte file. Always respect `limit`.
- **The model keeps using `sed`.** Check the system prompt, and give `edit` a clear description.

---

## 5. Blog angle

"Why my agent got better at editing when I took away sed": before-and-after numbers, once evals exist (step 4 of the roadmap).
