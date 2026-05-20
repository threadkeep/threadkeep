package schema

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

type statusVocabularyOverride struct {
	Values    []string
	AddValues []string
}

type linkingOverride struct {
	FuzzyMatchThreshold    *float64 `yaml:"fuzzy_match_threshold"`
	AmbiguityPicker        *bool    `yaml:"ambiguity_picker"`
	UnresolvedCreatesDraft *bool    `yaml:"unresolved_creates_draft"`
}

func (o *statusVocabularyOverride) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.SequenceNode:
		var values []string
		if err := value.Decode(&values); err != nil {
			return err
		}
		o.Values = values
		return nil
	case yaml.MappingNode:
		var raw struct {
			AddValues []string `yaml:"add_values"`
		}
		if err := value.Decode(&raw); err != nil {
			return err
		}
		o.AddValues = raw.AddValues
		return nil
	default:
		return fmt.Errorf("expected list or add_values mapping")
	}
}

type entityTypeOverride struct {
	AddSections          []string                `yaml:"add_sections"`
	AddFields            []StructuredField       `yaml:"add_fields"`
	FolderAliases        []string                `yaml:"folder_aliases"`
	IndexColumns         []string                `yaml:"index_columns"`
	PrimarySection       *string                 `yaml:"primary_section"`
	VisibilityDefaults   *VisibilityDefaults     `yaml:"visibility_defaults"`
	StatusVocabulary     *string                 `yaml:"status_vocabulary"`
	DisplayName          *string                 `yaml:"display_name"`
	RelationshipsAllowed []RelationshipAllowance `yaml:"relationships_allowed"`
}

type entityTypesCustomization struct {
	Add      []namedEntityType
	Override map[string]entityTypeOverride
}

type namedEntityType struct {
	Name       string `yaml:"name"`
	EntityType `yaml:",inline"`
}

func (c *entityTypesCustomization) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("expected entity_types mapping")
	}
	c.Override = make(map[string]entityTypeOverride)
	for i := 0; i < len(value.Content); i += 2 {
		key := value.Content[i].Value
		node := value.Content[i+1]
		if key == "add" {
			if err := node.Decode(&c.Add); err != nil {
				return err
			}
			continue
		}
		var override entityTypeOverride
		if err := node.Decode(&override); err != nil {
			return err
		}
		c.Override[key] = override
	}
	return nil
}

type relationshipTypesCustomization struct {
	Add []RelationshipType `yaml:"add"`
}

type continuityRulesCustomization struct {
	Disable []string         `yaml:"disable"`
	Add     []ContinuityRule `yaml:"add"`
}

func applyCustomization(effective *Schema, name string, path string, data []byte) ([]Diagnostic, error) {
	switch name {
	case "core.yaml":
		return applyCoreCustomization(effective, path, data)
	case "entity_types.yaml":
		return applyEntityTypeCustomization(effective, path, data)
	case "relationships.yaml":
		return applyRelationshipCustomization(effective, path, data)
	case "continuity_rules.yaml":
		return applyContinuityCustomization(effective, path, data)
	case "voice.yaml":
		return applyVoiceCustomization(effective, path, data)
	default:
		return nil, nil
	}
}

func applyCoreCustomization(effective *Schema, path string, data []byte) ([]Diagnostic, error) {
	var raw struct {
		StatusVocabularies map[string]statusVocabularyOverride `yaml:"status_vocabularies"`
		Linking            *linkingOverride                    `yaml:"linking"`
	}
	if err := unmarshalCustom(path, data, &raw); err != nil {
		return nil, err
	}
	for id, override := range raw.StatusVocabularies {
		if len(override.Values) > 0 {
			effective.StatusVocabularies[id] = uniqueStrings(override.Values)
		}
		if len(override.AddValues) > 0 {
			effective.StatusVocabularies[id] = appendUnique(effective.StatusVocabularies[id], override.AddValues...)
		}
	}
	if raw.Linking != nil {
		if raw.Linking.FuzzyMatchThreshold != nil {
			effective.Linking.FuzzyMatchThreshold = *raw.Linking.FuzzyMatchThreshold
		}
		if raw.Linking.AmbiguityPicker != nil {
			effective.Linking.AmbiguityPicker = *raw.Linking.AmbiguityPicker
		}
		if raw.Linking.UnresolvedCreatesDraft != nil {
			effective.Linking.UnresolvedCreatesDraft = *raw.Linking.UnresolvedCreatesDraft
		}
	}
	return nil, nil
}

