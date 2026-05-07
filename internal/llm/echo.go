package llm

import (
	"context"
	"encoding/json"
	"fmt"
)

type EchoOutput struct {
	Echo string `json:"echo"`
}

func EchoStructured(ctx context.Context, provider Provider, model string, prompt string) (EchoOutput, StructuredResponse, error) {
	resp, err := provider.CompleteStructured(ctx, StructuredRequest{
		CompleteRequest: CompleteRequest{
			Model: model,
			Messages: []Message{
				{Role: RoleSystem, Content: "You are a JSON echo service. Return the user's message in the echo field."},
				{Role: RoleUser, Content: prompt},
			},
			Temperature: Float64Ptr(0),
			MaxTokens:   128,
		},
		SchemaName: "threadkeep_echo",
		Schema: json.RawMessage(`{
			"type": "object",
			"additionalProperties": false,
			"required": ["echo"],
			"properties": {
				"echo": {"type": "string"}
			}
		}`),
		MaxRetries: 2,
	})
	if err != nil {
		return EchoOutput{}, StructuredResponse{}, err
	}
	var out EchoOutput
	if err := json.Unmarshal(resp.JSON, &out); err != nil {
		return EchoOutput{}, resp, fmt.Errorf("decode echo response: %w", err)
	}
	return out, resp, nil
}

func Float64Ptr(value float64) *float64 {
	return &value
}
