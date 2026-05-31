package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/threadkeep/threadkeep/internal/llm"
)

type SessionRecapGenerator struct {
	Provider llm.Provider
	Model    string
}

type SessionRecapRequest struct {
	SchemaPrompt   string
	CampaignName   string
	CampaignSystem string
	SessionName    string
	SessionText    string
	Context        ContextAssemblyResult
	Proposals      DiffProposalResult
	Continuity     ContinuityCheckResult
}

type SessionRecapResponse struct {
	Result SessionRecapResult
	Model  string
	Usage  llm.Usage
	Raw    json.RawMessage
}

type SessionRecapResult struct {
	Summary     string `json:"summary"`
	PlayerRecap string `json:"player_recap"`
}

type sessionRecapPromptData struct {
	SchemaPrompt   string
	CampaignName   string
	CampaignSystem string
	SessionName    string
	SessionText    string
	ContextJSON    string
	ProposalsJSON  string
	ContinuityJSON string
}

var sessionRecapSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["summary", "player_recap"],
  "properties": {
    "summary": {
      "type": "string",
      "description": "DM-facing session summary. May include private or uncertain DM-useful details from the notes."
    },
    "player_recap": {
      "type": "string",
      "description": "Player-facing recap. Include only what the players experienced or can know from this session."
    }
  }
}`)

func (g SessionRecapGenerator) Generate(ctx context.Context, req SessionRecapRequest) (SessionRecapResponse, error) {
	if g.Provider == nil {
		return SessionRecapResponse{}, fmt.Errorf("session recap generator requires an LLM provider")
	}
	sessionText := strings.TrimSpace(req.SessionText)
	if sessionText == "" {
		return SessionRecapResponse{}, fmt.Errorf("session notes are required")
	}
	contextJSON, err := json.MarshalIndent(ProposalContext(req.Context), "", "  ")
	if err != nil {
		return SessionRecapResponse{}, fmt.Errorf("marshal recap context: %w", err)
	}
	proposalsJSON, err := json.MarshalIndent(req.Proposals, "", "  ")
	if err != nil {
		return SessionRecapResponse{}, fmt.Errorf("marshal recap proposals: %w", err)
	}
	continuityJSON, err := json.MarshalIndent(req.Continuity, "", "  ")
	if err != nil {
		return SessionRecapResponse{}, fmt.Errorf("marshal recap continuity: %w", err)
	}
	data := sessionRecapPromptData{
		SchemaPrompt:   strings.TrimSpace(req.SchemaPrompt),
		CampaignName:   strings.TrimSpace(req.CampaignName),
		CampaignSystem: strings.TrimSpace(req.CampaignSystem),
		SessionName:    strings.TrimSpace(req.SessionName),
		SessionText:    sessionText,
		ContextJSON:    string(contextJSON),
		ProposalsJSON:  string(proposalsJSON),
		ContinuityJSON: string(continuityJSON),
	}
	systemPrompt, err := renderIngestPrompt("session_recap_system.tmpl", data)
	if err != nil {
		return SessionRecapResponse{}, err
	}
	userPrompt, err := renderIngestPrompt("session_recap_user.tmpl", data)
	if err != nil {
		return SessionRecapResponse{}, err
	}

	resp, err := g.Provider.CompleteStructured(ctx, llm.StructuredRequest{
		CompleteRequest: llm.CompleteRequest{
			Model: g.Model,
			Messages: []llm.Message{
				{Role: llm.RoleSystem, Content: systemPrompt},
				{Role: llm.RoleUser, Content: userPrompt},
			},
			Temperature: floatPtr(0.2),
			MaxTokens:   5000,
			MaxRetries:  2,
			Timeout:     180 * time.Second,
		},
		SchemaName: "threadkeep_session_recap",
		Schema:     sessionRecapSchema,
		MaxRetries: 2,
	})
	if err != nil {
		return SessionRecapResponse{}, err
	}

	var result SessionRecapResult
	if err := json.Unmarshal(resp.JSON, &result); err != nil {
		return SessionRecapResponse{}, fmt.Errorf("decode session recap: %w", err)
	}
	result = NormalizeSessionRecapResult(result)
	return SessionRecapResponse{
		Result: result,
		Model:  resp.Model,
		Usage:  resp.Usage,
		Raw:    resp.JSON,
	}, nil
}

func MarshalSessionRecapResult(result SessionRecapResult) (json.RawMessage, error) {
	data, err := json.Marshal(NormalizeSessionRecapResult(result))
	if err != nil {
		return nil, fmt.Errorf("marshal session recap result: %w", err)
	}
	return data, nil
}

func UnmarshalSessionRecapResult(data json.RawMessage) (SessionRecapResult, error) {
	if len(data) == 0 {
		return SessionRecapResult{}, nil
	}
	var result SessionRecapResult
	if err := json.Unmarshal(data, &result); err != nil {
		return SessionRecapResult{}, fmt.Errorf("decode session recap result: %w", err)
	}
	return NormalizeSessionRecapResult(result), nil
}

func NormalizeSessionRecapResult(result SessionRecapResult) SessionRecapResult {
	result.Summary = strings.TrimSpace(result.Summary)
	result.PlayerRecap = strings.TrimSpace(result.PlayerRecap)
	return result
}

func SessionRecapHasContent(result SessionRecapResult) bool {
	return strings.TrimSpace(result.Summary) != "" || strings.TrimSpace(result.PlayerRecap) != ""
}
