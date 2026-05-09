package seed

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
)

func TestSeedCreatesCampaignEntitiesAndRelationships(t *testing.T) {
	ctx, store, effective := openSeedStore(t)
	root := writeSeedTree(t, map[string]string{
		"campaign.yaml": `
name: Test Campaign
system: D&D 5e
premise: A focused seed fixture.
`,
		"locations/Bramwell.md": `
---
type: location
status: intact
location_type: city
---

# Bramwell

Capital city on the river.
`,
		"npcs/Mira Tannen.md": `
---
status: alive
current_location: "[[Bramwell]]"
---

# Mira Tannen

Apothecary in [[Bramwell]].
`,
		"pcs/Bjorn.md": `
---
status: active
player: Adam
class_or_role: rogue
relationships:
  - type: owes_favor_to
    to: "[[Mira Tannen]]"
---

# Bjorn

Rogue who knows [[Mira Tannen]].

## Knowledge State

Knows Mira can be trusted.
`,
	})

	result, err := Seed(ctx, store, effective, root, Options{})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if !result.CampaignCreated {
		t.Fatal("campaign was not marked created")
	}
	if result.EntitiesCreated != 3 {
		t.Fatalf("entities created = %d, want 3", result.EntitiesCreated)
	}
	if result.RelationshipsCreated != 1 {
		t.Fatalf("relationships created = %d, want 1", result.RelationshipsCreated)
	}

	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get campaign: %v", err)
	}
	if campaign.Name != "Test Campaign" {
		t.Fatalf("campaign name = %q", campaign.Name)
	}
	if campaign.Premise != "A focused seed fixture." {
		t.Fatalf("campaign premise = %q", campaign.Premise)
	}
	entities, err := store.ListEntities(ctx, storage.EntityFilter{IncludeArchived: true})
	if err != nil {
		t.Fatalf("list entities: %v", err)
	}
	if len(entities) != 4 {
		t.Fatalf("entities len = %d, want 4 including initial session", len(entities))
	}
	relationships, err := store.ListRelationships(ctx, storage.RelationshipFilter{})
	if err != nil {
		t.Fatalf("list relationships: %v", err)
	}
	if len(relationships) != 1 || relationships[0].Type != "owes_favor_to" {
		t.Fatalf("relationships = %#v, want owes_favor_to", relationships)
	}
	mira := findEntity(t, entities, "Mira Tannen")
	if mira.CurrentLocationID == nil {
		t.Fatal("mira current_location_id is nil")
	}
}

func TestSeedRejectsUnresolvedWikilinkAtomically(t *testing.T) {
	ctx, store, effective := openSeedStore(t)
	root := writeSeedTree(t, map[string]string{
		"campaign.yaml": `
name: Broken Campaign
`,
		"npcs/Mira Tannen.md": `
---
status: alive
---

# Mira Tannen

Apothecary who mentions [[Missing Person]].
`,
	})

	_, err := Seed(ctx, store, effective, root, Options{})
	if err == nil {
		t.Fatal("seed succeeded, want unresolved link error")
	}
	if _, getErr := store.GetCampaign(ctx); !errors.Is(getErr, storage.ErrNotFound) {
		t.Fatalf("campaign persisted after failed seed; get err = %v", getErr)
	}
}

func TestSeedExistingCampaignDoesNotRequireCampaignFile(t *testing.T) {
	ctx, store, effective := openSeedStore(t)
	if _, err := store.CreateCampaign(ctx, storage.CampaignInput{Name: "Existing Campaign"}); err != nil {
		t.Fatalf("create existing campaign: %v", err)
	}
	root := writeSeedTree(t, map[string]string{
		"locations/Bramwell.md": `
---
status: intact
---

# Bramwell

Existing campaign location.
`,
	})

	result, err := Seed(ctx, store, effective, root, Options{CampaignID: 1})
	if err != nil {
		t.Fatalf("seed existing campaign: %v", err)
	}
	if result.CampaignCreated {
		t.Fatal("campaign created for existing campaign seed")
	}
	if result.EntitiesCreated != 1 {
		t.Fatalf("entities created = %d, want 1", result.EntitiesCreated)
	}
	sessions, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeSession, IncludeArchived: true})
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions len = %d, want campaign created plus seed load", len(sessions))
	}
}

func openSeedStore(t *testing.T) (context.Context, *storage.SQLite, schemapkg.Schema) {
	t.Helper()
	ctx := context.Background()
	effective, err := schemapkg.LoadDefault()
	if err != nil {
		t.Fatalf("load schema: %v", err)
	}
	store, err := storage.OpenSQLiteWithSchema(ctx, filepath.Join(t.TempDir(), "threadkeep.db"), effective)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("close sqlite: %v", err)
		}
	})
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return ctx, store, effective
}

func writeSeedTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", path, err)
		}
		if err := os.WriteFile(path, []byte(strings.TrimSpace(content)+"\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	return root
}

func findEntity(t *testing.T, entities []storage.Entity, name string) storage.Entity {
	t.Helper()
	for _, entity := range entities {
		if entity.Name == name {
			return entity
		}
	}
	t.Fatalf("missing entity %q in %#v", name, entities)
	return storage.Entity{}
}
