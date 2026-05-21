package seed

import (
	"encoding/json"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
	"github.com/threadkeep/threadkeep/internal/uploadstore"
)

type Options struct {
	CampaignID string
	Uploads    *uploadstore.Store
}

type Result struct {
	CampaignCreated      bool
	EntitiesCreated      int
	RelationshipsCreated int
	ImagesAttached       int
	Warnings             []string
}

type campaignFile struct {
	Name          string `yaml:"name"`
	System        string `yaml:"system"`
	Premise       string `yaml:"premise"`
	SchemaVersion int    `yaml:"schema_version"`
	PrimaryImage  string `yaml:"primary_image"`
}

type parsedCampaign struct {
	Metadata     campaignFile
	BannerSource string
	Entities     []parsedEntity
	Warnings     []string
}

type parsedEntity struct {
	Path                string
	Type                storage.EntityType
	Name                string
	NameKnown           *bool
	Status              *string
	CurrentLocationName string
	ParentName          string
	Sections            map[string]string
	StructuredFields    map[string]any
	Relationships       []parsedRelationship
	Wikilinks           []string
	PrimaryImageSource  string
}

type parsedRelationship struct {
	Type       string
	ToName     string
	Qualifier  json.RawMessage
	Confidence storage.Confidence
	Visibility storage.Visibility
}

type relationshipRule struct {
	Name      string
	From      string
	To        []string
	Symmetric bool
}

func relationshipRules(effective schemapkg.Schema) map[string]relationshipRule {
	rules := make(map[string]relationshipRule, len(effective.RelationshipTypes))
	for _, rel := range effective.RelationshipTypes {
		rules[rel.Name] = relationshipRule{
			Name:      rel.Name,
			From:      rel.From,
			To:        []string(rel.To),
			Symmetric: rel.Symmetric,
		}
	}
	return rules
}
