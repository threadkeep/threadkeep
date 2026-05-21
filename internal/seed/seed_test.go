package seed

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
	"github.com/threadkeep/threadkeep/internal/uploadstore"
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

	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get campaign: %v", err)
	}
	result, err := Seed(ctx, store, effective, root, Options{CampaignID: campaign.ID})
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
	if len(sessions) != 1 {
		t.Fatalf("sessions len = %d, want only campaign created", len(sessions))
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

func TestSeedAttachesPrimaryImageReferences(t *testing.T) {
	ctx, store, effective := openSeedStore(t)
	root := writeSeedTree(t, map[string]string{
		"campaign.yaml": `
name: Image Campaign
system: D&D 5e
premise: Seed with images.
primary_image: ./uploads/banner.png
`,
		"npcs/Mira Tannen.md": `
---
status: alive
primary_image: ../uploads/mira.png
---

# Mira Tannen

The apothecary.
`,
	})
	writeTestPNG(t, filepath.Join(root, "uploads", "banner.png"), 64, 64)
	writeTestPNG(t, filepath.Join(root, "uploads", "mira.png"), 64, 64)

	uploads := uploadstore.New(filepath.Join(t.TempDir(), "uploads"))
	result, err := Seed(ctx, store, effective, root, Options{Uploads: uploads})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if result.ImagesAttached != 1 {
		t.Fatalf("ImagesAttached = %d, want 1", result.ImagesAttached)
	}
	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get campaign: %v", err)
	}
	if campaign.ImageHash == "" {
		t.Fatal("campaign image hash not set")
	}
	if _, err := os.Stat(filepath.Join(uploads.Dir(), campaign.ImageHash+".jpg")); err != nil {
		t.Fatalf("banner display missing: %v", err)
	}

	entities, err := store.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeNPC})
	if err != nil {
		t.Fatalf("list npcs: %v", err)
	}
	mira := findEntity(t, entities, "Mira Tannen")
	attachment, err := store.GetEntityImage(ctx, mira.ID)
	if err != nil {
		t.Fatalf("get mira image: %v", err)
	}
	if _, err := os.Stat(filepath.Join(uploads.Dir(), attachment.Hash+".jpg")); err != nil {
		t.Fatalf("mira display missing: %v", err)
	}
}

func TestSeedRejectsImageWhenUploadsStoreMissing(t *testing.T) {
	ctx, store, effective := openSeedStore(t)
	root := writeSeedTree(t, map[string]string{
		"campaign.yaml": `
name: No Uploads
`,
		"npcs/Mira Tannen.md": `
---
status: alive
primary_image: ../uploads/mira.png
---

# Mira Tannen

Apothecary.
`,
	})
	writeTestPNG(t, filepath.Join(root, "uploads", "mira.png"), 32, 32)

	_, err := Seed(ctx, store, effective, root, Options{})
	if err == nil {
		t.Fatal("expected error when seed references images without an uploads store")
	}
}

func writeTestPNG(t *testing.T, path string, width int, height int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write png: %v", err)
	}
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
