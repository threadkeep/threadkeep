package llm

import (
	"context"
	"encoding/json"
	"fmt"
)

type MockProvider struct {
	CompleteResponses   []CompleteResponse
	StructuredResponses []StructuredResponse
	EmbedResponses      []EmbedResponse
	CompleteRequests    []CompleteRequest
	StructuredRequests  []StructuredRequest
	EmbedRequests       []EmbedRequest
}

var _ Provider = (*MockProvider)(nil)

func (m *MockProvider) Complete(ctx context.Context, req CompleteRequest) (CompleteResponse, error) {
	m.CompleteRequests = append(m.CompleteRequests, req)
	if len(m.CompleteResponses) == 0 {
		return CompleteResponse{}, fmt.Errorf("mock complete response queue is empty")
	}
	resp := m.CompleteResponses[0]
	m.CompleteResponses = m.CompleteResponses[1:]
	return resp, nil
}

func (m *MockProvider) CompleteStructured(ctx context.Context, req StructuredRequest) (StructuredResponse, error) {
	m.StructuredRequests = append(m.StructuredRequests, req)
	if len(m.StructuredResponses) == 0 {
		return StructuredResponse{}, fmt.Errorf("mock structured response queue is empty")
	}
	resp := m.StructuredResponses[0]
	m.StructuredResponses = m.StructuredResponses[1:]
	return resp, nil
}

func (m *MockProvider) Embed(ctx context.Context, req EmbedRequest) (EmbedResponse, error) {
	m.EmbedRequests = append(m.EmbedRequests, req)
	if len(m.EmbedResponses) == 0 {
		return EmbedResponse{}, fmt.Errorf("mock embed response queue is empty")
	}
	resp := m.EmbedResponses[0]
	m.EmbedResponses = m.EmbedResponses[1:]
	return resp, nil
}

func StructuredMockResponse(value any) StructuredResponse {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return StructuredResponse{JSON: data, Text: string(data), Usage: Usage{Requests: 1}}
}
