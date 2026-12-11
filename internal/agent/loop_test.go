package agent

import (
	"clicky/internal/llm"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// ---- fakes ----

// fakeModel returns one preset reply per call and records every request.
type fakeModel struct {
	mu       sync.Mutex
	replies  []fakeReply
	requests []llm.Request
}

type fakeReply struct {
	resp llm.Response
	err  error
}

func (m *fakeModel) Name() string { return "fake" }

func (m *fakeModel) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := len(m.requests)
	m.requests = append(m.requests, req)
	if i >= len(m.replies) {
		return llm.Response{}, errors.New("fakeModel: no more replies")
	}
	return m.replies[i].resp, m.replies[i].err
}

func (m *fakeModel) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.requests)
}

// fakeObserver returns fixed text or an error.
type fakeObserver struct {
	text string
	err  error
}

func (o fakeObserver) Observe(context.Context) (string, error) { return o.text, o.err }

// echoTool is a fake read-only action tool. The executor really runs it
// (Chat only decides), so it returns the "reply" field of its input and
// counts its calls. A reply starting with "error:" is a failed action.
// only needs to exist in Agent.Tools.
type echoTool struct{ calls atomic.Int32 }

func (*echoTool) Name() string            { return "echo" }
func (*echoTool) Description() string     { return "echo" }
func (*echoTool) IsReadOnly() bool        { return true }
func (*echoTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (t *echoTool) Call(_ context.Context, input json.RawMessage) (string, error) {
	t.calls.Add(1)
	return stringArg(input, "reply"), nil
}

// ---- reply builders ----

// toolReply: "the model picked these tools". No ToolResults: with
// DecideOnly, Chat runs nothing, the executor does.
func toolReply(calls ...callResult) fakeReply {
	var r llm.Response
	r.StopReason = "tool_calls"
	r.Message.Role = llm.RoleAssistant
	for i, c := range calls {
		id := string(rune('a' + i))
		r.Message.ToolCalls = append(r.Message.ToolCalls, llm.ToolCall{ID: id, Name: c.name, Input: json.RawMessage(c.input)})
	}
	return fakeReply{resp: r}
}

type callResult struct{ name, input, result string }

// echo: the model picks echo, and the tool will return `result` when run.
func echo(result string) callResult {
	return callResult{"echo", `{"msg":"hi","reply":"` + result + `"}`, result}
}
func finishCall(answer string) callResult {
	return callResult{finishToolName, `{"answer":"` + answer + `"}`, "ok"}
}
func giveUpCall(reason string) callResult {
	return callResult{giveUpToolName, `{"reason":"` + reason + `"}`, "ok"}
}

func textReply(text, stop string) fakeReply {
	return fakeReply{resp: llm.Response{
		Message:    llm.Message{Role: llm.RoleAssistant, Content: text},
		StopReason: stop,
	}}
}

// newAgent wires a fake model + observer and records snapshots.
func newAgent(maxSteps int, replies ...fakeReply) (*Agent, *fakeModel, *[]Snapshot) {
	m := &fakeModel{replies: replies}
	var snaps []Snapshot
	a := &Agent{
		Model:    m,
		Tools:    []llm.Tool{&echoTool{}},
		MaxSteps: maxSteps,
		Observer: fakeObserver{text: "go.mod\nmain.go"},
		OnStep:   func(s Snapshot) { snaps = append(snaps, s) },
	}
	return a, m, &snaps
}

func userMessage(t *testing.T, req llm.Request) string {
	t.Helper()
	if len(req.Messages) != 1 {
		t.Fatalf("want exactly 1 message, got %d", len(req.Messages))
	}
	if req.Messages[0].Role != llm.RoleUser {
		t.Fatalf("want user role, got %q", req.Messages[0].Role)
	}
	return req.Messages[0].Content
}

func wantOutcome(t *testing.T, got Outcome, ok bool, reason Reason, steps int) {
	t.Helper()
	if got.OK != ok || got.Reason != reason || got.Steps != steps {
		t.Fatalf("got %+v, want OK=%v Reason=%q Steps=%d", got, ok, reason, steps)
	}
}

// ---- tests ----

func TestRun_FinishOnFirstStep(t *testing.T) {
	a, m, _ := newAgent(0, toolReply(finishCall("42")))
	out := a.Run(context.Background(), "answer")

	wantOutcome(t, out, true, ReasonNone, 0)
	if out.Message != "42" {
		t.Errorf("message = %q, want 42", out.Message)
	}
	if m.calls() != 1 {
		t.Errorf("model called %d times, want 1", m.calls())
	}
}

func TestRun_FinishEmptyAnswerFallback(t *testing.T) {
	a, _, _ := newAgent(0, toolReply(callResult{finishToolName, `{}`, "ok"}))
	out := a.Run(context.Background(), "t")
	wantOutcome(t, out, true, ReasonNone, 0)
	if out.Message == "" {
		t.Error("want a fallback message, got empty")
	}
}

func TestRun_ActThenFinish(t *testing.T) {
	a, m, _ := newAgent(0, toolReply(echo("pong")), toolReply(finishCall("done")))
	out := a.Run(context.Background(), "ping it")

	wantOutcome(t, out, true, ReasonNone, 1)

	second := userMessage(t, m.requests[1])
	if !strings.Contains(second, `echo({"msg":"hi","reply":"pong"})`) || !strings.Contains(second, "pong") {
		t.Errorf("2nd prompt missing action/result under ALREADY DONE:\n%s", second)
	}
	if !strings.Contains(second, "STEP: 2") {
		t.Errorf("2nd prompt should be STEP 2:\n%s", second)
	}
}

func TestRun_StatelessAndPromptShape(t *testing.T) {
	a, m, _ := newAgent(0, toolReply(echo("pong")), toolReply(finishCall("done")))
	a.Run(context.Background(), "the task")

	if m.calls() != 2 {
		t.Fatalf("model called %d times, want 2", m.calls())
	}
	for i, req := range m.requests {
		msg := userMessage(t, req) // exactly 1 user message every step
		if req.System == "" {
			t.Errorf("request %d: empty system prompt", i)
		}
		if req.System != m.requests[0].System {
			t.Errorf("request %d: system prompt changed between steps", i)
		}
		for _, want := range []string{"TASK:\nthe task", "ALREADY DONE:", "FOLDER:\ngo.mod"} {
			if !strings.Contains(msg, want) {
				t.Errorf("request %d missing %q:\n%s", i, want, msg)
			}
		}
		names := map[string]bool{}
		for _, tl := range req.Tools {
			names[tl.Name()] = true
		}
		if !names["echo"] || !names[finishToolName] || !names[giveUpToolName] {
			t.Errorf("request %d tools = %v, want echo+finish+give_up", i, names)
		}
	}
	if !strings.Contains(userMessage(t, m.requests[0]), "nothing yet") {
		t.Error("first prompt should say 'nothing yet'")
	}
}

func TestRun_DoesNotMutateAgentTools(t *testing.T) {
	a, _, _ := newAgent(0, toolReply(finishCall("x")))
	a.Run(context.Background(), "t")
	if len(a.Tools) != 1 {
		t.Errorf("Agent.Tools changed: len %d, want 1", len(a.Tools))
	}
}

func TestRun_GiveUp(t *testing.T) {
	a, _, _ := newAgent(0, toolReply(giveUpCall("no file")))
	out := a.Run(context.Background(), "t")
	wantOutcome(t, out, false, ReasonGaveUp, 0)
	if out.Message != "no file" {
		t.Errorf("message = %q, want 'no file'", out.Message)
	}
}

func TestRun_NoToolCall(t *testing.T) {
	a, _, _ := newAgent(0, textReply("I think the answer is 42", "stop"))
	wantOutcome(t, a.Run(context.Background(), "t"), false, ReasonNoAction, 0)
}

func TestRun_TwoToolCalls(t *testing.T) {
	a, _, _ := newAgent(0, toolReply(echo("a"), echo("b")))
	wantOutcome(t, a.Run(context.Background(), "t"), false, ReasonNoAction, 0)
	// Deciding and acting are split: a rejected decision runs NOTHING.
	if n := a.Tools[0].(*echoTool).calls.Load(); n != 0 {
		t.Errorf("echo ran %d times; a rejected decision must not act", n)
	}
}

func TestRun_ToolRunsOncePerAction(t *testing.T) {
	a, _, _ := newAgent(0, toolReply(echo("1")), toolReply(echo("2")), toolReply(finishCall("ok")))
	a.Run(context.Background(), "t")
	if n := a.Tools[0].(*echoTool).calls.Load(); n != 2 {
		t.Errorf("echo ran %d times, want 2", n)
	}
}

func TestRun_AsksForDecideOnly(t *testing.T) {
	a, m, _ := newAgent(0, toolReply(echo("1")), toolReply(finishCall("ok")))
	a.Run(context.Background(), "t")
	for i, req := range m.requests {
		if !req.DecideOnly {
			t.Errorf("request %d: DecideOnly not set, Chat would run the tool too", i)
		}
	}
}

func TestRun_WriteThatChangesNothingFails(t *testing.T) {
	a, _, _ := newAgent(0, toolReply(callResult{"write", `{}`, ""}), toolReply(finishCall("never")))
	a.Tools = []llm.Tool{&writeTool{}}
	a.Signer = &fakeSigner{sigs: []string{"same", "same"}}
	out := a.Run(context.Background(), "t")
	wantOutcome(t, out, false, ReasonActionFailed, 0)
	if !strings.Contains(out.Message, string(ActionStateUnchanged)) {
		t.Errorf("message %q should name state_unchanged", out.Message)
	}
}

func TestRun_WriteThatChangesSucceeds(t *testing.T) {
	a, _, _ := newAgent(0, toolReply(callResult{"write", `{}`, ""}), toolReply(finishCall("ok")))
	a.Tools = []llm.Tool{&writeTool{}}
	a.Signer = &fakeSigner{sigs: []string{"before", "after"}}
	wantOutcome(t, a.Run(context.Background(), "t"), true, ReasonNone, 1)
}

func TestRun_CancelDuringActionIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, _, _ := newAgent(0, toolReply(callResult{"cancel_me", `{}`, ""}), toolReply(finishCall("never")))
	a.Tools = []llm.Tool{cancellingTool{cancel}}
	out := a.Run(ctx, "t")
	wantOutcome(t, out, false, ReasonCancelled, 0)
}

