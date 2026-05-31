package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/threadkeep/threadkeep/internal/llm"
)

type ContinuityChecker struct {
	Provider llm.Provider
	Model    string
}

type ContinuityCheckRequest struct {
	SchemaPrompt   string
	CampaignName   string
	CampaignSystem string
	SessionName    string
	SessionText    string
	Context        ContextAssemblyResult
	Proposals      DiffProposalResult
}

type ContinuityCheckResponse struct {
	Result ContinuityCheckResult
	Model  string
	Usage  llm.Usage
	Raw    json.RawMessage
}

type ContinuityCheckResult struct {
	Warnings            []ContinuityWarning `json:"warnings"`
	Contradictions      []ContinuityWarning `json:"contradictions"`
	MissingDependencies []ContinuityWarning `json:"missing_dependencies"`
}

type ContinuityWarning struct {
	ID               string   `json:"id"`
	Severity         string   `json:"severity"`
	Type             string   `json:"type"`
	Message          string   `json:"message"`
	RelatedEntities  []string `json:"related_entities"`
	RelatedProposals []string `json:"related_proposals"`
}

type continuityPromptData struct {
	SchemaPrompt   string
	CampaignName   string
	CampaignSystem string
	SessionName    string
	SessionText    string
	ContextJSON    string
	ProposalsJSON  string
}

var continuityCheckSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["warnings", "contradictions", "missing_dependencies"],
  "properties": {
    "warnings": {
      "type": "array",
      "items": {"$ref": "#/$defs/continuity_item"}
    },
    "contradictions": {
      "type": "array",
      "items": {"$ref": "#/$defs/continuity_item"}
    },
    "missing_dependencies": {
      "type": "array",
      "items": {"$ref": "#/$defs/continuity_item"}
    }
  },
  "$defs": {
    "continuity_item": {
      "type": "object",
      "additionalProperties": false,
      "required": ["id", "severity", "type", "message", "related_entities", "related_proposals"],
      "properties": {
        "id": {"type": "string"},
        "severity": {"type": "string", "description": "error, warn, or info"},
        "type": {"type": "string"},
        "message": {"type": "string"},
        "related_entities": {"type": "array", "items": {"type": "string"}},
        "related_proposals": {"type": "array", "items": {"type": "string"}}
      }
    }
  }
}`)

func (c ContinuityChecker) Check(ctx context.Context, req ContinuityCheckRequest) (ContinuityCheckResponse, error) {
	if c.Provider == nil {
		return ContinuityCheckResponse{}, fmt.Errorf("continuity checker requires an LLM provider")
	}
	sessionText := strings.TrimSpace(req.SessionText)
	if sessionText == "" {
		return ContinuityCheckResponse{}, fmt.Errorf("session notes are required")
	}
	if len(req.Proposals.Proposals) == 0 {
		return ContinuityCheckResponse{Result: ContinuityCheckResult{}}, nil
	}
	contextJSON, err := json.MarshalIndent(req.Context, "", "  ")
	if err != nil {
		return ContinuityCheckResponse{}, fmt.Errorf("marshal continuity context: %w", err)
	}
	proposalsJSON, err := json.MarshalIndent(req.Proposals, "", "  ")
	if err != nil {
		return ContinuityCheckResponse{}, fmt.Errorf("marshal continuity proposals: %w", err)
	}
	data := continuityPromptData{
		SchemaPrompt:   strings.TrimSpace(req.SchemaPrompt),
		CampaignName:   strings.TrimSpace(req.CampaignName),
		CampaignSystem: strings.TrimSpace(req.CampaignSystem),
		SessionName:    strings.TrimSpace(req.SessionName),
		SessionText:    sessionText,
		ContextJSON:    string(contextJSON),
		ProposalsJSON:  string(proposalsJSON),
	}
	systemPrompt, err := renderIngestPrompt("continuity_check_system.tmpl", data)
	if err != nil {
		return ContinuityCheckResponse{}, err
	}
	userPrompt, err := renderIngestPrompt("continuity_check_user.tmpl", data)
	if err != nil {
		return ContinuityCheckResponse{}, err
	}

	resp, err := c.Provider.CompleteStructured(ctx, llm.StructuredRequest{
		CompleteRequest: llm.CompleteRequest{
			Model: c.Model,
			Messages: []llm.Message{
				{Role: llm.RoleSystem, Content: systemPrompt},
				{Role: llm.RoleUser, Content: userPrompt},
			},
			Temperature: floatPtr(0.1),
			MaxTokens:   7000,
			MaxRetries:  2,
			Timeout:     240 * time.Second,
		},
		SchemaName: "threadkeep_continuity_check",
		Schema:     continuityCheckSchema,
		MaxRetries: 2,
	})
	if err != nil {
		return ContinuityCheckResponse{}, err
	}

	var result ContinuityCheckResult
	if err := json.Unmarshal(resp.JSON, &result); err != nil {
		return ContinuityCheckResponse{}, fmt.Errorf("decode continuity check: %w", err)
	}
	result = NormalizeContinuityCheckResult(result)
	return ContinuityCheckResponse{
		Result: result,
		Model:  resp.Model,
		Usage:  resp.Usage,
		Raw:    resp.JSON,
	}, nil
}

func MarshalContinuityCheckResult(result ContinuityCheckResult) (json.RawMessage, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("marshal continuity check result: %w", err)
	}
	return data, nil
}

func UnmarshalContinuityCheckResult(data json.RawMessage) (ContinuityCheckResult, error) {
	if len(data) == 0 {
		return ContinuityCheckResult{}, nil
	}
	var result ContinuityCheckResult
	if err := json.Unmarshal(data, &result); err != nil {
		return ContinuityCheckResult{}, fmt.Errorf("decode continuity check result: %w", err)
	}
	return NormalizeContinuityCheckResult(result), nil
}

func NormalizeContinuityCheckResult(result ContinuityCheckResult) ContinuityCheckResult {
	return ContinuityCheckResult{
		Warnings:            normalizeContinuityWarnings(result.Warnings, "warning"),
		Contradictions:      normalizeContinuityWarnings(result.Contradictions, "contradiction"),
		MissingDependencies: normalizeContinuityWarnings(result.MissingDependencies, "missing_dependency"),
	}
}

func normalizeContinuityWarnings(values []ContinuityWarning, fallbackType string) []ContinuityWarning {
	out := make([]ContinuityWarning, 0, len(values))
	for _, value := range values {
		value.ID = strings.TrimSpace(value.ID)
		value.Severity = normalizeContinuitySeverity(value.Severity)
		value.Type = strings.TrimSpace(value.Type)
		value.Message = strings.TrimSpace(value.Message)
		value.RelatedEntities = trimNonEmptyStrings(value.RelatedEntities)
		value.RelatedProposals = trimNonEmptyStrings(value.RelatedProposals)
		if value.Type == "" {
			value.Type = fallbackType
		}
		if value.Message == "" {
			continue
		}
		if value.ID == "" {
			value.ID = defaultContinuityWarningID(value)
		}
		out = append(out, value)
	}
	return out
}

func normalizeContinuitySeverity(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "error", "err", "blocker", "critical":
		return "error"
	case "warn", "warning":
		return "warn"
	default:
		return "info"
	}
}

func defaultContinuityWarningID(warning ContinuityWarning) string {
	key := strings.Join(nameTokens(warning.Type), "-")
	if key == "" {
		key = "continuity"
	}
	return warning.Severity + ":" + key
}
