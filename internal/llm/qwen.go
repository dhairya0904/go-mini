package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/sashabaranov/go-openai"
)

type pendingCall struct {
	call   openai.ToolCall
	result chan Message
}

func (p pendingCall) started() bool { return p.result != nil }

func (p *pendingCall) start(ctx context.Context, wg *sync.WaitGroup, tools []Tool) {
	ch := make(chan Message, 1)
	p.result = ch
	call := toToolCall(p.call)

	wg.Go(func() {
		ch <- executeTool(ctx, tools, call)
	})
}

// fail gives the call an error result without running the tool.
func (p *pendingCall) fail(reason string) {
	ch := make(chan Message, 1)
	p.result = ch
	ch <- Message{Role: RoleTool, ToolCallID: p.call.ID, Content: "error: " + reason}
}

type Qwen struct {
	client *openai.Client
	model  string
}

func NewQwen(baseURL, apiKey, model string) *Qwen {
	cfg := openai.DefaultConfig(apiKey)
	if baseURL != "" {
		cfg.BaseURL = baseURL
	}
	return &Qwen{client: openai.NewClientWithConfig(cfg), model: model}
}

func (q *Qwen) Name() string { return q.model }

func (q *Qwen) Chat(ctx context.Context, req Request) (Response, error) {
	stream, err := q.client.CreateChatCompletionStream(ctx, openai.ChatCompletionRequest{
		Model:    q.model,
		Messages: toOpenAIMessages(req.System, req.Messages),
		Tools:    toOpenAITools(req.Tools),
		Stream:   true,
	})
	if err != nil {
		return Response{}, err
	}
	defer stream.Close()

	var (
		text   strings.Builder
		finish openai.FinishReason
		calls  []pendingCall
	)

	// Tools get their own context so we can cancel them if the turn is cut
	// short (length/content filter) or the stream errors out.
	toolCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup

	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Response{}, err
		}
		if len(chunk.Choices) == 0 {
			continue
		}

		c := chunk.Choices[0]
		if d := c.Delta.Content; d != "" {
			text.WriteString(d)
			if req.OnText != nil {
				req.OnText(d)
			}
		}
		if c.FinishReason != "" {
			finish = c.FinishReason
		}

		//////// ------ Tool call ----------////////////
		for _, tc := range c.Delta.ToolCalls {
			// Each piece says which call it belongs to (tc.Index). Without
			// an index, treat it as a new call.
			n := len(calls)
			if tc.Index != nil {
				n = *tc.Index
			}
			// First piece of a new call: add empty slots up to n.
			for len(calls) <= n {
				calls = append(calls, pendingCall{})
			}

			p := &calls[n]
			call := &p.call
			if tc.ID != "" {
				call.ID = tc.ID
			}
			if tc.Function.Name != "" {
				call.Function.Name = tc.Function.Name
			}
			call.Function.Arguments += tc.Function.Arguments

			if !req.DecideOnly && !p.started() && call.Function.Name != "" && json.Valid([]byte(call.Function.Arguments)) {
				p.start(toolCtx, &wg, req.Tools)
			}
		}
	}

	msg := Message{Role: RoleAssistant, Content: text.String()}
	for _, p := range calls {
		msg.ToolCalls = append(msg.ToolCalls, toToolCall(p.call))
	}

	if finish == openai.FinishReasonLength || finish == openai.FinishReasonContentFilter {
		// Calls may be truncated: abandon any tools already running.
		cancel()
		wg.Wait()
		return Response{Message: msg, StopReason: string(finish)}, nil
	}

	// Decide only: hand back the calls, run nothing. The caller acts.
	if req.DecideOnly {
		return Response{Message: msg, StopReason: string(finish)}, nil
	}

	for n := range calls {
		p := &calls[n]
		if p.started() {
			continue
		}
		args := strings.TrimSpace(p.call.Function.Arguments)
		if args != "" && !json.Valid([]byte(args)) {
			p.fail("invalid tool arguments: " + p.call.Function.Arguments)
			continue
		}

		p.start(toolCtx, &wg, req.Tools)
	}

	out := make([]Message, len(calls))
	for n, p := range calls {
		out[n] = <-p.result
	}

	return Response{Message: msg, StopReason: string(finish), ToolResults: out}, nil
}

func toToolCall(c openai.ToolCall) ToolCall {
	args := c.Function.Arguments
	if args == "" {
		args = "{}"
	}

	return ToolCall{
		ID:    c.ID,
		Name:  c.Function.Name,
		Input: json.RawMessage(args),
	}
}

func toOpenAIMessages(system string, msgs []Message) []openai.ChatCompletionMessage {
	out := make([]openai.ChatCompletionMessage, 0, len(msgs)+1)
	if system != "" {
		out = append(out, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleSystem, Content: system})
	}
	for _, m := range msgs {
		om := openai.ChatCompletionMessage{
			Role:       string(m.Role),
			Content:    m.Content,
			ToolCallID: m.ToolCallID,
		}
		for _, tc := range m.ToolCalls {
			om.ToolCalls = append(om.ToolCalls, openai.ToolCall{
				ID:   tc.ID,
				Type: openai.ToolTypeFunction,
				Function: openai.FunctionCall{
					Name:      tc.Name,
					Arguments: string(tc.Input),
				},
			})
		}
		out = append(out, om)
	}
	return out
}

func toOpenAITools(tools []Tool) []openai.Tool {
	out := make([]openai.Tool, 0, len(tools))

	for _, t := range tools {
		out = append(out, openai.Tool{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        t.Name(),
				Description: t.Description(),
				Parameters:  t.Schema(),
			},
		})
	}
	return out
}
