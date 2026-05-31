package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/threadkeep/threadkeep/internal/config"
)

type OpenAICompatible struct {
	baseURL                string
	apiKey                 string
	defaultChatModel       string
	defaultStructuredModel string
	defaultEmbeddingModel  string
	client                 *http.Client
	mu                     sync.Mutex
	usage                  Usage
}

var _ Provider = (*OpenAICompatible)(nil)

type ModelList struct {
	Models []string
}

func NewOpenAICompatible(cfg config.LLMConfig) (*OpenAICompatible, error) {
	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("llm base url is required")
	}
	parsed, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse llm base url: %w", err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("llm base url must include scheme and host")
	}

	return &OpenAICompatible{
		baseURL:                strings.TrimRight(cfg.BaseURL, "/"),
		apiKey:                 cfg.APIKey,
		defaultChatModel:       cfg.ChatModel,
		defaultStructuredModel: cfg.StructuredModel,
		defaultEmbeddingModel:  cfg.EmbeddingModel,
		client:                 &http.Client{},
	}, nil
}

func (c *OpenAICompatible) Usage() Usage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.usage
}

func (c *OpenAICompatible) Complete(ctx context.Context, req CompleteRequest) (CompleteResponse, error) {
	messages := messagesFromRequest(req)
	if len(messages) == 0 {
		return CompleteResponse{}, fmt.Errorf("complete request requires messages or prompt")
	}
	model := modelOrDefault(req.Model, c.defaultChatModel)
	if model == "" {
		return CompleteResponse{}, fmt.Errorf("complete request model is required")
	}

	payload := c.chatCompletionPayload(model, messages, req)

	var body chatCompletionResponse
	raw, err := c.doJSON(ctx, http.MethodPost, chatCompletionsPathForBaseURL(c.baseURL), payload, &body, req.MaxRetries, req.Timeout)
	if err != nil {
		return CompleteResponse{}, err
	}
	if len(body.Choices) == 0 {
		return CompleteResponse{}, fmt.Errorf("chat completion response contained no choices")
	}
	usage := usageFromOpenAI(body.Usage)
	c.recordUsage(usage)
	return CompleteResponse{
		Text:  body.Choices[0].Message.Content,
		Model: body.Model,
		Usage: usage,
		Raw:   raw,
	}, nil
}

func (c *OpenAICompatible) chatCompletionPayload(model string, messages []Message, req CompleteRequest) chatCompletionPayload {
	payload := chatCompletionPayload{
		Model:    model,
		Messages: openAIMessages(messages),
	}
	mode := chatCompletionParameterModeForBaseURL(c.baseURL)
	if req.Temperature != nil && mode == chatCompletionLocalParameters {
		payload.Temperature = req.Temperature
	}
	if req.MaxTokens > 0 {
		if mode == chatCompletionOpenAIParameters {
			payload.MaxCompletionTokens = req.MaxTokens
		} else {
			payload.MaxTokens = req.MaxTokens
		}
	}
	if req.JSONMode {
		payload.ResponseFormat = map[string]string{"type": "json_object"}
	}
	if shouldDisableDeepSeekThinking(c.baseURL, model) {
		payload.Thinking = &deepSeekThinking{Type: "disabled"}
	}
	return payload
}

func (c *OpenAICompatible) CompleteStructured(ctx context.Context, req StructuredRequest) (StructuredResponse, error) {
	maxRetries := req.MaxRetries
	if maxRetries == 0 {
		maxRetries = req.CompleteRequest.MaxRetries
	}
	if maxRetries == 0 {
		maxRetries = 2
	}

	messages := append([]Message(nil), messagesFromRequest(req.CompleteRequest)...)
	messages = prependStructuredInstruction(messages, req.SchemaName, req.Schema)
	if req.Model == "" {
		req.Model = modelOrDefault(c.defaultStructuredModel, c.defaultChatModel)
	}

	var usage Usage
	var lastText string
	var lastRaw json.RawMessage
	var lastErr error
	for attempt := 1; attempt <= maxRetries+1; attempt++ {
		completeReq := req.CompleteRequest
		completeReq.Messages = messages
		completeReq.Prompt = ""
		completeReq.JSONMode = attempt == 1
		completeReq.MaxRetries = 1
		resp, err := c.Complete(ctx, completeReq)
		if err != nil {
			lastErr = err
			messages = append(messages, Message{Role: RoleUser, Content: "Return valid JSON only. Do not include prose or markdown fences."})
			continue
		}
		usage.Add(resp.Usage)
		lastText = resp.Text
		lastRaw = resp.Raw
		parsed, err := parseStructuredJSON(resp.Text)
		if err == nil {
			return StructuredResponse{
				JSON:     parsed,
				Text:     resp.Text,
				Model:    resp.Model,
				Usage:    usage,
				Attempts: attempt,
				Raw:      resp.Raw,
			}, nil
		}
		lastErr = err
		messages = append(messages,
			Message{Role: RoleAssistant, Content: resp.Text},
			Message{Role: RoleUser, Content: "The previous response was not valid JSON: " + err.Error() + ". Return corrected valid JSON only."},
		)
	}
	return StructuredResponse{Text: lastText, Usage: usage, Attempts: maxRetries + 1, Raw: lastRaw}, fmt.Errorf("structured completion did not produce valid JSON: %w", lastErr)
}

