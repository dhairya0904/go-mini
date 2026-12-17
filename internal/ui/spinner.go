package ui

import (
	"os"
	"time"

	"github.com/briandowns/spinner"
)

type Spinner struct{ s *spinner.Spinner }

func NewSpinner() *Spinner {
	s := spinner.New(spinner.CharSets[14], 80*time.Millisecond, // ⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏
		spinner.WithWriterFile(os.Stderr),
		spinner.WithColor("cyan"),
	)

	return &Spinner{s}
}

func (sp *Spinner) Start(msg string) {
	sp.s.Stop()

	start := time.Now()
	// PreUpdate runs before each frame is drawn, so the time stays current.
	sp.s.PreUpdate = func(s *spinner.Spinner) {
		elapsed := time.Since(start).Round(100 * time.Millisecond) // "900ms", "2.1s"
		s.Suffix = " " + msg + " " + Dim(elapsed.String())
	}

	sp.s.Start()
}

// Stop erases the spinner line. Safe to call when it isn't running.
func (sp *Spinner) Stop() { sp.s.Stop() }
