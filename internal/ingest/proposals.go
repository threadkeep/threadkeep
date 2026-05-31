package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/threadkeep/threadkeep/internal/llm"
)

type DiffProposer struct {
	Provider llm.Provider
	Model    string
}

type DiffProposalRequest struct {
	SchemaPrompt   string
	CampaignName   string
	CampaignSystem string
	SessionName    string
	SessionText    string
	Context        ContextAssemblyResult
}

type DiffProposalResponse struct {
	Result DiffProposalResult
	Model  string
	Usage  llm.Usage
	Raw    json.RawMessage
}

type DiffProposalResult struct {
	Proposals []DiffProposal      `json:"proposals"`
	Skipped   []SkippedDiffTarget `json:"skipped"`
}

type DiffProposal struct {
	ID             string               `json:"id"`
	Kind           string               `json:"kind"`
	EntityID       int64                `json:"entity_id,omitempty"`
	EntityType     string               `json:"entity_type"`
	EntityName     string               `json:"entity_name"`
	SourceMentions []string             `json:"source_mentions"`
	Summary        string               `json:"summary"`
	Changes        []DiffProposalChange `json:"changes"`
}

type DiffProposalChange struct {
	Section   string `json:"section"`
	Operation string `json:"operation"`
	Field     string `json:"field,omitempty"`
	Before    string `json:"before,omitempty"`
	After     string `json:"after"`
	Rationale string `json:"rationale,omitempty"`
}

type SkippedDiffTarget struct {
	Text       string `json:"text"`
	EntityID   int64  `json:"entity_id,omitempty"`
	EntityType string `json:"entity_type,omitempty"`
	EntityName string `json:"entity_name,omitempty"`
	Reason     string `json:"reason"`
}

type diffProposalPromptData struct {
	SchemaPrompt   string
	CampaignName   string
	CampaignSystem string
	SessionName    string
	SessionText    string
	ContextJSON    string
}

var diffProposalSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["proposals", "skipped"],
  "properties": {
    "proposals": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["id", "kind", "entity_type", "entity_name", "source_mentions", "summary", "changes"],
        "properties": {
          "id": {"type": "string"},
          "kind": {"type": "string", "description": "create_entity or update_entity"},
          "entity_id": {"type": "integer"},
          "entity_type": {"type": "string"},
          "entity_name": {"type": "string"},
          "source_mentions": {"type": "array", "items": {"type": "string"}},
          "summary": {"type": "string"},
          "changes": {
            "type": "array",
            "items": {
              "type": "object",
              "additionalProperties": false,
              "required": ["section", "operation", "after"],
              "properties": {
                "section": {"type": "string"},
                "operation": {"type": "string", "description": "append, update, set, or create"},
                "field": {"type": "string"},
                "before": {"type": "string"},
                "after": {"type": "string"},
                "rationale": {"type": "string"}
              }
            }
          }
        }
      }
    },
    "skipped": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["text", "reason"],
        "properties": {
          "text": {"type": "string"},
          "entity_id": {"type": "integer"},
          "entity_type": {"type": "string"},
          "entity_name": {"type": "string"},
          "reason": {"type": "string"}
        }
      }
    }
  }
}`)

func (p DiffProposer) Propose(ctx context.Context, req DiffProposalRequest) (DiffProposalResponse, error) {
	if p.Provider == nil {
		return DiffProposalResponse{}, fmt.Errorf("diff proposer requires an LLM provider")
	}
	sessionText := strings.TrimSpace(req.SessionText)
	if sessionText == "" {
		return DiffProposalResponse{}, fmt.Errorf("session notes are required")
	}
	proposalContext := ProposalContext(req.Context)
	if len(proposalContext.Entities) == 0 && len(proposalContext.NewMentions) == 0 {
		return DiffProposalResponse{Result: DiffProposalResult{}}, nil
	}
	contextJSON, err := json.MarshalIndent(proposalContext, "", "  ")
	if err != nil {
		return DiffProposalResponse{}, fmt.Errorf("marshal proposal context: %w", err)
	}
	data := diffProposalPromptData{
		SchemaPrompt:   strings.TrimSpace(req.SchemaPrompt),
		CampaignName:   strings.TrimSpace(req.CampaignName),
		CampaignSystem: strings.TrimSpace(req.CampaignSystem),
		SessionName:    strings.TrimSpace(req.SessionName),
		SessionText:    sessionText,
		ContextJSON:    string(contextJSON),
	}
	systemPrompt, err := renderIngestPrompt("diff_proposal_system.tmpl", data)
	if err != nil {
		return DiffProposalResponse{}, err
	}
	userPrompt, err := renderIngestPrompt("diff_proposal_user.tmpl", data)
	if err != nil {
		return DiffProposalResponse{}, err
	}

	resp, err := p.Provider.CompleteStructured(ctx, llm.StructuredRequest{
		CompleteRequest: llm.CompleteRequest{
			Model: p.Model,
			Messages: []llm.Message{
				{Role: llm.RoleSystem, Content: systemPrompt},
				{Role: llm.RoleUser, Content: userPrompt},
			},
			Temperature: floatPtr(0.1),
			MaxTokens:   9000,
			MaxRetries:  2,
			Timeout:     600 * time.Second,
		},
		SchemaName: "threadkeep_diff_proposals",
		Schema:     diffProposalSchema,
		MaxRetries: 2,
	})
	if err != nil {
		return DiffProposalResponse{}, err
	}

	var result DiffProposalResult
	if err := json.Unmarshal(resp.JSON, &result); err != nil {
		return DiffProposalResponse{}, fmt.Errorf("decode diff proposals: %w", err)
	}
	result = NormalizeDiffProposalResultForSession(result, req.SessionName, sessionText)
	return DiffProposalResponse{
		Result: result,
		Model:  resp.Model,
		Usage:  resp.Usage,
		Raw:    resp.JSON,
	}, nil
}

func ProposalContext(context ContextAssemblyResult) ContextAssemblyResult {
	filtered := ContextAssemblyResult{}
	for _, entity := range context.Entities {
		if !eligibleExistingProposalEntity(entity) {
			continue
		}
		entity.Mentions = eligibleProposalMentions(entity.Mentions)
		if len(entity.Mentions) == 0 {
			continue
		}
		filtered.Entities = append(filtered.Entities, entity)
	}
	filtered.NewMentions = eligibleProposalMentions(context.NewMentions)
	filtered.Summary = ContextAssemblySummary{
		EntityCount:           len(filtered.Entities),
		NewMentionCount:       len(filtered.NewMentions),
		AmbiguousMentionCount: 0,
	}
	return filtered
}

func eligibleExistingProposalEntity(entity EntityContext) bool {
	return !strings.EqualFold(strings.TrimSpace(entity.Type), "session")
}

func eligibleProposalMentions(mentions []ContextMention) []ContextMention {
	out := make([]ContextMention, 0, len(mentions))
	for _, mention := range mentions {
		if eligibleProposalMention(mention) {
			out = append(out, mention)
		}
	}
	return out
}

func eligibleProposalMention(mention ContextMention) bool {
	text := strings.TrimSpace(mention.Text)
	if text == "" {
		return false
	}
	roughTypes := roughTypeSet(mention.RoughType)
	for _, ignored := range []string{"date", "event", "session"} {
		if _, ok := roughTypes[ignored]; ok {
			return false
		}
	}
	return true
}

func MarshalDiffProposalResult(result DiffProposalResult) (json.RawMessage, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("marshal diff proposal result: %w", err)
	}
	return data, nil
}

func UnmarshalDiffProposalResult(data json.RawMessage) (DiffProposalResult, error) {
	if len(data) == 0 {
		return DiffProposalResult{}, nil
	}
	var result DiffProposalResult
	if err := json.Unmarshal(data, &result); err != nil {
		return DiffProposalResult{}, fmt.Errorf("decode diff proposal result: %w", err)
	}
	return NormalizeDiffProposalResult(result), nil
}

func NormalizeDiffProposalResult(result DiffProposalResult) DiffProposalResult {
	return NormalizeDiffProposalResultForSession(result, "")
}

func NormalizeDiffProposalResultForSession(result DiffProposalResult, sessionName string, protectedText ...string) DiffProposalResult {
	currentPrefix := currentSessionHistoryPrefix(sessionName)
	protected := strings.ToLower(strings.Join(protectedText, "\n"))
	proposals := make([]DiffProposal, 0, len(result.Proposals))
	for _, proposal := range result.Proposals {
		proposal.ID = strings.TrimSpace(proposal.ID)
		proposal.Kind = strings.TrimSpace(proposal.Kind)
		proposal.EntityType = strings.TrimSpace(proposal.EntityType)
		proposal.EntityName = strings.TrimSpace(proposal.EntityName)
		proposal.Summary = strings.TrimSpace(proposal.Summary)
		if proposal.Kind == "" || proposal.EntityType == "" || proposal.EntityName == "" || proposal.Summary == "" {
			continue
		}
		proposal.SourceMentions = trimNonEmptyStrings(proposal.SourceMentions)
		changes := make([]DiffProposalChange, 0, len(proposal.Changes))
		for _, change := range proposal.Changes {
			change.Section = strings.TrimSpace(change.Section)
			change.Operation = strings.TrimSpace(change.Operation)
			change.Field = strings.TrimSpace(change.Field)
			change.Before = strings.TrimSpace(change.Before)
			change.After = strings.TrimSpace(change.After)
			if currentPrefix != "" {
				change.After = replaceLeadingSessionHistoryPrefix(change.After, currentPrefix, protected)
			}
			change.Rationale = strings.TrimSpace(change.Rationale)
			if change.Section == "" || change.Operation == "" || change.After == "" {
				continue
			}
			changes = append(changes, change)
		}
		if len(changes) == 0 {
			continue
		}
		proposal.Changes = changes
		if proposal.ID == "" {
			proposal.ID = defaultDiffProposalID(proposal)
		}
		proposals = append(proposals, proposal)
	}
	skipped := make([]SkippedDiffTarget, 0, len(result.Skipped))
	for _, skip := range result.Skipped {
		skip.Text = strings.TrimSpace(skip.Text)
		skip.EntityType = strings.TrimSpace(skip.EntityType)
		skip.EntityName = strings.TrimSpace(skip.EntityName)
		skip.Reason = strings.TrimSpace(skip.Reason)
		if skip.Text == "" || skip.Reason == "" {
			continue
		}
		skipped = append(skipped, skip)
	}
	return DiffProposalResult{Proposals: proposals, Skipped: skipped}
}

func currentSessionHistoryPrefix(sessionName string) string {
	sessionName = strings.TrimSpace(sessionName)
	if sessionName == "" {
		return ""
	}
	if index := strings.Index(sessionName, ":"); index >= 0 {
		sessionName = strings.TrimSpace(sessionName[:index])
	}
	fields := strings.Fields(sessionName)
	if len(fields) != 2 || !strings.EqualFold(fields[0], "session") || !allASCIIInt(fields[1]) {
		return ""
	}
	return "Session " + fields[1] + ":"
}

func replaceLeadingSessionHistoryPrefix(text string, currentPrefix string, protectedText string) string {
	if currentPrefix == "" || !strings.HasPrefix(strings.ToLower(text), "session ") {
		return text
	}
	index := strings.Index(text, ":")
	if index < 0 {
		return text
	}
	leading := strings.TrimSpace(text[:index])
	fields := strings.Fields(leading)
	if len(fields) != 2 || !strings.EqualFold(fields[0], "session") || !allASCIIInt(fields[1]) {
		return text
	}
	if strings.Contains(protectedText, "session "+strings.ToLower(fields[1])) {
		return text
	}
	return currentPrefix + " " + strings.TrimSpace(text[index+1:])
}

func allASCIIInt(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func trimNonEmptyStrings(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, value)
	}
	return out
}

func defaultDiffProposalID(proposal DiffProposal) string {
	kind := strings.TrimSpace(proposal.Kind)
	if kind == "" {
		kind = "proposal"
	}
	if proposal.EntityID != 0 {
		return fmt.Sprintf("%s:%d", kind, proposal.EntityID)
	}
	name := strings.Join(nameTokens(proposal.EntityName), "-")
	if name == "" {
		name = "entity"
	}
	return kind + ":" + name
}
