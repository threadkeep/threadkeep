package schema

import (
	"fmt"
	"strings"
)

type Diagnostic struct {
	File    string
	Line    int
	Message string
}

func (d Diagnostic) Error() string {
	if d.File != "" && d.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", d.File, d.Line, d.Message)
	}
	if d.File != "" {
		return fmt.Sprintf("%s: %s", d.File, d.Message)
	}
	return d.Message
}

type ValidationError struct {
	Diagnostics []Diagnostic
}

func (e ValidationError) Error() string {
	if len(e.Diagnostics) == 0 {
		return "schema validation failed"
	}
	if len(e.Diagnostics) == 1 {
		return e.Diagnostics[0].Error()
	}
	return fmt.Sprintf("schema validation failed with %d errors: %s", len(e.Diagnostics), e.Diagnostics[0].Error())
}

func (s Schema) Validate() error {
	var diagnostics []Diagnostic
	if s.Version <= 0 {
		diagnostics = append(diagnostics, Diagnostic{Message: "version must be positive"})
	}
	if len(s.EntityTypes) == 0 {
		diagnostics = append(diagnostics, Diagnostic{Message: "at least one entity type is required"})
	}

	for vocabularyID, values := range s.StatusVocabularies {
		if strings.TrimSpace(vocabularyID) == "" {
			diagnostics = append(diagnostics, Diagnostic{Message: "status vocabulary id is required"})
			continue
		}
		seen := make(map[string]bool, len(values))
		for _, value := range values {
			if strings.TrimSpace(value) == "" {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("status vocabulary %q contains an empty value", vocabularyID)})
				continue
			}
			if seen[value] {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("status vocabulary %q contains duplicate value %q", vocabularyID, value)})
			}
			seen[value] = true
		}
		if len(values) == 0 {
			diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("status vocabulary %q must contain at least one value", vocabularyID)})
		}
	}

	for id, def := range s.EntityTypes {
		if strings.TrimSpace(id) == "" {
			diagnostics = append(diagnostics, Diagnostic{Message: "entity type id is required"})
			continue
		}
		if len(def.Sections) == 0 {
			diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q must define at least one section", id)})
		}
		sections := make(map[string]bool, len(def.Sections))
		for _, section := range def.Sections {
			if strings.TrimSpace(section) == "" {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q contains an empty section", id)})
				continue
			}
			if sections[section] {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q contains duplicate section %q", id, section)})
			}
			sections[section] = true
		}
		for _, required := range def.RequiredSections {
			if !sections[required] {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q requires unknown section %q", id, required)})
			}
		}
		if def.PrimarySection != "" && !sections[def.PrimarySection] {
			diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q uses unknown primary section %q", id, def.PrimarySection)})
		}
		for section, visibility := range def.VisibilityDefaults.Sections {
			if !sections[section] {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q visibility default references unknown section %q", id, section)})
			}
			if !validVisibilityDefault(visibility) {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q section %q has invalid visibility %q", id, section, visibility)})
			}
		}
		if def.StatusVocabulary != "" {
			if _, ok := s.StatusVocabularies[def.StatusVocabulary]; !ok {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q references unknown status vocabulary %q", id, def.StatusVocabulary)})
			}
		}
		fields := make(map[string]bool, len(def.StructuredFields))
		for _, field := range def.StructuredFields {
			if strings.TrimSpace(field.Name) == "" {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q contains structured field without a name", id)})
				continue
			}
			if strings.TrimSpace(field.Type) == "" {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q field %q has no type", id, field.Name)})
			}
			if fields[field.Name] {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q contains duplicate field %q", id, field.Name)})
			}
			fields[field.Name] = true
		}
		for field, visibility := range def.VisibilityDefaults.Fields {
			if !fields[field] {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q visibility default references unknown field %q", id, field)})
			}
			if !validVisibilityDefault(visibility) {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("entity type %q field %q has invalid visibility %q", id, field, visibility)})
			}
		}
	}

	relationshipNames := make(map[string]bool, len(s.RelationshipTypes))
	for _, rel := range s.RelationshipTypes {
		if strings.TrimSpace(rel.Name) == "" {
			diagnostics = append(diagnostics, Diagnostic{Message: "relationship type name is required"})
			continue
		}
		if relationshipNames[rel.Name] {
			diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("duplicate relationship type %q", rel.Name)})
		}
		relationshipNames[rel.Name] = true
		if !s.validRelationshipEndpoint(rel.From) {
			diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("relationship %q references unknown from entity type %q", rel.Name, rel.From)})
		}
		if len(rel.To) == 0 {
			diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("relationship %q must define at least one target type", rel.Name)})
		}
		for _, target := range rel.To {
			if !s.validRelationshipEndpoint(target) {
				diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("relationship %q references unknown target entity type %q", rel.Name, target)})
			}
		}
	}

	for _, rule := range s.ContinuityRules {
		if strings.TrimSpace(rule.Name) == "" {
			diagnostics = append(diagnostics, Diagnostic{Message: "continuity rule name is required"})
		}
		switch rule.Severity {
		case "error", "warn", "info":
		default:
			diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("continuity rule %q has invalid severity %q", rule.Name, rule.Severity)})
		}
		if strings.TrimSpace(rule.Description) == "" {
			diagnostics = append(diagnostics, Diagnostic{Message: fmt.Sprintf("continuity rule %q must include a description", rule.Name)})
		}
	}

	if len(diagnostics) > 0 {
		return ValidationError{Diagnostics: diagnostics}
	}
	return nil
}

func validVisibilityDefault(value string) bool {
	switch strings.TrimSpace(value) {
	case "dm_only", "public":
		return true
	default:
		return false
	}
}

func (s Schema) validRelationshipEndpoint(endpoint string) bool {
	if endpoint == "any" {
		return true
	}
	_, ok := s.EntityTypes[endpoint]
	return ok
}
