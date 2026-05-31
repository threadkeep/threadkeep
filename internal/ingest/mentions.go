package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/threadkeep/threadkeep/internal/llm"
)

type MentionExtractor struct {
	Provider llm.Provider
	Model    string
}

type MentionExtractionRequest struct {
	SchemaPrompt   string
	CampaignName   string
	CampaignSystem string
	SessionName    string
	SessionText    string
}

type MentionExtractionResult struct {
	Mentions      []Mention `json:"mentions"`
	IgnoredOrMeta []string  `json:"ignored_or_meta"`
}

type Mention struct {
	Text      string `json:"text"`
	RoughType string `json:"rough_type"`
	Context   string `json:"context"`
}

type MentionExtractionResponse struct {
	Result MentionExtractionResult
	Model  string
	Usage  llm.Usage
	Raw    json.RawMessage
}

type mentionPromptData struct {
	SchemaPrompt   string
	CampaignName   string
	CampaignSystem string
	SessionName    string
	SessionText    string
}

var mentionExtractionSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["mentions", "ignored_or_meta"],
  "properties": {
    "mentions": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["text", "rough_type", "context"],
        "properties": {
          "text": {
            "type": "string",
            "description": "The exact entity, place, faction, item, lore concept, date, event, or named group text from the session notes."
          },
          "rough_type": {
            "type": "string",
            "description": "A rough type guess such as npc, pc, location, faction, item, plot_thread, session, lore_concept, event, date, group, npc?, or location|event."
          },
          "context": {
            "type": "string",
            "description": "Short reason this mention matters in the notes."
          }
        }
      }
    },
    "ignored_or_meta": {
      "type": "array",
      "items": {
        "type": "string"
      }
    }
  }
}`)

func (e MentionExtractor) Extract(ctx context.Context, req MentionExtractionRequest) (MentionExtractionResponse, error) {
	if e.Provider == nil {
		return MentionExtractionResponse{}, fmt.Errorf("mention extractor requires an LLM provider")
	}
	sessionText := strings.TrimSpace(req.SessionText)
	if sessionText == "" {
		return MentionExtractionResponse{}, fmt.Errorf("session notes are required")
	}
	data := mentionPromptData{
		SchemaPrompt:   strings.TrimSpace(req.SchemaPrompt),
		CampaignName:   strings.TrimSpace(req.CampaignName),
		CampaignSystem: strings.TrimSpace(req.CampaignSystem),
		SessionName:    strings.TrimSpace(req.SessionName),
		SessionText:    sessionText,
	}
	systemPrompt, err := renderIngestPrompt("mention_extraction_system.tmpl", data)
	if err != nil {
		return MentionExtractionResponse{}, err
	}
	userPrompt, err := renderIngestPrompt("mention_extraction_user.tmpl", data)
	if err != nil {
		return MentionExtractionResponse{}, err
	}

	resp, err := e.Provider.CompleteStructured(ctx, llm.StructuredRequest{
		CompleteRequest: llm.CompleteRequest{
			Model: e.Model,
			Messages: []llm.Message{
				{Role: llm.RoleSystem, Content: systemPrompt},
				{Role: llm.RoleUser, Content: userPrompt},
			},
			Temperature: floatPtr(0.1),
			MaxTokens:   6500,
			MaxRetries:  2,
			Timeout:     180 * time.Second,
		},
		SchemaName: "threadkeep_mention_extraction",
		Schema:     mentionExtractionSchema,
		MaxRetries: 2,
	})
	if err != nil {
		return MentionExtractionResponse{}, err
	}

	var result MentionExtractionResult
	if err := json.Unmarshal(resp.JSON, &result); err != nil {
		return MentionExtractionResponse{}, fmt.Errorf("decode mention extraction: %w", err)
	}
	result = normalizeMentionExtractionResult(result)
	return MentionExtractionResponse{
		Result: result,
		Model:  resp.Model,
		Usage:  resp.Usage,
		Raw:    resp.JSON,
	}, nil
}

func normalizeMentionExtractionResult(result MentionExtractionResult) MentionExtractionResult {
	mentions := make([]Mention, 0, len(result.Mentions))
	for _, mention := range result.Mentions {
		mention.Text = strings.TrimSpace(mention.Text)
		mention.RoughType = strings.TrimSpace(mention.RoughType)
		mention.Context = strings.TrimSpace(mention.Context)
		if mention.Text == "" {
			continue
		}
		mentions = append(mentions, mention)
	}
	meta := make([]string, 0, len(result.IgnoredOrMeta))
	for _, value := range result.IgnoredOrMeta {
		value = strings.TrimSpace(value)
		if value != "" {
			meta = append(meta, value)
		}
	}
	return MentionExtractionResult{Mentions: mentions, IgnoredOrMeta: meta}
}

func MarshalMentionExtractionResult(result MentionExtractionResult) (json.RawMessage, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("marshal mention extraction result: %w", err)
	}
	return data, nil
}

func UnmarshalMentionExtractionResult(data json.RawMessage) (MentionExtractionResult, error) {
	if len(data) == 0 {
		return MentionExtractionResult{}, nil
	}
	var result MentionExtractionResult
	if err := json.Unmarshal(data, &result); err != nil {
		return MentionExtractionResult{}, fmt.Errorf("decode mention extraction result: %w", err)
	}
	return normalizeMentionExtractionResult(result), nil
}

func floatPtr(value float64) *float64 {
	return &value
}
