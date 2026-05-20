package schema

import (
	"fmt"
	"sort"
	"strings"
)

const CurrentVersion = 1

type Schema struct {
	Version            int                 `yaml:"version"`
	StatusVocabularies map[string][]string `yaml:"status_vocabularies"`
	ConfidenceLevels   []string            `yaml:"confidence_levels"`
	Linking            LinkingConfig       `yaml:"linking"`
	Tone               ToneConfig          `yaml:"tone"`
	EntityTypes        map[string]EntityType
	RelationshipTypes  []RelationshipType `yaml:"relationship_types"`
	ContinuityRules    []ContinuityRule   `yaml:"continuity_rules"`
}

type schemaAlias struct {
	Version            int                   `yaml:"version"`
	StatusVocabularies map[string][]string   `yaml:"status_vocabularies"`
	ConfidenceLevels   []string              `yaml:"confidence_levels"`
	Linking            LinkingConfig         `yaml:"linking"`
	Tone               ToneConfig            `yaml:"tone"`
	EntityTypes        map[string]EntityType `yaml:"entity_types"`
	RelationshipTypes  []RelationshipType    `yaml:"relationship_types"`
	ContinuityRules    []ContinuityRule      `yaml:"continuity_rules"`
}

func (s Schema) MarshalYAML() (any, error) {
	return schemaAlias{
		Version:            s.Version,
		StatusVocabularies: s.StatusVocabularies,
		ConfidenceLevels:   s.ConfidenceLevels,
		Linking:            s.Linking,
		Tone:               s.Tone,
		EntityTypes:        s.EntityTypes,
		RelationshipTypes:  s.RelationshipTypes,
		ContinuityRules:    s.ContinuityRules,
	}, nil
}

func (s *Schema) UnmarshalYAML(unmarshal func(any) error) error {
	var alias schemaAlias
	if err := unmarshal(&alias); err != nil {
		return err
	}
	s.Version = alias.Version
	s.StatusVocabularies = alias.StatusVocabularies
	s.ConfidenceLevels = alias.ConfidenceLevels
	s.Linking = alias.Linking
	s.Tone = alias.Tone
	s.EntityTypes = alias.EntityTypes
	s.RelationshipTypes = alias.RelationshipTypes
	s.ContinuityRules = alias.ContinuityRules
	return nil
}

type LinkingConfig struct {
	FuzzyMatchThreshold    float64 `yaml:"fuzzy_match_threshold"`
	AmbiguityPicker        bool    `yaml:"ambiguity_picker"`
	UnresolvedCreatesDraft bool    `yaml:"unresolved_creates_draft"`
}

type ToneConfig struct {
	Voice   string `yaml:"voice,omitempty"`
	Style   string `yaml:"style,omitempty"`
	Example string `yaml:"example,omitempty"`
}

type EntityType struct {
	DisplayName          string                  `yaml:"display_name,omitempty"`
	FolderAliases        []string                `yaml:"folder_aliases,omitempty"`
	IndexColumns         []string                `yaml:"index_columns,omitempty"`
	PrimarySection       string                  `yaml:"primary_section,omitempty"`
	Sections             []string                `yaml:"sections"`
	RequiredSections     []string                `yaml:"required_sections,omitempty"`
	StructuredFields     []StructuredField       `yaml:"structured_fields,omitempty"`
	VisibilityDefaults   VisibilityDefaults      `yaml:"visibility_defaults,omitempty"`
	StatusVocabulary     string                  `yaml:"status_vocabulary,omitempty"`
	RelationshipsAllowed []RelationshipAllowance `yaml:"relationships_allowed,omitempty"`
}

type VisibilityDefaults struct {
	Sections map[string]string `yaml:"sections,omitempty"`
	Fields   map[string]string `yaml:"fields,omitempty"`
}

type StructuredField struct {
	Name        string `yaml:"name"`
	Type        string `yaml:"type"`
	AppliesWhen string `yaml:"applies_when,omitempty"`
}

type RelationshipAllowance struct {
	To    StringList `yaml:"to"`
	Types StringList `yaml:"types"`
}

type RelationshipType struct {
	Name      string     `yaml:"name"`
	Symmetric bool       `yaml:"symmetric"`
	From      string     `yaml:"from"`
	To        StringList `yaml:"to"`
	Qualifier string     `yaml:"qualifier,omitempty"`
}

type ContinuityRule struct {
	Name        string `yaml:"name"`
	Severity    string `yaml:"severity"`
	Description string `yaml:"description"`
}

type StringList []string

func (l *StringList) UnmarshalYAML(unmarshal func(any) error) error {
	var many []string
	if err := unmarshal(&many); err == nil {
		*l = many
		return nil
	}
	var one string
	if err := unmarshal(&one); err == nil {
		if strings.TrimSpace(one) == "" {
			*l = nil
		} else {
			*l = []string{one}
		}
		return nil
	}
	return fmt.Errorf("expected string or list of strings")
}

func (l StringList) MarshalYAML() (any, error) {
	if len(l) == 1 {
		return l[0], nil
	}
	return []string(l), nil
}

func (s Schema) EntityTypeIDs() []string {
	ids := make([]string, 0, len(s.EntityTypes))
	for id := range s.EntityTypes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (s Schema) StatusVocabularyForEntity(entityType string) ([]string, bool) {
	def, ok := s.EntityTypes[entityType]
	if !ok || def.StatusVocabulary == "" {
		return nil, false
	}
	values, ok := s.StatusVocabularies[def.StatusVocabulary]
	if !ok {
		return nil, false
	}
	return append([]string(nil), values...), true
}

func (s Schema) ValidateEntityStatus(entityType string, status *string) error {
	def, ok := s.EntityTypes[entityType]
	if !ok {
		return nil
	}
	if def.StatusVocabulary == "" {
		if status != nil && strings.TrimSpace(*status) != "" {
			return fmt.Errorf("%s status must be null", entityType)
		}
		return nil
	}
	if status == nil || strings.TrimSpace(*status) == "" {
		return fmt.Errorf("%s status is required", entityType)
	}
	wanted := strings.TrimSpace(*status)
	values := s.StatusVocabularies[def.StatusVocabulary]
	for _, value := range values {
		if value == wanted {
			return nil
		}
	}
	return fmt.Errorf("%s status %q is not valid", entityType, wanted)
}

func (s *Schema) normalize() {
	if s.Version == 0 {
		s.Version = CurrentVersion
	}
	if s.StatusVocabularies == nil {
		s.StatusVocabularies = make(map[string][]string)
	}
	if s.EntityTypes == nil {
		s.EntityTypes = make(map[string]EntityType)
	}
	for id, def := range s.EntityTypes {
		if def.DisplayName == "" {
			def.DisplayName = displayName(id)
		}
		s.EntityTypes[id] = def
	}
}

func displayName(id string) string {
	parts := strings.Split(id, "_")
	for i, part := range parts {
		if part == "" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}
