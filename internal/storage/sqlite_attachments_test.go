package storage

import (
	"errors"
	"testing"
)

func TestAttachAndRemoveEntityImageRecordProvenance(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	mira, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create entity: %v", err)
	}

	attachment, prev, err := store.AttachEntityImage(ctx, mira.ID, initialSession.ID, AttachmentInput{
		Hash:        "hash-a",
		ContentType: "image/jpeg",
		SizeBytes:   12345,
	})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if prev != "" {
		t.Fatalf("prev hash = %q, want empty for first attach", prev)
	}
	if attachment.Hash != "hash-a" || attachment.Kind != AttachmentKindPrimaryImage {
		t.Fatalf("attachment = %#v", attachment)
	}
	assertClaimProvenanceCount(t, ctx, store, mira.ID, initialSession.ID, ProvenanceEstablished, 1)

	if _, prev, err := store.AttachEntityImage(ctx, mira.ID, initialSession.ID, AttachmentInput{
		Hash:        "hash-a",
		ContentType: "image/jpeg",
		SizeBytes:   12345,
	}); err != nil {
		t.Fatalf("re-attach same hash: %v", err)
	} else if prev != "" {
		t.Fatalf("re-attach same hash prev = %q, want empty", prev)
	}
	rows, err := store.ListClaimProvenance(ctx, ClaimProvenanceFilter{EntityID: mira.ID})
	if err != nil {
		t.Fatalf("list claim provenance: %v", err)
	}
	imageRows := 0
	for _, row := range rows {
		if row.ClaimPath == PrimaryImageClaimPath {
			imageRows++
		}
	}
	if imageRows != 1 {
		t.Fatalf("identical re-attach should not write provenance; image rows = %d", imageRows)
	}

	_, prev, err = store.AttachEntityImage(ctx, mira.ID, initialSession.ID, AttachmentInput{
		Hash:        "hash-b",
		ContentType: "image/jpeg",
		SizeBytes:   23456,
	})
	if err != nil {
		t.Fatalf("replace attach: %v", err)
	}
	if prev != "hash-a" {
		t.Fatalf("replace prev hash = %q, want hash-a", prev)
	}
	assertClaimProvenanceCount(t, ctx, store, mira.ID, initialSession.ID, ProvenanceModified, 1)

	prev, err = store.RemoveEntityImage(ctx, mira.ID, initialSession.ID)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	if prev != "hash-b" {
		t.Fatalf("remove prev hash = %q, want hash-b", prev)
	}
	assertClaimProvenanceCount(t, ctx, store, mira.ID, initialSession.ID, ProvenanceDeprecated, 1)

	if _, err := store.GetEntityImage(ctx, mira.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after remove err = %v, want ErrNotFound", err)
	}
	if _, err := store.RemoveEntityImage(ctx, mira.ID, initialSession.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("remove twice err = %v, want ErrNotFound", err)
	}
}

func TestCampaignImageAndHashReferenced(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	mira, err := store.CreateEntity(ctx, EntityInput{
		Type:               EntityTypeNPC,
		Name:               "Mira Tannen",
		Status:             strPtr("alive"),
		CreatedInSessionID: initialSession.ID,
	})
	if err != nil {
		t.Fatalf("create entity: %v", err)
	}
	if _, _, err := store.AttachEntityImage(ctx, mira.ID, initialSession.ID, AttachmentInput{
		Hash:        "shared-hash",
		ContentType: "image/jpeg",
		SizeBytes:   1024,
	}); err != nil {
		t.Fatalf("attach entity: %v", err)
	}

	prev, err := store.SetCampaignImage(ctx, "shared-hash")
	if err != nil {
		t.Fatalf("set campaign image: %v", err)
	}
	if prev != "" {
		t.Fatalf("set first time prev = %q", prev)
	}

	referenced, err := store.IsHashReferenced(ctx, "shared-hash")
	if err != nil {
		t.Fatalf("is referenced: %v", err)
	}
	if !referenced {
		t.Fatal("shared hash should be referenced by entity and campaign")
	}

	if _, err := store.RemoveEntityImage(ctx, mira.ID, initialSession.ID); err != nil {
		t.Fatalf("remove entity image: %v", err)
	}
	referenced, err = store.IsHashReferenced(ctx, "shared-hash")
	if err != nil {
		t.Fatalf("is referenced after entity remove: %v", err)
	}
	if !referenced {
		t.Fatal("hash should still be referenced by campaign")
	}

	prev, err = store.SetCampaignImage(ctx, "")
	if err != nil {
		t.Fatalf("clear campaign image: %v", err)
	}
	if prev != "shared-hash" {
		t.Fatalf("clear prev = %q", prev)
	}
	referenced, err = store.IsHashReferenced(ctx, "shared-hash")
	if err != nil {
		t.Fatalf("is referenced after clear: %v", err)
	}
	if referenced {
		t.Fatal("hash should no longer be referenced")
	}
}

func TestListAttachmentsByKind(t *testing.T) {
	ctx, store := openMigratedSQLite(t)
	initialSession := createCampaignAndInitialSession(t, ctx, store)

	for i, name := range []string{"Mira", "Pell"} {
		entity, err := store.CreateEntity(ctx, EntityInput{
			Type:               EntityTypeNPC,
			Name:               name,
			Status:             strPtr("alive"),
			CreatedInSessionID: initialSession.ID,
		})
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if _, _, err := store.AttachEntityImage(ctx, entity.ID, initialSession.ID, AttachmentInput{
			Hash:        "hash-" + string(rune('a'+i)),
			ContentType: "image/jpeg",
			SizeBytes:   int64(100 + i),
		}); err != nil {
			t.Fatalf("attach %s: %v", name, err)
		}
	}

	attachments, err := store.ListAttachments(ctx, AttachmentFilter{Kind: AttachmentKindPrimaryImage})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(attachments) != 2 {
		t.Fatalf("attachments len = %d", len(attachments))
	}
}
