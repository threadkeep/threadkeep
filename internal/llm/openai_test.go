package llm

import (
	"context"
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}
