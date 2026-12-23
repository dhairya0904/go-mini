// Package render draws the agent's progress in the terminal.
// It lives apart from ui because it imports agent, and agent imports ui.
package render

import (
	"clicky/internal/agent"
	"clicky/internal/tools"
	"clicky/internal/ui"
	"fmt"
	"os"
)

type Renderer struct {
	spin      *ui.Spinner
	streaming bool
}

func NewRenderer() *Renderer {
	return &Renderer{spin: ui.NewSpinner()}
}

func (r *Renderer) Render(s agent.Snapshot) {
	if r.streaming && s.Kind != agent.KindStreaming {
		say()
		r.streaming = false
	}

	if s.Kind == agent.KindThinking {
		r.spin.Start(fmt.Sprintf("step %d thinking", s.Step))
		return
	}
	r.spin.Stop()

	// Every line starts with which step it's from and how long it took:
	// the model's time for thoughts and calls, the tool's time for results.
	tag := ui.Dim(fmt.Sprintf("[step %d · %dms]", s.Step, s.Millis))

	switch s.Kind {
	case agent.KindThought:
		if s.Note != "" {
			say(tag, ui.Dim("💭 "+s.Note))
		}
	case agent.KindStreaming:
		if !r.streaming {
			sayAppend(ui.Dim(fmt.Sprintf("[step %d] ", s.Step)), ui.Dim("💭 "))
			r.streaming = true
		}

		sayAppend(ui.Dim(s.Note))
	case agent.KindAnswer:
		say()
		say(ui.Bold(s.Note))
	case agent.KindToolCall:
		say(tag, ui.Cyan("▶ "+s.Action))
	case agent.KindToolResult:
		say(tag, ui.Dim("◀ output"))
		say(ui.Dim(ui.Indent(tools.BashDisplay(s.Note), "  │ ", 8)))
	case agent.KindWarn:
		say(ui.Dim(fmt.Sprintf("[step %d]", s.Step)), ui.Yellow("⚠ "+s.Note))
	}
}

func say(a ...any)       { fmt.Fprintln(os.Stderr, a...) }
func sayAppend(a ...any) { fmt.Fprint(os.Stderr, a...) }
