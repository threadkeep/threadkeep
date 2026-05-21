package seed

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/threadkeep/threadkeep/internal/imagepipeline"
	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
)

type resolvedEntity struct {
	ID   int64
	Type storage.EntityType
	Name string
}

func Seed(ctx context.Context, backend storage.Backend, effective schemapkg.Schema, path string, opts Options) (Result, error) {
	opts.CampaignID = strings.TrimSpace(opts.CampaignID)
	parsed, err := parseDirectory(path, effective, opts.CampaignID == "")
	if err != nil {
		return Result{}, err
	}
	if len(parsed.Entities) == 0 {
		return Result{}, fmt.Errorf("seed directory contains no markdown entity files")
	}

	processed, err := processSeedImages(parsed, opts)
	if err != nil {
		return Result{}, err
	}

	var result Result
	result.Warnings = append(result.Warnings, parsed.Warnings...)
	rules := relationshipRules(effective)

	seedCtx := ctx
	if opts.CampaignID != "" {
		seedCtx = storage.WithCampaignID(ctx, opts.CampaignID)
	}
	err = backend.WithTx(seedCtx, func(tx storage.Tx) error {
		seedSession, existing, campaignCreated, err := prepareSeedSession(seedCtx, tx, parsed, path, opts)
		if err != nil {
			return err
		}
		result.CampaignCreated = campaignCreated

		resolved, err := validateSeed(parsed, existing, rules)
		if err != nil {
			return err
		}

		created := make(map[string]storage.Entity, len(parsed.Entities))
		for _, entity := range parsed.Entities {
			content, err := contentJSON(entity)
			if err != nil {
				return fmt.Errorf("%s: build content JSON: %w", entity.Path, err)
			}
			createdEntity, err := tx.CreateEntity(seedCtx, storage.EntityInput{
				Type:               entity.Type,
				Name:               entity.Name,
				NameKnown:          entity.NameKnown,
				Status:             entity.Status,
				Content:            content,
				CreatedInSessionID: seedSession.ID,
			})
			if err != nil {
				return fmt.Errorf("%s: create entity: %w", entity.Path, err)
			}
			key := comparableName(entity.Name)
			created[key] = createdEntity
			resolved[key] = resolvedEntity{ID: createdEntity.ID, Type: createdEntity.Type, Name: createdEntity.Name}
			result.EntitiesCreated++

			if image, ok := processed.entityImages[key]; ok {
				if _, _, err := tx.AttachEntityImage(seedCtx, createdEntity.ID, seedSession.ID, storage.AttachmentInput{
					Hash:        image.Hash,
					ContentType: image.ContentType,
					SizeBytes:   int64(len(image.DisplayBytes)),
				}); err != nil {
					return fmt.Errorf("%s: attach image: %w", entity.Path, err)
				}
				result.ImagesAttached++
			}
		}

		if processed.banner != nil {
			if _, err := tx.SetCampaignImage(seedCtx, processed.banner.Hash); err != nil {
				return fmt.Errorf("set campaign banner: %w", err)
			}
		}

		for _, entity := range parsed.Entities {
			currentLocationID, err := optionalResolvedID(entity.CurrentLocationName, storage.EntityTypeLocation, resolved, "current_location")
			if err != nil {
				return fmt.Errorf("%s: %w", entity.Path, err)
			}
			parentID, err := optionalResolvedID(entity.ParentName, storage.EntityTypeLocation, resolved, "parent_location")
			if err != nil {
				return fmt.Errorf("%s: %w", entity.Path, err)
			}
			if currentLocationID == nil && parentID == nil {
				continue
			}
			content, err := contentJSON(entity)
			if err != nil {
				return fmt.Errorf("%s: build update content JSON: %w", entity.Path, err)
			}
			nameKnown := true
			if entity.NameKnown != nil {
				nameKnown = *entity.NameKnown
			}
			if _, err := tx.UpdateEntity(seedCtx, created[comparableName(entity.Name)].ID, storage.EntityUpdateInput{
				Name:                entity.Name,
				NameKnown:           nameKnown,
				Status:              entity.Status,
				CurrentLocationID:   currentLocationID,
				ParentID:            parentID,
				Content:             content,
				ModifiedInSessionID: seedSession.ID,
			}); err != nil {
				return fmt.Errorf("%s: update promoted refs: %w", entity.Path, err)
			}
		}

		for _, entity := range parsed.Entities {
			from := resolved[comparableName(entity.Name)]
			for _, relationship := range entity.Relationships {
				to := resolved[comparableName(relationship.ToName)]
				if err := validateRelationshipEndpoint(entity, relationship, from, to, rules); err != nil {
					return err
				}
				if _, err := tx.CreateRelationship(seedCtx, storage.RelationshipInput{
					FromID:             from.ID,
					ToID:               to.ID,
					Type:               relationship.Type,
					Qualifier:          relationship.Qualifier,
					Confidence:         relationship.Confidence,
					Visibility:         relationship.Visibility,
					CreatedInSessionID: seedSession.ID,
				}); err != nil {
					return fmt.Errorf("%s: create relationship %q to %q: %w", entity.Path, relationship.Type, relationship.ToName, err)
				}
				result.RelationshipsCreated++
			}
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

type processedImages struct {
	entityImages map[string]*imagepipeline.Result
	banner       *imagepipeline.Result
}

func processSeedImages(parsed parsedCampaign, opts Options) (processedImages, error) {
	out := processedImages{entityImages: make(map[string]*imagepipeline.Result)}
	hasImages := parsed.BannerSource != ""
	for _, entity := range parsed.Entities {
		if entity.PrimaryImageSource != "" {
			hasImages = true
			break
		}
	}
	if !hasImages {
		return out, nil
	}
	if opts.Uploads == nil {
		return processedImages{}, fmt.Errorf("seed directory references images but no uploads store is configured")
	}
	if parsed.BannerSource != "" {
		result, err := processSeedImage(parsed.BannerSource)
		if err != nil {
			return processedImages{}, fmt.Errorf("campaign banner: %w", err)
		}
		if err := opts.Uploads.SaveImage(*result); err != nil {
			return processedImages{}, fmt.Errorf("save campaign banner: %w", err)
		}
		out.banner = result
	}
	for _, entity := range parsed.Entities {
		if entity.PrimaryImageSource == "" {
			continue
		}
		result, err := processSeedImage(entity.PrimaryImageSource)
		if err != nil {
			return processedImages{}, fmt.Errorf("%s: %w", entity.Path, err)
		}
		if err := opts.Uploads.SaveImage(*result); err != nil {
			return processedImages{}, fmt.Errorf("%s: save image: %w", entity.Path, err)
		}
		out.entityImages[comparableName(entity.Name)] = result
	}
	return out, nil
}

func processSeedImage(path string) (*imagepipeline.Result, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", path, err)
	}
	result, err := imagepipeline.Process(raw)
	if err != nil {
		return nil, fmt.Errorf("process %q: %w", path, err)
	}
	return &result, nil
}

func prepareSeedSession(ctx context.Context, tx storage.Tx, parsed parsedCampaign, path string, opts Options) (storage.Entity, []storage.Entity, bool, error) {
	if opts.CampaignID == "" {
		if _, err := tx.CreateCampaign(ctx, storage.CampaignInput{
			Name:          parsed.Metadata.Name,
			System:        parsed.Metadata.System,
			Premise:       parsed.Metadata.Premise,
			SchemaVersion: parsed.Metadata.SchemaVersion,
			Activate:      true,
		}); err != nil {
			return storage.Entity{}, nil, false, err
		}
		sessions, err := tx.ListEntities(ctx, storage.EntityFilter{Type: storage.EntityTypeSession, IncludeArchived: true})
		if err != nil {
			return storage.Entity{}, nil, false, fmt.Errorf("load initial campaign session: %w", err)
		}
		for _, session := range sessions {
			if session.Name == "Campaign created" {
				return session, sessions, true, nil
			}
		}
		return storage.Entity{}, nil, false, fmt.Errorf("initial campaign session was not created")
	}

	campaign, err := tx.GetCampaign(ctx)
	if err != nil {
		return storage.Entity{}, nil, false, fmt.Errorf("load existing campaign: %w", err)
	}
	session, err := tx.GetEntity(ctx, campaign.ActiveSessionID)
	if err != nil {
		return storage.Entity{}, nil, false, fmt.Errorf("load active session: %w", err)
	}
	existing, err := tx.ListEntities(ctx, storage.EntityFilter{IncludeArchived: true})
	if err != nil {
		return storage.Entity{}, nil, false, fmt.Errorf("load existing entities: %w", err)
	}
	return session, existing, false, nil
}

func validateSeed(parsed parsedCampaign, existing []storage.Entity, rules map[string]relationshipRule) (map[string]resolvedEntity, error) {
	var errs validationErrors
	resolved := make(map[string]resolvedEntity, len(existing)+len(parsed.Entities))
	for _, entity := range existing {
		key := comparableName(entity.Name)
		if key == "" {
			continue
		}
		resolved[key] = resolvedEntity{ID: entity.ID, Type: entity.Type, Name: entity.Name}
	}

	for _, entity := range parsed.Entities {
		key := comparableName(entity.Name)
		if existing, ok := resolved[key]; ok {
			errs.add("%s: entity name %q conflicts with existing entity %q", entity.Path, entity.Name, existing.Name)
			continue
		}
		resolved[key] = resolvedEntity{Type: entity.Type, Name: entity.Name}
	}

	for _, entity := range parsed.Entities {
		for _, link := range entity.Wikilinks {
			if _, ok := resolved[comparableName(link)]; !ok {
				errs.add("%s: unresolved wikilink [[%s]]", entity.Path, link)
			}
		}
		for _, relationship := range entity.Relationships {
			if _, ok := rules[relationship.Type]; !ok {
				errs.add("%s: relationship type %q is not defined in schema", entity.Path, relationship.Type)
			}
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return resolved, nil
}

func optionalResolvedID(name string, requiredType storage.EntityType, resolved map[string]resolvedEntity, field string) (*int64, error) {
	if name == "" {
		return nil, nil
	}
	entity, ok := resolved[comparableName(name)]
	if !ok {
		return nil, fmt.Errorf("%s references unknown entity %q", field, name)
	}
	if entity.Type != requiredType {
		return nil, fmt.Errorf("%s references %q (%s), want %s", field, entity.Name, entity.Type, requiredType)
	}
	return &entity.ID, nil
}

func validateRelationshipEndpoint(entity parsedEntity, relationship parsedRelationship, from resolvedEntity, to resolvedEntity, rules map[string]relationshipRule) error {
	rule := rules[relationship.Type]
	if rule.From != "any" && rule.From != string(from.Type) {
		return fmt.Errorf("%s: relationship %q cannot originate from %s", entity.Path, relationship.Type, from.Type)
	}
	if !allowsEntityType(rule.To, string(to.Type)) {
		return fmt.Errorf("%s: relationship %q cannot target %s", entity.Path, relationship.Type, to.Type)
	}
	return nil
}

func allowsEntityType(allowed []string, entityType string) bool {
	for _, value := range allowed {
		if value == "any" || value == entityType {
			return true
		}
	}
	return false
}
