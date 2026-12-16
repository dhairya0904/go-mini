package agent

import (
	"bufio"
	"clicky/internal/llm"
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

	fmt.Println("Ctrl-C cancels a run, Ctrl-D exits, /r resets the conversation.")
	fmt.Println("/c asks before running tools (default), /y runs them without asking.")

	for {
		fmt.Print("> ")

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
			fmt.Println("reset the messages")
			continue
		}
		if message == string(userCommandYolo) {
			s.auto = true
			fmt.Println("mode: yolo (tools run without asking)")
			continue
		}
		if message == string(userCommandConfirm) {
			s.auto = false
			fmt.Println("mode: confirm (asks before running tools)")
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

		if out.OK {
			fmt.Println(out.Message)
		} else {
			fmt.Fprintf(os.Stderr, "failed (%s) after %d steps: %s\n", out.Reason, out.Steps, out.Message)
		}
	}
}

func (s *Session) confirm(ctx context.Context, calls []llm.ToolCall) Decision {
	if s.auto {
		return Decision{OK: true}
	}

	for _, call := range calls {
		fmt.Println(describeCall(call))
	}
	fmt.Printf("Run %d tool(s)? Enter = yes, /y = yes to all, or type why not: ", len(calls))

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
