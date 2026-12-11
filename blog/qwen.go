package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"clicky/internal/llm"

	"github.com/sashabaranov/go-openai"
)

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

// Chat streams one model turn and returns the text plus the tool calls the
// model picked. It runs no tools: the caller decides what to do with them.
func (q *Qwen) Chat(ctx context.Context, req llm.Request) (llm.Response, error) {
	stream, err := q.client.CreateChatCompletionStream(ctx, openai.ChatCompletionRequest{
		Model:    q.model,
		Messages: toOpenAIMessages(req.System, req.Messages),
		Tools:    toOpenAITools(req.Tools),
		Stream:   true,
	})
	if err != nil {
		return llm.Response{}, err
	}
	defer stream.Close()

	var (
		text   strings.Builder
		finish openai.FinishReason
		calls  []openai.ToolCall
	)

	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return llm.Response{}, err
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

		// Tool calls arrive in pieces. Each piece says which call it
		// belongs to (tc.Index); glue the pieces back together.
		for _, tc := range c.Delta.ToolCalls {
			n := len(calls)
			if tc.Index != nil {
				n = *tc.Index
			}
			for len(calls) <= n {
				calls = append(calls, openai.ToolCall{})
			}

			call := &calls[n]
			if tc.ID != "" {
				call.ID = tc.ID
			}
			if tc.Function.Name != "" {
				call.Function.Name = tc.Function.Name
			}
			call.Function.Arguments += tc.Function.Arguments
		}
	}

	msg := llm.Message{Role: llm.RoleAssistant, Content: text.String()}
	for _, c := range calls {
		msg.ToolCalls = append(msg.ToolCalls, toToolCall(c))
	}
	return llm.Response{Message: msg, StopReason: string(finish)}, nil
}

func toToolCall(c openai.ToolCall) llm.ToolCall {
	args := c.Function.Arguments
	if args == "" {
		args = "{}"
	}
	return llm.ToolCall{
		ID:    c.ID,
		Name:  c.Function.Name,
		Input: json.RawMessage(args),
	}
}

func toOpenAIMessages(system string, msgs []llm.Message) []openai.ChatCompletionMessage {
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

func toOpenAITools(tools []llm.Tool) []openai.Tool {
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
