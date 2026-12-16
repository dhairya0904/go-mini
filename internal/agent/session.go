package agent

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
)

type userCommand string

const (
	userCommandReset userCommand = "/r"
)

type line struct {
	text string
	err  error
}

type Session struct {
	agent *Agent
}

func NewSession(agent *Agent) *Session {
	return &Session{agent: agent}
}

func (s *Session) Start(ctx context.Context) error {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt)
	defer signal.Stop(sigs)

	lines := make(chan line)
	go readLines(lines)

	fmt.Println("Ctrl-C cancels a run, Ctrl-D exits, /r resets the conversation.")

	for {
		fmt.Print("> ")

		var in line
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-sigs:
			fmt.Println()
			continue
		case l, ok := <-lines:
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

// readLines sends every stdin line to ch. It sends a scanner error as the last
// item, and closes ch when input ends.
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