func TestRun_BudgetWithFinalPass(t *testing.T) {
	a, m, _ := newAgent(2, toolReply(echo("1")), toolReply(echo("2")), toolReply(finishCall("ok")))
	out := a.Run(context.Background(), "t")
	wantOutcome(t, out, true, ReasonNone, 2)
	if m.calls() != 3 {
		t.Errorf("model called %d times, want 3", m.calls())
	}
}

func TestRun_BudgetExceeded(t *testing.T) {
	a, m, _ := newAgent(2, toolReply(echo("1")), toolReply(echo("2")), toolReply(echo("3")))
	out := a.Run(context.Background(), "t")
	wantOutcome(t, out, false, ReasonStepBudget, 2)
	if m.calls() != 3 {
		t.Errorf("model called %d times, want 3", m.calls())
	}
}

func TestRun_DefaultBudgetIs12(t *testing.T) {
	var replies []fakeReply
	for range 20 {
		replies = append(replies, toolReply(echo("x")))
	}
	a, m, _ := newAgent(0, replies...)
	out := a.Run(context.Background(), "t")
	wantOutcome(t, out, false, ReasonStepBudget, 12)
	if m.calls() != 13 {
		t.Errorf("model called %d times, want 13", m.calls())
	}
}

func TestRun_ActionFailed(t *testing.T) {
	a, m, _ := newAgent(0, toolReply(echo("error: boom")), toolReply(finishCall("never")))
	out := a.Run(context.Background(), "t")
	wantOutcome(t, out, false, ReasonActionFailed, 0)
	if !strings.Contains(out.Message, "boom") {
		t.Errorf("message %q should mention the error", out.Message)
	}
	if m.calls() != 1 {
		t.Errorf("should stop at first failure; model called %d times", m.calls())
	}
}

