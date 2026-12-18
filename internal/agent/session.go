package agent

import (
	"bufio"
	"clicky/internal/llm"
	"clicky/internal/ui"
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
)

type userCommand string

const (
	userCommandReset   userCommand = "/r"
	userCommandYolo    userCommand = "/y"
	userCommandConfirm userCommand = "/c"
)

type line struct {
	text string
	err  error
}

type Session struct {
	agent *Agent
	auto  bool
	lines chan line
}

func NewSession(agent *Agent) *Session {
	session := &Session{agent: agent}
	agent.Confirm = session.confirm
	return session
}

func (s *Session) Start(ctx context.Context) error {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt)
	defer signal.Stop(sigs)

	s.lines = make(chan line)
	go readLines(s.lines)

	fmt.Println(ui.Dim("Ctrl-C cancels a run, Ctrl-D exits, /r resets the conversation."))
	fmt.Println(ui.Dim("/c asks before running tools (default), /y runs them without asking."))

	for {
		fmt.Print(ui.Bold(ui.Cyan("> ")))

		var in line
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-sigs:
			fmt.Println()
			continue
		case l, ok := <-s.lines:
			if !ok {
				fmt.Println()
				return nil // Ctrl-D
			}
			in = l
		}
		if in.err != nil {
			return in.err
		}

		message := strings.TrimSpace(in.text)
		if message == "" {
			continue
		}
		if message == string(userCommandReset) {
			s.agent.Reset()
			fmt.Println(ui.Dim("reset the messages"))
			continue
		}
		if message == string(userCommandYolo) {
			s.auto = true
			fmt.Println(ui.Yellow("mode: yolo (tools run without asking)"))
			continue
		}
		if message == string(userCommandConfirm) {
			s.auto = false
			fmt.Println(ui.Dim("mode: confirm (asks before running tools)"))
			continue
		}

		turnCtx, stop := signal.NotifyContext(ctx, os.Interrupt)
		out := s.agent.RunV2(turnCtx, message)
		stop()

		// The Ctrl-C that cancelled the run was also delivered to sigs;
		// drop it so the next prompt doesn't see it.
		select {
		case <-sigs:
		default:
		}

		// A good answer was already streamed; only failures need printing.
		if !out.OK {
			fmt.Fprintln(os.Stderr, ui.Red(fmt.Sprintf("✗ %s after %d steps:", out.Reason, out.Steps)), out.Message)
		}
	}
}

func (s *Session) confirm(ctx context.Context, calls []llm.ToolCall) Decision {
	if s.auto {
		return Decision{OK: true}
	}

	// The calls themselves were already shown as KindToolCall snapshots.
	fmt.Print(ui.Yellow(fmt.Sprintf("Run %d tool(s)? ", len(calls))), ui.Dim("Enter or /c = yes (keep asking), /y = yes to all, or type why not: "))

	select {
	case <-ctx.Done():
		fmt.Println()
		return Decision{} // Ctrl-C
	case l, ok := <-s.lines:
		if !ok || l.err != nil {
			fmt.Println()
			return Decision{Cancel: true} // Ctrl-D
		}

		message := strings.TrimSpace(l.text)
		if message == "" || message == string(userCommandConfirm) {
			return Decision{OK: true}
		}
		if message == string(userCommandYolo) {
			s.auto = true
			return Decision{OK: true}
		}

		return Decision{Comment: message}
	}
}

func readLines(ch chan<- line) {
	defer close(ch)

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024) // allow long pasted lines
	for scanner.Scan() {
		ch <- line{text: scanner.Text()}
	}
	if err := scanner.Err(); err != nil {
		ch <- line{err: fmt.Errorf("reading input: %w", err)}
	}
}
