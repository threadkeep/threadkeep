package evalharness

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/threadkeep/threadkeep/internal/ingest"
	"github.com/threadkeep/threadkeep/internal/llm"
)

func TestRunIngestCaseSeedsFixtureAndScoresAssertions(t *testing.T) {
	caseDir := t.TempDir()
	writeTestFile(t, filepath.Join(caseDir, "notes.md"), "Bjorn checked the Veshren Signet.")
	writeTestFile(t, filepath.Join(caseDir, "case.yaml"), `
name: Bjorn Signet Smoke
fixture: samples/veshren-inheritance
session_name: Bjorn Signet Smoke
input: notes.md
assertions:
  mentions:
    include:
      - text: Bjorn
        rough_type: pc
  resolution:
    resolved:
      - text: Bjorn
        entity: Bjorn
  proposals:
    max_create_entities: 0
    require:
      - kind: update_entity
        entity_type: pc
        entity_name: Bjorn
        change_contains: signet
  continuity:
    max_total: 0
`)

	mock := &llm.MockProvider{
		StructuredResponses: []llm.StructuredResponse{
			llm.StructuredMockResponse(ingest.MentionExtractionResult{
				Mentions: []ingest.Mention{{Text: "Bjorn", RoughType: "pc", Context: "checked the Veshren Signet"}},
			}),
			llm.StructuredMockResponse(ingest.DiffProposalResult{
				Proposals: []ingest.DiffProposal{
					{
						Kind:           "update_entity",
						EntityType:     "pc",
						EntityName:     "Bjorn",
						SourceMentions: []string{"Bjorn"},
						Summary:        "Add signet note.",
						Changes: []ingest.DiffProposalChange{
							{Section: "session_history", Operation: "append", After: "Bjorn checked the Veshren Signet."},
						},
					},
				},
			}),
			llm.StructuredMockResponse(ingest.ContinuityCheckResult{}),
			llm.StructuredMockResponse(ingest.SessionRecapResult{
				Summary:     "Bjorn checked the Veshren Signet.",
				PlayerRecap: "Bjorn checked the Veshren Signet.",
			}),
		},
	}

	report, err := RunIngestCase(context.Background(), filepath.Join(caseDir, "case.yaml"), IngestRunOptions{
		RepoRoot:  filepath.Clean(filepath.Join("..", "..")),
		Provider:  mock,
		Model:     "mock-structured",
		OutputDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("run ingest case: %v", err)
	}
	if report.Failed != 0 || report.Passed != 5 {
		t.Fatalf("report passed=%d failed=%d assertions=%#v", report.Passed, report.Failed, report.Assertions)
	}
	if len(mock.StructuredRequests) != 4 {
		t.Fatalf("structured requests = %d, want 4", len(mock.StructuredRequests))
	}
	for _, name := range []string{"notes.md", "mentions.json", "resolution.json", "context.json", "proposals.json", "continuity.json", "recap.json", "report.json"} {
		if _, err := os.Stat(filepath.Join(report.ArtifactDir, name)); err != nil {
			t.Fatalf("artifact %s: %v", name, err)
		}
	}
}

func TestDiscoverAndLoadBundledIngestCases(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	paths, err := DiscoverIngestCases(root, nil)
	if err != nil {
		t.Fatalf("discover ingest cases: %v", err)
	}
	if len(paths) == 0 {
		t.Fatal("expected bundled ingest cases")
	}
	for _, path := range paths {
		if _, err := LoadIngestCase(path); err != nil {
			t.Fatalf("load %s: %v", path, err)
		}
	}
}

func writeTestFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
