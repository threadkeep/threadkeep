package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestOpenAICompatibleListModels(t *testing.T) {
	client := &OpenAICompatible{
		baseURL: "http://example.test",
		client: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/v1/models" {
					t.Fatalf("path = %q, want /v1/models", req.URL.Path)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Status:     "200 OK",
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"data":[{"id":"local-a"},{"id":"local-b"}]}`)),
				}, nil
			}),
		},
	}

	models, err := client.ListModels(context.Background())
	if err != nil {
		t.Fatalf("list models: %v", err)
	}
	if len(models.Models) != 2 || models.Models[0] != "local-a" || models.Models[1] != "local-b" {
		t.Fatalf("models = %#v", models.Models)
	}
}

func TestOpenAICompatibleComplete(t *testing.T) {
	client := &OpenAICompatible{
		baseURL:          "http://example.test",
		apiKey:           "test-key",
		defaultChatModel: "local-chat",
		client: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/v1/chat/completions" {
					t.Fatalf("path = %q, want /v1/chat/completions", req.URL.Path)
				}
				if got := req.Header.Get("Authorization"); got != "Bearer test-key" {
					t.Fatalf("auth header = %q", got)
				}
				var body map[string]any
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatalf("decode request: %v", err)
				}
				if body["model"] != "local-chat" {
					t.Fatalf("model = %v, want local-chat", body["model"])
				}
				if _, ok := body["response_format"].(map[string]any); !ok {
					t.Fatalf("response_format missing from request: %#v", body)
				}
				return jsonResponse(`{
					"model":"local-chat",
					"choices":[{"message":{"role":"assistant","content":"hello"}}],
					"usage":{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6}
				}`), nil
			}),
		},
	}

	resp, err := client.Complete(context.Background(), CompleteRequest{
		Prompt:   "say hello",
		JSONMode: true,
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if resp.Text != "hello" {
		t.Fatalf("text = %q, want hello", resp.Text)
	}
	if resp.Usage.TotalTokens != 6 || resp.Usage.Requests != 1 {
		t.Fatalf("usage = %#v", resp.Usage)
	}
	if got := client.Usage(); got.TotalTokens != 6 || got.Requests != 1 {
		t.Fatalf("client usage = %#v", got)
	}
}

func TestOpenAICompatibleCompleteStructuredRetriesUntilValidJSON(t *testing.T) {
	calls := 0
	client := &OpenAICompatible{
		baseURL:                "http://example.test",
		defaultStructuredModel: "local-structured",
		client: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Path != "/v1/chat/completions" {
					t.Fatalf("path = %q, want /v1/chat/completions", req.URL.Path)
				}
				if calls == 1 {
					return jsonResponse(`{
						"model":"local-chat",
						"choices":[{"message":{"role":"assistant","content":"not json"}}],
						"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}
					}`), nil
				}
				return jsonResponse("{\"model\":\"local-structured\",\"choices\":[{\"message\":{\"role\":\"assistant\",\"content\":\"```json\\n{\\\"ok\\\":true}\\n```\"}}],\"usage\":{\"prompt_tokens\":6,\"completion_tokens\":3,\"total_tokens\":9}}"), nil
			}),
		},
	}

	resp, err := client.CompleteStructured(context.Background(), StructuredRequest{
		CompleteRequest: CompleteRequest{
			Prompt: "return ok",
		},
		SchemaName: "ok_response",
		Schema:     json.RawMessage(`{"type":"object","required":["ok"]}`),
		MaxRetries: 2,
	})
	if err != nil {
		t.Fatalf("complete structured: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	if string(resp.JSON) != `{"ok":true}` {
		t.Fatalf("json = %s, want ok object", resp.JSON)
	}
	if resp.Attempts != 2 {
		t.Fatalf("attempts = %d, want 2", resp.Attempts)
	}
	if resp.Usage.TotalTokens != 16 || resp.Usage.Requests != 2 {
		t.Fatalf("usage = %#v", resp.Usage)
	}
}

func TestOpenAICompatibleEmbed(t *testing.T) {
	client := &OpenAICompatible{
		baseURL:               "http://example.test",
		defaultEmbeddingModel: "local-embed",
		client: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/v1/embeddings" {
					t.Fatalf("path = %q, want /v1/embeddings", req.URL.Path)
				}
				return jsonResponse(`{
					"model":"local-embed",
					"data":[{"embedding":[0.25,-0.5,1]}],
					"usage":{"prompt_tokens":3,"total_tokens":3}
				}`), nil
			}),
		},
	}

	resp, err := client.Embed(context.Background(), EmbedRequest{Text: "Bramwell"})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if len(resp.Vector) != 3 || resp.Vector[0] != 0.25 || resp.Vector[1] != -0.5 || resp.Vector[2] != 1 {
		t.Fatalf("vector = %#v", resp.Vector)
	}
	if resp.Usage.PromptTokens != 3 || resp.Usage.Requests != 1 {
		t.Fatalf("usage = %#v", resp.Usage)
	}
}

func TestRenderTemplateAndMockProvider(t *testing.T) {
	rendered, err := RenderTemplate("greeting", "Hello {{.Name}}", map[string]string{"Name": "Mira"})
	if err != nil {
		t.Fatalf("render template: %v", err)
	}
	if rendered != "Hello Mira" {
		t.Fatalf("rendered = %q", rendered)
	}

	mock := &MockProvider{
		StructuredResponses: []StructuredResponse{StructuredMockResponse(EchoOutput{Echo: "threadkeep"})},
	}
	echo, _, err := EchoStructured(context.Background(), mock, "mock-model", "threadkeep")
	if err != nil {
		t.Fatalf("echo structured: %v", err)
	}
	if echo.Echo != "threadkeep" {
		t.Fatalf("echo = %q", echo.Echo)
	}
	if len(mock.StructuredRequests) != 1 || mock.StructuredRequests[0].SchemaName != "threadkeep_echo" {
		t.Fatalf("structured requests = %#v", mock.StructuredRequests)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func jsonResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}
