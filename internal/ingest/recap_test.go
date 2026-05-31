package ingest

import (
	"context"
	"strings"
	"testing"

	"github.com/threadkeep/threadkeep/internal/llm"
)

func TestSessionRecapGeneratorUsesStructuredPrompt(t *testing.T) {
	mock := &llm.MockProvider{
		StructuredResponses: []llm.StructuredResponse{
			llm.StructuredMockResponse(SessionRecapResult{
				Summary:     " Mira met the party near Bramwell Docks and hinted at a larger smuggling lead. ",
				PlayerRecap: " The party crossed paths with Mira near Bramwell Docks and picked up a new lead. ",
			}),
		},
	}
	generator := SessionRecapGenerator{Provider: mock, Model: "structured-local"}

	resp, err := generator.Generate(context.Background(), SessionRecapRequest{
		SchemaPrompt:   "Voice: sparse, present tense.",
		CampaignName:   "The Veshren Inheritance",
		CampaignSystem: "D&D 5e",
		SessionName:    "Session 18",
		SessionText:    "Mira met the party near Bramwell Docks.",
		Context: ContextAssemblyResult{
			Entities: []EntityContext{
				{EntitySnapshot: EntitySnapshot{ID: 2, Type: "pc", Name: "Mira"}, Mentions: []ContextMention{{Text: "Mira"}}},
			},
		},
		Proposals: DiffProposalResult{
			Proposals: []DiffProposal{{ID: "update_entity:2", Kind: "update_entity", EntityType: "pc", EntityName: "Mira", Summary: "Record the meeting."}},
		},
	})
	if err != nil {
		t.Fatalf("generate recap: %v", err)
	}
	if resp.Result.Summary != "Mira met the party near Bramwell Docks and hinted at a larger smuggling lead." ||
		resp.Result.PlayerRecap != "The party crossed paths with Mira near Bramwell Docks and picked up a new lead." {
		t.Fatalf("recap result = %#v", resp.Result)
	}
	if len(mock.StructuredRequests) != 1 {
		t.Fatalf("structured requests len = %d, want 1", len(mock.StructuredRequests))
	}
	req := mock.StructuredRequests[0]
	if req.SchemaName != "threadkeep_session_recap" || req.Model != "structured-local" {
		t.Fatalf("structured request = %#v", req)
	}
	for _, want := range []string{"session recap writer", "summary", "player_recap", "Voice: sparse"} {
		if !strings.Contains(req.Messages[0].Content, want) {
			t.Fatalf("system prompt missing %q:\n%s", want, req.Messages[0].Content)
		}
	}
	for _, want := range []string{"Mira met the party", "<draft_proposals>", "<continuity_warnings>", "/no_think"} {
		if !strings.Contains(req.Messages[1].Content, want) {
			t.Fatalf("user prompt missing %q:\n%s", want, req.Messages[1].Content)
		}
	}
}

func TestSessionRecapRoundTripNormalizes(t *testing.T) {
	raw := []byte(`{"summary":" DM summary. ","player_recap":" Player recap. "}`)
	result, err := UnmarshalSessionRecapResult(raw)
	if err != nil {
		t.Fatalf("unmarshal recap: %v", err)
	}
	if result.Summary != "DM summary." || result.PlayerRecap != "Player recap." {
		t.Fatalf("normalized recap = %#v", result)
	}
	marshaled, err := MarshalSessionRecapResult(result)
	if err != nil {
		t.Fatalf("marshal recap: %v", err)
	}
	if !strings.Contains(string(marshaled), "Player recap.") {
		t.Fatalf("marshaled recap = %s", string(marshaled))
	}
}
