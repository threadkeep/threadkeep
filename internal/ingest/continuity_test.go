package ingest

import (
	"context"
	"strings"
	"testing"

	"github.com/threadkeep/threadkeep/internal/llm"
)

func TestContinuityCheckerUsesStructuredPrompt(t *testing.T) {
	mock := &llm.MockProvider{
		StructuredResponses: []llm.StructuredResponse{
			llm.StructuredMockResponse(ContinuityCheckResult{
				Warnings: []ContinuityWarning{
					{
						Severity:         " warning ",
						Type:             " speculative_link_to_established ",
						Message:          " The proposal treats a possible link as certain. ",
						RelatedEntities:  []string{" The Second Twin ", "Twin Heirs Prophecy"},
						RelatedProposals: []string{" update_entity:12 "},
					},
				},
				Contradictions: []ContinuityWarning{
					{Severity: "blocker", Message: "Sera is marked missing but appears in the session."},
				},
			}),
		},
	}
	checker := ContinuityChecker{Provider: mock, Model: "structured-local"}

	resp, err := checker.Check(context.Background(), ContinuityCheckRequest{
		SchemaPrompt:   "Continuity rules:\n- dead_npc_speaking (error)",
		CampaignName:   "The Veshren Inheritance",
		CampaignSystem: "D&D 5e",
		SessionName:    "Session 18",
		SessionText:    "Sera returned and discussed the Second Twin.",
		Context: ContextAssemblyResult{
			Entities: []EntityContext{
				{EntitySnapshot: EntitySnapshot{ID: 1, Type: "npc", Name: "Lady Sera Aldwyn", Status: "missing"}, Mentions: []ContextMention{{Text: "Sera"}}},
			},
		},
		Proposals: DiffProposalResult{
			Proposals: []DiffProposal{
				{ID: "update_entity:12", Kind: "update_entity", EntityID: 12, EntityType: "lore_concept", EntityName: "The Second Twin", Summary: "Connects to prophecy.", Changes: []DiffProposalChange{{Section: "identity", Operation: "append", After: "Tied to prophecy."}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("check continuity: %v", err)
	}
	if len(resp.Result.Warnings) != 1 || resp.Result.Warnings[0].Severity != "warn" || resp.Result.Warnings[0].ID != "warn:speculative-link-to-established" {
		t.Fatalf("warnings = %#v", resp.Result.Warnings)
	}
	if len(resp.Result.Contradictions) != 1 || resp.Result.Contradictions[0].Severity != "error" || resp.Result.Contradictions[0].Type != "contradiction" {
		t.Fatalf("contradictions = %#v", resp.Result.Contradictions)
	}
	if len(mock.StructuredRequests) != 1 {
		t.Fatalf("structured requests len = %d, want 1", len(mock.StructuredRequests))
	}
	req := mock.StructuredRequests[0]
	if req.SchemaName != "threadkeep_continuity_check" || req.Model != "structured-local" {
		t.Fatalf("structured request = %#v", req)
	}
	for _, want := range []string{"continuity and review checker", "Review stance", "unsupported_status_change", "overconfident_speculation", "clean_proposal_ids", "Current response schema", "dead_npc_speaking"} {
		if !strings.Contains(req.Messages[0].Content, want) {
			t.Fatalf("system prompt missing %q:\n%s", want, req.Messages[0].Content)
		}
	}
	for _, want := range []string{"Sera returned", "<bounded_wiki_context>", "<draft_proposals>", "bounded context is intentionally incomplete", "/no_think"} {
		if !strings.Contains(req.Messages[1].Content, want) {
			t.Fatalf("user prompt missing %q:\n%s", want, req.Messages[1].Content)
		}
	}
}

func TestContinuityCheckerSkipsEmptyProposals(t *testing.T) {
	mock := &llm.MockProvider{}
	resp, err := ContinuityChecker{Provider: mock}.Check(context.Background(), ContinuityCheckRequest{
		SessionText: "Nothing durable changed.",
	})
	if err != nil {
		t.Fatalf("check empty proposals: %v", err)
	}
	if len(resp.Result.Warnings) != 0 || len(mock.StructuredRequests) != 0 {
		t.Fatalf("resp = %#v requests = %#v, want no LLM call", resp, mock.StructuredRequests)
	}
}

func TestContinuityCheckRoundTripNormalizes(t *testing.T) {
	raw := []byte(`{"warnings":[{"id":"","severity":"WARNING","type":"","message":" Check this. ","related_entities":[" Mira ",""],"related_proposals":[]}],"contradictions":[],"missing_dependencies":[]}`)

	result, err := UnmarshalContinuityCheckResult(raw)
	if err != nil {
		t.Fatalf("unmarshal continuity: %v", err)
	}
	if len(result.Warnings) != 1 || result.Warnings[0].Severity != "warn" || result.Warnings[0].Type != "warning" || result.Warnings[0].RelatedEntities[0] != "Mira" {
		t.Fatalf("normalized result = %#v", result)
	}
	marshaled, err := MarshalContinuityCheckResult(result)
	if err != nil {
		t.Fatalf("marshal continuity: %v", err)
	}
	if len(marshaled) == 0 {
		t.Fatalf("marshaled continuity is empty")
	}
}