func TestRun_FailedActionNotInHistory(t *testing.T) {
	// one good action, then a failure: Steps counts only the good one.
	a, _, _ := newAgent(0, toolReply(echo("fine")), toolReply(echo("error: nope")))
	wantOutcome(t, a.Run(context.Background(), "t"), false, ReasonActionFailed, 1)
}

func TestRun_Truncated(t *testing.T) {
	a, _, _ := newAgent(0, textReply("...", "length"))
	wantOutcome(t, a.Run(context.Background(), "t"), false, ReasonTruncated, 0)
}

func TestRun_Filtered(t *testing.T) {
	a, _, _ := newAgent(0, textReply("", "content_filter"))
	wantOutcome(t, a.Run(context.Background(), "t"), false, ReasonFiltered, 0)
}

func TestRun_ModelError(t *testing.T) {
	a, _, _ := newAgent(0, fakeReply{err: errors.New("503")})
	wantOutcome(t, a.Run(context.Background(), "t"), false, ReasonModelError, 0)
}

func TestRun_ObserveFailed(t *testing.T) {
	a, m, _ := newAgent(0, toolReply(finishCall("x")))
	a.Observer = fakeObserver{err: errors.New("permission denied")}
	wantOutcome(t, a.Run(context.Background(), "t"), false, ReasonObserveFailed, 0)
	if m.calls() != 0 {
		t.Errorf("model should not be called; called %d times", m.calls())
	}
}

