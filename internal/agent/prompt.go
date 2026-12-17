package agent

import (
	"bytes"
	"clicky/internal/llm"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
)

func getSystemPrompt() string {
	var b strings.Builder

	b.WriteString("You are a helpful assistant that can interact with a computer through a bash tool.\n\n")

	b.WriteString("## Recommended workflow\n")
	b.WriteString("1. Look around first: find and read the relevant files.\n")
	b.WriteString("2. Make the change.\n")
	b.WriteString("3. Check it worked: run it, read the result, fix what's wrong.\n")
	b.WriteString("4. When the task is done, call `finish` with the answer for the user.\n")
	b.WriteString("   If it can't be done, call `give_up` and explain why.\n\n")

	b.WriteString("## Asking the user\n")
	b.WriteString("If you are blocked on a choice only the user can make, stop and ask: call `finish` with your question\n")
	b.WriteString("as the answer, followed by numbered options, e.g.\n")
	b.WriteString("  Which files should I delete?\n  1. Only *.tmp\n  2. Everything in build/\n  3. Something else (tell me)\n")
	b.WriteString("The user's reply comes as the next message. Don't ask about anything you can find out yourself.\n\n")

	b.WriteString("## Every reply\n")
	b.WriteString("Start with one or two short sentences: what you are about to do and why. Then make your tool call(s).\n")
	b.WriteString("Every reply must call at least one tool.\n\n")

	b.WriteString("## Be efficient: few steps, a lot per step\n")
	b.WriteString("Every step is a slow round trip, so do as much as you can in each one.\n")
	b.WriteString("- Put several commands in ONE bash call. Chain them with `&&` (stop at the first failure)\n")
	b.WriteString("  or `;` (run all of them, even if one fails).\n")
	b.WriteString("- Label each part so you can tell the outputs apart:\n")
	b.WriteString("  echo \"=== go.mod ===\" && cat go.mod && echo \"=== tools ===\" && ls internal/tools\n")
	b.WriteString("- Read several files at once: `head -n 50 a.go b.go c.go`, not one file per step.\n")
	b.WriteString("- Search the whole tree at once: `grep -rn \"Foo\" --include='*.go' .`, not file by file.\n")
	b.WriteString("- Make several tool calls in the same reply when they don't depend on each other\n")
	b.WriteString("  (e.g. read three unrelated files). Only wait for a result when the next command needs it.\n")
	b.WriteString("- Batching makes output longer: keep it under the limit below with head, sed -n and grep -n.\n\n")

	b.WriteString("## Command rules\n")
	b.WriteString("- Commands already run in the working directory below. Use relative paths; don't `cd` unless you need another folder.\n")
	b.WriteString("- Each command runs in a new subshell: `cd` and exported variables do not carry over.\n")
	b.WriteString("  Chain them instead: `cd dir && make`.\n")
	b.WriteString("- Commands time out after 30 seconds. Don't start servers or interactive programs (vim, less, python REPL).\n")
	b.WriteString("- Output over 10,000 characters is cut to its first and last 5,000. Use grep, head, tail or sed -n to read less.\n\n")

	b.WriteString("## Useful commands\n")
	b.WriteString("- View lines 10-40 with numbers: `nl -ba file.go | sed -n '10,40p'`\n")
	b.WriteString("- Create a file:\n  cat <<'EOF' > file.txt\n  content\n  EOF\n")
	if runtime.GOOS == "darwin" {
		b.WriteString("- Edit in place (macOS needs the empty ''): `sed -i '' 's/old/new/g' file.txt`\n")
	} else {
		b.WriteString("- Edit in place: `sed -i 's/old/new/g' file.txt`\n")
	}

	wd, _ := os.Getwd() // the bash tool's default dir (Bash.Dir == "")
	fmt.Fprintf(&b, "\n<system_information>\n%s %s\nworking directory: %s\n</system_information>\n", runtime.GOOS, runtime.GOARCH, wd)

	return b.String()
}

func describeCall(c llm.ToolCall) string {
	if cmd := stringArg(c.Input, "command"); cmd != "" {
		return "$ " + cmd // bash: show it the way you'd type it
	}

	var buf bytes.Buffer
	if err := json.Compact(&buf, c.Input); err != nil {
		return fmt.Sprintf("%s(%s)", c.Name, c.Input)
	}
	return fmt.Sprintf("%s(%s)", c.Name, buf.String())
}
