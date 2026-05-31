package ingest

import (
	"fmt"
	"strings"

	"github.com/threadkeep/threadkeep/internal/llm"
)

func renderIngestPrompt(name string, data any) (string, error) {
	source, err := embeddedPrompts.ReadFile("prompts/" + name)
	if err != nil {
		return "", fmt.Errorf("read ingest prompt %q: %w", name, err)
	}
	rendered, err := llm.RenderTemplate(name, string(source), data)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(rendered), nil
}
