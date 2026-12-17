package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// ---------- constants ----------

const (
	obsMaxChars  = 10000
	obsHeadChars = 5000
	obsTailChars = 5000
)

// DefaultBashEnv is mini.yaml's environment.env.
var DefaultBashEnv = map[string]string{
	"PAGER":            "cat",
	"MANPAGER":         "cat",
	"LESS":             "-R",
	"PIP_PROGRESS_BAR": "off",
	"TQDM_DISABLE":     "1",
}

// ---------- types ----------

type Bash struct {
	Dir     string
	Env     map[string]string
	Timeout time.Duration
}

type BashOutput struct {
	Output        string
	ReturnCode    int
	ExceptionInfo string
}

func (Bash) Name() string        { return "bash" }
func (Bash) Description() string { return "Execute a bash command" }
func (Bash) IsReadOnly() bool    { return false }
func (Bash) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"command": {
				"type": "string",
				"description": "The bash command to execute"
			}
		},
		"required": ["command"]
	}`)
}

func (b Bash) Call(ctx context.Context, input json.RawMessage) (string, error) {
	var args struct {
		Command *string `json:"command"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return "", fmt.Errorf("bad bash arguments: %w", err)
	}
	if args.Command == nil {
		return "", errors.New("missing 'command' argument in bash tool call")
	}

	out := b.Execute(ctx, *args.Command)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	// Observation: the JSON the model reads. Long output keeps only the
	// first and last 5,000 characters (runes, so a character is never split).
	obs := map[string]any{"returncode": out.ReturnCode}
	r := []rune(out.Output)
	if len(r) < obsMaxChars {
		obs["output"] = out.Output
	} else {
		obs["output_head"] = string(r[:obsHeadChars])
		obs["output_tail"] = string(r[len(r)-obsTailChars:])
		obs["elided_chars"] = len(r) - obsMaxChars
		obs["warning"] = "Output too long."
	}
	if out.ExceptionInfo != "" {
		obs["exception_info"] = out.ExceptionInfo
	}
	j, err := json.MarshalIndent(obs, "", "  ")
	if err != nil {
		return "", err
	}
	return string(j), nil
}

func (b Bash) Execute(ctx context.Context, command string) BashOutput {
	// ---------- defaults ----------

	dir := b.Dir
	if dir == "" {
		if wd, err := os.Getwd(); err == nil {
			dir = wd
		}
	}
	env := b.Env
	if env == nil {
		env = DefaultBashEnv
	}
	timeout := b.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	// ---------- build the command ----------

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "/bin/sh", "-c", command)
	cmd.Dir = dir
	cmd.Env = os.Environ() // os.environ | config.env
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf // stderr=subprocess.STDOUT
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) } // os.killpg
	cmd.WaitDelay = 2 * time.Second

	// ---------- run ----------

	err := cmd.Run()
	// encoding="utf-8", errors="replace"
	out := strings.ToValidUTF8(buf.String(), "�")

	// ---------- result ----------

	failed := func(msg string) BashOutput {
		return BashOutput{
			Output:        out,
			ReturnCode:    -1,
			ExceptionInfo: "An error occurred while executing the command: " + msg,
		}
	}

	if runCtx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
		// str(subprocess.TimeoutExpired)
		return failed(fmt.Sprintf("Command '%s' timed out after %g seconds", command, timeout.Seconds()))
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return BashOutput{Output: out, ReturnCode: exitErr.ExitCode()} // a non-zero exit is not an error
	}
	if err != nil {
		return failed(err.Error()) // couldn't start: bad dir, no shell
	}

	return BashOutput{Output: out, ReturnCode: 0}
}

func BashDisplay(result string) string {
	var r struct {
		Output     string `json:"output"`
		Head       string `json:"output_head"` // set instead of output when it was too long
		Exception  string `json:"exception_info"`
		ReturnCode *int   `json:"returncode"`
	}
	if json.Unmarshal([]byte(result), &r) != nil || r.ReturnCode == nil {
		return result // not bash JSON: show as is
	}

	if r.Output == "" {
		r.Output = r.Head + r.Exception
	}
	if *r.ReturnCode != 0 {
		r.Output += fmt.Sprintf("\n(exit %d)", *r.ReturnCode)
	}

	return r.Output
}