func TestRun_CancelledBeforeStart(t *testing.T) {
	a, m, _ := newAgent(0, toolReply(finishCall("x")))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	out := a.Run(ctx, "t")
	wantOutcome(t, out, false, ReasonCancelled, 0)
	if out.Message != "Stopped." {
		t.Errorf("message = %q, want 'Stopped.'", out.Message)
	}
	if m.calls() != 0 {
		t.Errorf("model should not be called; called %d times", m.calls())
	}
}

// cancellingModel cancels the context during the call and returns an error,
// like a stream cut by Ctrl+C. The error must be reported as cancelled.
type cancellingModel struct{ cancel context.CancelFunc }

func (cancellingModel) Name() string { return "cancelling" }
func (m cancellingModel) Chat(ctx context.Context, _ llm.Request) (llm.Response, error) {
	m.cancel()
	return llm.Response{}, ctx.Err()
}

func TestRun_ErrorDuringCancelIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &Agent{Model: cancellingModel{cancel}, Observer: fakeObserver{text: "x"}}
	wantOutcome(t, a.Run(ctx, "t"), false, ReasonCancelled, 0)
}

func TestRun_NilOnStepDoesNotPanic(t *testing.T) {
	a, _, _ := newAgent(0, toolReply(echo("x")), toolReply(finishCall("ok")))
	a.OnStep = nil
	wantOutcome(t, a.Run(context.Background(), "t"), true, ReasonNone, 1)
}

func TestRun_Snapshots(t *testing.T) {
	a, _, snaps := newAgent(0, toolReply(echo("pong")), toolReply(finishCall("all good")))
	out := a.Run(context.Background(), "t")

	s := *snaps
	if len(s) == 0 {
		t.Fatal("no snapshots")
	}
	last := s[len(s)-1]
	if !last.Finished || last.Note != out.Message {
		t.Errorf("last snapshot = %+v, want Finished with Note %q", last, out.Message)
	}
	for _, snap := range s[:len(s)-1] {
		if snap.Finished {
			t.Errorf("only the last snapshot may be Finished: %+v", snap)
		}
	}
	var sawAction bool
	for _, snap := range s {
		if snap.Action == `echo({"msg":"hi","reply":"pong"})` {
			sawAction = true
		}
	}
	if !sawAction {
		t.Errorf("no snapshot carried the echo action: %+v", s)
	}
}

func TestRun_FinalSnapshotOnEveryExit(t *testing.T) {
	cases := map[string]fakeReply{
		"give_up":  toolReply(giveUpCall("nope")),
		"no_tool":  textReply("hi", "stop"),
		"model":    {err: errors.New("x")},
		"truncate": textReply("", "length"),
	}
	for name, r := range cases {
		t.Run(name, func(t *testing.T) {
			a, _, snaps := newAgent(0, r)
			out := a.Run(context.Background(), "t")
			s := *snaps
			if len(s) == 0 || !s[len(s)-1].Finished || s[len(s)-1].Note != out.Message {
				t.Errorf("last snapshot doesn't match outcome %+v: %+v", out, s)
			}
		})
	}
}