func (c *OpenAICompatible) Embed(ctx context.Context, req EmbedRequest) (EmbedResponse, error) {
	if chatCompletionAPIProfileForBaseURL(c.baseURL) == chatCompletionDeepSeekAPI {
		return EmbedResponse{}, fmt.Errorf("DeepSeek API does not provide an OpenAI-compatible embeddings endpoint")
	}
	if strings.TrimSpace(req.Text) == "" {
		return EmbedResponse{}, fmt.Errorf("embed request text is required")
	}
	model := modelOrDefault(req.Model, c.defaultEmbeddingModel)
	if model == "" {
		return EmbedResponse{}, fmt.Errorf("embed request model is required")
	}
	payload := embeddingPayload{
		Model: model,
		Input: req.Text,
	}
	var body embeddingResponse
	raw, err := c.doJSON(ctx, http.MethodPost, "/v1/embeddings", payload, &body, req.MaxRetries, req.Timeout)
	if err != nil {
		return EmbedResponse{}, err
	}
	if len(body.Data) == 0 {
		return EmbedResponse{}, fmt.Errorf("embedding response contained no vectors")
	}
	vector := make([]float32, len(body.Data[0].Embedding))
	for i, value := range body.Data[0].Embedding {
		vector[i] = float32(value)
	}
	usage := usageFromOpenAI(body.Usage)
	c.recordUsage(usage)
	return EmbedResponse{
		Vector: vector,
		Model:  body.Model,
		Usage:  usage,
		Raw:    raw,
	}, nil
}

func (c *OpenAICompatible) ListModels(ctx context.Context) (ModelList, error) {
	req, err := c.newRequest(ctx, http.MethodGet, modelsPathForBaseURL(c.baseURL), nil)
	if err != nil {
		return ModelList{}, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return ModelList{}, fmt.Errorf("request models: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ModelList{}, fmt.Errorf("models endpoint returned %s", resp.Status)
	}

	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return ModelList{}, fmt.Errorf("decode models response: %w", err)
	}

	models := make([]string, 0, len(body.Data))
	for _, model := range body.Data {
		if model.ID != "" {
			models = append(models, model.ID)
		}
	}
	return ModelList{Models: models}, nil
}

func (c *OpenAICompatible) doJSON(ctx context.Context, method string, path string, payload any, out any, maxRetries int, timeout time.Duration) (json.RawMessage, error) {
	if maxRetries == 0 {
		maxRetries = 2
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		raw, err := c.doJSONOnce(ctx, method, path, payload, out)
		if err == nil {
			return raw, nil
		}
		lastErr = err
		if !retryableError(err) || attempt == maxRetries {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 100 * time.Millisecond):
		}
	}
	return nil, lastErr
}

func (c *OpenAICompatible) doJSONOnce(ctx context.Context, method string, path string, payload any, out any) (json.RawMessage, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode request body: %w", err)
		}
		body = bytes.NewReader(data)
	}
	req, err := c.newRequest(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, retryable{err: fmt.Errorf("request %s: %w", path, err)}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := fmt.Errorf("%s returned %s: %s", path, resp.Status, strings.TrimSpace(string(data)))
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			return nil, retryable{err: err}
		}
		return nil, err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return nil, fmt.Errorf("decode %s response: %w", path, err)
	}
	return data, nil
}

