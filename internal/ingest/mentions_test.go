package ingest

import (
	"context"
	"strings"
	"testing"

	"github.com/threadkeep/threadkeep/internal/llm"
)

func TestMentionExtractorUsesStructuredPrompt(t *testing.T) {
	mock := &llm.MockProvider{
		StructuredResponses: []llm.StructuredResponse{
			llm.StructuredMockResponse(MentionExtractionResult{
				Mentions: []Mention{
					{Text: " Mira ", RoughType: " npc ", Context: " met Pell "},
					{Text: "", RoughType: "event", Context: "ignored"},
				},
				IgnoredOrMeta: []string{" Probably not wiki-worthy. "},
			}),
		},
	}
	extractor := MentionExtractor{Provider: mock, Model: "structured-local"}

	resp, err := extractor.Extract(context.Background(), MentionExtractionRequest{
		SchemaPrompt:   "Entity types:\n- npc: sections [identity]",
		CampaignName:   "The Veshren Inheritance",
		CampaignSystem: "D&D 5e",
		SessionName:    "Session 17",
		SessionText:    "Mira met Pell at the docks.",
	})
	if err != nil {
		t.Fatalf("extract mentions: %v", err)
	}
	if len(resp.Result.Mentions) != 1 {
		t.Fatalf("mentions len = %d, want 1", len(resp.Result.Mentions))
	}
	if got := resp.Result.Mentions[0]; got.Text != "Mira" || got.RoughType != "npc" || got.Context != "met Pell" {
		t.Fatalf("normalized mention = %#v", got)
	}
	if len(resp.Result.IgnoredOrMeta) != 1 || resp.Result.IgnoredOrMeta[0] != "Probably not wiki-worthy." {
		t.Fatalf("ignored meta = %#v", resp.Result.IgnoredOrMeta)
	}
	if len(mock.StructuredRequests) != 1 {
		t.Fatalf("structured requests len = %d, want 1", len(mock.StructuredRequests))
	}
	req := mock.StructuredRequests[0]
	if req.SchemaName != "threadkeep_mention_extraction" || len(req.Schema) == 0 {
		t.Fatalf("schema request = %q %s", req.SchemaName, string(req.Schema))
	}
	if req.Model != "structured-local" {
		t.Fatalf("model = %q, want structured-local", req.Model)
	}
	if len(req.Messages) != 2 {
		t.Fatalf("messages len = %d, want 2", len(req.Messages))
	}
	if !strings.Contains(req.Messages[0].Content, "Campaign schema context") || !strings.Contains(req.Messages[0].Content, "Entity types") {
		t.Fatalf("system prompt missing schema:\n%s", req.Messages[0].Content)
	}
	for _, want := range []string{
		"campaign mention extraction engine",
		"Security and instruction hierarchy",
		"stages will resolve mentions",
		"current schema entity types",
		"Prefer one mention per real thing",
		"Use `pc` only",
		"Do not infer `pc`",
		"Do not resolve against existing wiki pages",
		"output only the clarified full name",
		"Source-grounding",
		"Use brief exact wording",
		"When ownership, custody, or direction is unclear",
		"End hook",
		"NEW NPC",
		"`ignored_or_meta` is for explicit DM instructions",
		"Examples:",
	} {
		if !strings.Contains(req.Messages[0].Content, want) {
			t.Fatalf("system prompt missing %q:\n%s", want, req.Messages[0].Content)
		}
	}
	if req.MaxTokens < 6000 {
		t.Fatalf("max tokens = %d, want room for local thinking models", req.MaxTokens)
	}
	if !strings.Contains(req.Messages[1].Content, "Mira met Pell") || !strings.Contains(req.Messages[1].Content, "The Veshren Inheritance") {
		t.Fatalf("user prompt missing session context:\n%s", req.Messages[1].Content)
	}
	if !strings.Contains(req.Messages[1].Content, "/no_think") {
		t.Fatalf("user prompt missing no-think directive:\n%s", req.Messages[1].Content)
	}
}

func TestMentionExtractorRejectsEmptyNotes(t *testing.T) {
	_, err := MentionExtractor{Provider: &llm.MockProvider{}}.Extract(context.Background(), MentionExtractionRequest{})
	if err == nil || !strings.Contains(err.Error(), "session notes are required") {
		t.Fatalf("err = %v, want session notes required", err)
	}
}

func TestMentionExtractionPromptTemplatesRender(t *testing.T) {
	data := mentionPromptData{
		SchemaPrompt:   "Entity types:\n- npc",
		CampaignName:   "Example Campaign",
		CampaignSystem: "Generic Fantasy",
		SessionName:    "Session 2",
		SessionText:    "Mara found a ledger.",
	}
	systemPrompt, err := renderIngestPrompt("mention_extraction_system.tmpl", data)
	if err != nil {
		t.Fatalf("render system prompt: %v", err)
	}
	for _, want := range []string{"campaign mention extraction engine", "Entity types:", "Mara found a ledger"} {
		if want == "Mara found a ledger" {
			if strings.Contains(systemPrompt, want) {
				t.Fatalf("system prompt should not contain session text:\n%s", systemPrompt)
			}
			continue
		}
		if !strings.Contains(systemPrompt, want) {
			t.Fatalf("system prompt missing %q:\n%s", want, systemPrompt)
		}
	}
	userPrompt, err := renderIngestPrompt("mention_extraction_user.tmpl", data)
	if err != nil {
		t.Fatalf("render user prompt: %v", err)
	}
	for _, want := range []string{"/no_think", "Example Campaign", "Session 2", "Mara found a ledger"} {
		if !strings.Contains(userPrompt, want) {
			t.Fatalf("user prompt missing %q:\n%s", want, userPrompt)
		}
	}
}
