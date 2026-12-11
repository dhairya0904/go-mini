package agent

import (
	"bytes"
	"clicky/internal/llm"
	"encoding/json"
	"fmt"
	"strings"
)

type entry struct {
	Action string
	Result string
}

const (
	latestResultLimit = 8000 // newest result: big, the model needs it now
	olderResultLimit  = 500  // older results: just a reminder
)

func buildStepPrompt(task string, step int, history []entry, observation string) string {
	var b strings.Builder

	fmt.Fprintf(&b, "TASK:\n%s\n\n", task)
	fmt.Fprintf(&b, "STEP: %d\n\n", step)

	b.WriteString("ALREADY DONE:\n")
	if len(history) == 0 {
		b.WriteString("nothing yet\n")
	}
	for i, h := range history {
		limit := olderResultLimit
		if i == len(history)-1 {
			limit = latestResultLimit
		}

		fmt.Fprintf(&b, "%d. %s → %s\n", i+1, h.Action, truncate(h.Result, limit))
	}

	fmt.Fprintf(&b, "\nFOLDER:\n%s", observation)
	return b.String()
}

func describeCall(c llm.ToolCall) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, c.Input); err != nil {
		return fmt.Sprintf("%s(%s)", c.Name, c.Input)
	}
	return fmt.Sprintf("%s(%s)", c.Name, buf.String())
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}

	return strings.ToValidUTF8(s[:n], "") + "…[truncated]"
}