func (c *OpenAICompatible) newRequest(ctx context.Context, method string, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, fmt.Errorf("build %s request: %w", path, err)
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	return req, nil
}

func (c *OpenAICompatible) recordUsage(usage Usage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.usage.Add(usage)
}

func openAIMessages(messages []Message) []openAIMessage {
	out := make([]openAIMessage, 0, len(messages))
	for _, message := range messages {
		out = append(out, openAIMessage{
			Role:    string(message.Role),
			Content: message.Content,
		})
	}
	return out
}

func prependStructuredInstruction(messages []Message, schemaName string, schema json.RawMessage) []Message {
	instruction := "Return a single valid JSON object. Do not include markdown fences or explanatory prose."
	if len(schema) > 0 {
		name := schemaName
		if name == "" {
			name = "response"
		}
		instruction += "\nThe JSON object must satisfy this JSON Schema named " + name + ":\n" + string(schema)
	}
	return append([]Message{{Role: RoleSystem, Content: instruction}}, messages...)
}

type chatCompletionParameterMode int

const (
	chatCompletionLocalParameters chatCompletionParameterMode = iota
	chatCompletionOpenAIParameters
)

type chatCompletionAPIProfile int

const (
	chatCompletionLocalAPI chatCompletionAPIProfile = iota
	chatCompletionOpenAIAPI
	chatCompletionDeepSeekAPI
)

func chatCompletionParameterModeForBaseURL(raw string) chatCompletionParameterMode {
	if chatCompletionAPIProfileForBaseURL(raw) == chatCompletionOpenAIAPI {
		return chatCompletionOpenAIParameters
	}
	return chatCompletionLocalParameters
}

func chatCompletionAPIProfileForBaseURL(raw string) chatCompletionAPIProfile {
	parsed, err := url.Parse(raw)
	if err != nil {
		return chatCompletionLocalAPI
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "api.deepseek.com" {
		return chatCompletionDeepSeekAPI
	}
	if strings.Contains(host, "openai") {
		return chatCompletionOpenAIAPI
	}
	return chatCompletionLocalAPI
}

func chatCompletionsPathForBaseURL(raw string) string {
	if chatCompletionAPIProfileForBaseURL(raw) == chatCompletionDeepSeekAPI {
		return "/chat/completions"
	}
	return "/v1/chat/completions"
}

func modelsPathForBaseURL(raw string) string {
	if chatCompletionAPIProfileForBaseURL(raw) == chatCompletionDeepSeekAPI {
		return "/models"
	}
	return "/v1/models"
}

func shouldDisableDeepSeekThinking(baseURL string, model string) bool {
	if chatCompletionAPIProfileForBaseURL(baseURL) != chatCompletionDeepSeekAPI {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "deepseek-v4-flash", "deepseek-v4-pro":
		return true
	default:
		return false
	}
}

type chatCompletionPayload struct {
	Model               string            `json:"model"`
	Messages            []openAIMessage   `json:"messages"`
	Temperature         *float64          `json:"temperature,omitempty"`
	MaxTokens           int               `json:"max_tokens,omitempty"`
	MaxCompletionTokens int               `json:"max_completion_tokens,omitempty"`
	ResponseFormat      any               `json:"response_format,omitempty"`
	Thinking            *deepSeekThinking `json:"thinking,omitempty"`
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type deepSeekThinking struct {
	Type string `json:"type"`
}

type chatCompletionResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message openAIMessage `json:"message"`
	} `json:"choices"`
	Usage openAIUsage `json:"usage"`
}

type embeddingPayload struct {
	Model string `json:"model"`
	Input string `json:"input"`
}

type embeddingResponse struct {
	Model string `json:"model"`
	Data  []struct {
		Embedding []float64 `json:"embedding"`
	} `json:"data"`
	Usage openAIUsage `json:"usage"`
}

type openAIUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

func usageFromOpenAI(usage openAIUsage) Usage {
	return Usage{
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		TotalTokens:      usage.TotalTokens,
		Requests:         1,
	}
}

type retryable struct {
	err error
}

func (e retryable) Error() string {
	return e.err.Error()
}

func (e retryable) Unwrap() error {
	return e.err
}

func retryableError(err error) bool {
	_, ok := err.(retryable)
	return ok
}