func applyEntityTypeCustomization(effective *Schema, path string, data []byte) ([]Diagnostic, error) {
	var raw struct {
		EntityTypes entityTypesCustomization `yaml:"entity_types"`
	}
	if err := unmarshalCustom(path, data, &raw); err != nil {
		return nil, err
	}
	var warnings []Diagnostic
	for id, override := range raw.EntityTypes.Override {
		def, ok := effective.EntityTypes[id]
		if !ok {
			warnings = append(warnings, Diagnostic{File: path, Message: fmt.Sprintf("entity type %q does not exist; override ignored", id)})
			continue
		}
		def.Sections = appendUnique(def.Sections, override.AddSections...)
		def.StructuredFields = appendFields(def.StructuredFields, override.AddFields...)
		def.FolderAliases = appendUnique(def.FolderAliases, override.FolderAliases...)
		def.RelationshipsAllowed = append(def.RelationshipsAllowed, override.RelationshipsAllowed...)
		if override.IndexColumns != nil {
			def.IndexColumns = uniqueStrings(override.IndexColumns)
		}
		if override.PrimarySection != nil {
			def.PrimarySection = strings.TrimSpace(*override.PrimarySection)
		}
		if override.VisibilityDefaults != nil {
			def.VisibilityDefaults = mergeVisibilityDefaults(def.VisibilityDefaults, *override.VisibilityDefaults)
		}
		if override.StatusVocabulary != nil {
			def.StatusVocabulary = strings.TrimSpace(*override.StatusVocabulary)
		}
		if override.DisplayName != nil {
			def.DisplayName = strings.TrimSpace(*override.DisplayName)
		}
		effective.EntityTypes[id] = def
	}
	for _, added := range raw.EntityTypes.Add {
		id := strings.TrimSpace(added.Name)
		if id == "" {
			return nil, fmt.Errorf("%s: added entity type requires name", path)
		}
		def := added.EntityType
		if len(def.Sections) == 0 {
			return nil, fmt.Errorf("%s: added entity type %q requires sections", path, id)
		}
		if def.DisplayName == "" {
			def.DisplayName = displayName(id)
		}
		effective.EntityTypes[id] = def
	}
	return warnings, nil
}

func mergeVisibilityDefaults(base VisibilityDefaults, override VisibilityDefaults) VisibilityDefaults {
	if len(override.Sections) > 0 {
		if base.Sections == nil {
			base.Sections = make(map[string]string, len(override.Sections))
		}
		for key, value := range override.Sections {
			base.Sections[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	if len(override.Fields) > 0 {
		if base.Fields == nil {
			base.Fields = make(map[string]string, len(override.Fields))
		}
		for key, value := range override.Fields {
			base.Fields[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return base
}

func applyRelationshipCustomization(effective *Schema, path string, data []byte) ([]Diagnostic, error) {
	var raw struct {
		RelationshipTypes relationshipTypesCustomization `yaml:"relationship_types"`
	}
	if err := unmarshalCustom(path, data, &raw); err != nil {
		return nil, err
	}
	effective.RelationshipTypes = append(effective.RelationshipTypes, raw.RelationshipTypes.Add...)
	return nil, nil
}

func applyContinuityCustomization(effective *Schema, path string, data []byte) ([]Diagnostic, error) {
	var raw struct {
		ContinuityRules continuityRulesCustomization `yaml:"continuity_rules"`
	}
	if err := unmarshalCustom(path, data, &raw); err != nil {
		return nil, err
	}
	if len(raw.ContinuityRules.Disable) > 0 {
		disabled := make(map[string]bool, len(raw.ContinuityRules.Disable))
		for _, name := range raw.ContinuityRules.Disable {
			disabled[name] = true
		}
		filtered := effective.ContinuityRules[:0]
		for _, rule := range effective.ContinuityRules {
			if !disabled[rule.Name] {
				filtered = append(filtered, rule)
			}
		}
		effective.ContinuityRules = filtered
	}
	effective.ContinuityRules = append(effective.ContinuityRules, raw.ContinuityRules.Add...)
	return nil, nil
}

func applyVoiceCustomization(effective *Schema, path string, data []byte) ([]Diagnostic, error) {
	var raw struct {
		Tone ToneConfig `yaml:"tone"`
	}
	if err := unmarshalCustom(path, data, &raw); err != nil {
		return nil, err
	}
	if raw.Tone.Voice != "" {
		effective.Tone.Voice = raw.Tone.Voice
	}
	if raw.Tone.Style != "" {
		effective.Tone.Style = raw.Tone.Style
	}
	if raw.Tone.Example != "" {
		effective.Tone.Example = raw.Tone.Example
	}
	return nil, nil
}

func unmarshalCustom(path string, data []byte, into any) error {
	if err := yaml.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func appendFields(existing []StructuredField, additions ...StructuredField) []StructuredField {
	seen := make(map[string]bool, len(existing)+len(additions))
	for _, field := range existing {
		seen[field.Name] = true
	}
	for _, field := range additions {
		if seen[field.Name] {
			continue
		}
		existing = append(existing, field)
		seen[field.Name] = true
	}
	return existing
}

func appendUnique(existing []string, additions ...string) []string {
	seen := make(map[string]bool, len(existing)+len(additions))
	for _, value := range existing {
		seen[value] = true
	}
	for _, value := range additions {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		existing = append(existing, value)
		seen[value] = true
	}
	return existing
}

func uniqueStrings(values []string) []string {
	return appendUnique(nil, values...)
}
