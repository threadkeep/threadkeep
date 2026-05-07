package llm

import (
	"context"
	"encoding/json"
	"time"
)

type Provider interface {
	Complete(context.Context, CompleteRequest) (CompleteResponse, error)
	CompleteStructured(context.Context, StructuredRequest) (StructuredResponse, error)
	Embed(context.Context, EmbedRequest) (EmbedResponse, error)
}

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type Message struct {
	Role    Role
	Content string
}

type CompleteRequest struct {
	Model       string
	Messages    []Message
	Prompt      string
	Temperature *float64
	MaxTokens   int
	JSONMode    bool
	MaxRetries  int
	Timeout     time.Duration
}

type CompleteResponse struct {
	Text  string
	Model string
	Usage Usage
	Raw   json.RawMessage
}

type StructuredRequest struct {
	CompleteRequest
	SchemaName string
	Schema     json.RawMessage
	MaxRetries int
}

type StructuredResponse struct {
	JSON     json.RawMessage
	Text     string
	Model    string
	Usage    Usage
	Attempts int
	Raw      json.RawMessage
}

type EmbedRequest struct {
	Model      string
	Text       string
	MaxRetries int
	Timeout    time.Duration
}

type EmbedResponse struct {
	Vector []float32
	Model  string
	Usage  Usage
	Raw    json.RawMessage
}

type Usage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	Requests         int
}

func (u *Usage) Add(other Usage) {
	u.PromptTokens += other.PromptTokens
	u.CompletionTokens += other.CompletionTokens
	u.TotalTokens += other.TotalTokens
	u.Requests += other.Requests
}

func messagesFromRequest(req CompleteRequest) []Message {
	if len(req.Messages) > 0 {
		return req.Messages
	}
	if req.Prompt == "" {
		return nil
	}
	return []Message{{Role: RoleUser, Content: req.Prompt}}
}

func modelOrDefault(model string, fallback string) string {
	if model != "" {
		return model
	}
	return fallback
}
