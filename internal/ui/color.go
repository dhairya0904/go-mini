package ui

import (
	"strconv"
	"strings"

	"github.com/fatih/color"
)

// Styles mini uses: ui.Cyan("> "), or nested: ui.Bold(ui.Cyan("> ")).
// fatih/color turns them off by itself when NO_COLOR is set or output isn't a terminal.
var (
	Bold   = color.New(color.Bold).SprintFunc()
	Dim    = color.New(color.Faint).SprintFunc()
	Red    = color.New(color.FgRed).SprintFunc()
	Green  = color.New(color.FgGreen).SprintFunc()
	Yellow = color.New(color.FgYellow).SprintFunc()
	Cyan   = color.New(color.FgCyan).SprintFunc()
)

// Indent puts prefix in front of every line of s, and keeps at most max lines
// so a huge command output doesn't flood the screen.
//
//	Indent("a\nb\nc", "  │ ", 2)  →  "  │ a\n  │ b\n  │ … 1 more lines"
func Indent(s, prefix string, max int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > max {
		hidden := len(lines) - max
		lines = append(lines[:max], Dim("… "+strconv.Itoa(hidden)+" more lines"))
	}

	return prefix + strings.Join(lines, "\n"+prefix)
}
