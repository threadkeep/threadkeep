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
				if body["max_tokens"] != float64(128) || body["max_completion_tokens"] != nil || body["temperature"] != 0.1 {
					t.Fatalf("local token/temperature parameters = %#v", body)
				}
				return jsonResponse(`{
					"model":"local-chat",
					"choices":[{"message":{"role":"assistant","content":"hello"}}],
					"usage":{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6}
				}`), nil
			}),
		},
	}
	temperature := 0.1

	resp, err := client.Complete(context.Background(), CompleteRequest{
		Prompt:      "say hello",
		Temperature: &temperature,
		MaxTokens:   128,
		JSONMode:    true,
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

func TestOpenAICompatibleCompleteUsesOpenAIChatParametersForOpenAIHosts(t *testing.T) {
	client := &OpenAICompatible{
		baseURL:          "https://api.openai.com",
		defaultChatModel: "gpt-5.4-mini-2026-03-17",
		client: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/v1/chat/completions" {
					t.Fatalf("path = %q, want /v1/chat/completions", req.URL.Path)
				}
				var body map[string]any
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatalf("decode request: %v", err)
				}
				if body["max_tokens"] != nil || body["max_completion_tokens"] != float64(128) || body["temperature"] != nil {
					t.Fatalf("OpenAI token/temperature parameters = %#v", body)
				}
				return jsonResponse(`{
					"model":"gpt-5.4-mini-2026-03-17",
					"choices":[{"message":{"role":"assistant","content":"{\"ok\":true}"}}],
					"usage":{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6}
				}`), nil
			}),
		},
	}
	temperature := 0.1

	resp, err := client.Complete(context.Background(), CompleteRequest{
		Prompt:      "return ok",
		Temperature: &temperature,
		MaxTokens:   128,
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if resp.Text != `{"ok":true}` {
		t.Fatalf("text = %q", resp.Text)
	}
}

func TestOpenAICompatibleCompleteUsesDeepSeekParametersAndPaths(t *testing.T) {
	client := &OpenAICompatible{
		baseURL:          "https://api.deepseek.com",
		defaultChatModel: "deepseek-v4-flash",
		client: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/chat/completions" {
					t.Fatalf("path = %q, want /chat/completions", req.URL.Path)
				}
				var body map[string]any
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatalf("decode request: %v", err)
				}
				if body["max_tokens"] != float64(128) || body["max_completion_tokens"] != nil {
					t.Fatalf("DeepSeek token parameters = %#v", body)
				}
				thinking, ok := body["thinking"].(map[string]any)
				if !ok || thinking["type"] != "disabled" {
					t.Fatalf("DeepSeek thinking parameter = %#v", body["thinking"])
				}
				return jsonResponse(`{
					"model":"deepseek-v4-flash",
					"choices":[{"message":{"role":"assistant","content":"{\"ok\":true}"}}],
					"usage":{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6}
				}`), nil
			}),
		},
	}

	resp, err := client.Complete(context.Background(), CompleteRequest{
		Prompt:    "return ok",
		MaxTokens: 128,
		JSONMode:  true,
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if resp.Text != `{"ok":true}` {
		t.Fatalf("text = %q", resp.Text)
	}
}

func TestChatCompletionParameterModeForBaseURL(t *testing.T) {
	tests := []struct {
		baseURL string
		want    chatCompletionParameterMode
	}{
		{baseURL: "https://api.openai.com", want: chatCompletionOpenAIParameters},
		{baseURL: "https://example.openai.azure.com", want: chatCompletionOpenAIParameters},
		{baseURL: "https://api.deepseek.com", want: chatCompletionLocalParameters},
		{baseURL: "http://127.0.0.1:1234", want: chatCompletionLocalParameters},
		{baseURL: "http://localhost:11434", want: chatCompletionLocalParameters},
		{baseURL: "not a url", want: chatCompletionLocalParameters},
	}
	for _, tc := range tests {
		if got := chatCompletionParameterModeForBaseURL(tc.baseURL); got != tc.want {
			t.Fatalf("mode for %q = %v, want %v", tc.baseURL, got, tc.want)
		}
	}
}

func TestChatCompletionPathsForBaseURL(t *testing.T) {
	tests := []struct {
		baseURL  string
		chatPath string
		models   string
	}{
		{baseURL: "https://api.deepseek.com", chatPath: "/chat/completions", models: "/models"},
		{baseURL: "https://api.deepseek.com/beta", chatPath: "/chat/completions", models: "/models"},
		{baseURL: "https://api.openai.com", chatPath: "/v1/chat/completions", models: "/v1/models"},
		{baseURL: "http://127.0.0.1:1234", chatPath: "/v1/chat/completions", models: "/v1/models"},
	}
	for _, tc := range tests {
		if got := chatCompletionsPathForBaseURL(tc.baseURL); got != tc.chatPath {
			t.Fatalf("chat path for %q = %q, want %q", tc.baseURL, got, tc.chatPath)
		}
		if got := modelsPathForBaseURL(tc.baseURL); got != tc.models {
			t.Fatalf("models path for %q = %q, want %q", tc.baseURL, got, tc.models)
		}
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
