package schema

import (
	"fmt"
	"sort"
	"strings"
)

func (s Schema) PromptFragment() string {
	var b strings.Builder
	fmt.Fprintf(&b, "This campaign uses Threadkeep schema version %d.\n\n", s.Version)
	b.WriteString("Entity types:\n")
	for _, id := range s.EntityTypeIDs() {
		def := s.EntityTypes[id]
		fmt.Fprintf(&b, "- %s", id)
		if def.DisplayName != "" {
			fmt.Fprintf(&b, " (%s)", def.DisplayName)
		}
		if len(def.Sections) > 0 {
			fmt.Fprintf(&b, ": sections [%s]", strings.Join(def.Sections, ", "))
		}
		if values, ok := s.StatusVocabularyForEntity(id); ok {
			fmt.Fprintf(&b, "; status one of [%s]", strings.Join(values, ", "))
		} else {
			b.WriteString("; no status")
		}
		b.WriteByte('\n')
	}

	if len(s.RelationshipTypes) > 0 {
		b.WriteString("\nRelationship types:\n")
		relationships := append([]RelationshipType(nil), s.RelationshipTypes...)
		sort.SliceStable(relationships, func(i, j int) bool {
			return relationships[i].Name < relationships[j].Name
		})
		for _, rel := range relationships {
			targets := []string(rel.To)
			if len(targets) == 0 {
				targets = []string{"any"}
			}
			symmetry := "directed"
			if rel.Symmetric {
				symmetry = "symmetric"
			}
			fmt.Fprintf(&b, "- %s: %s, %s -> %s", rel.Name, symmetry, rel.From, strings.Join(targets, "|"))
			if rel.Qualifier != "" {
				fmt.Fprintf(&b, ", qualifier %s", rel.Qualifier)
			}
			b.WriteByte('\n')
		}
	}

	if s.Tone.Voice != "" || s.Tone.Style != "" || s.Tone.Example != "" {
		b.WriteString("\nTone for generated prose:\n")
		if s.Tone.Voice != "" {
			fmt.Fprintf(&b, "- voice: %s\n", s.Tone.Voice)
		}
		if s.Tone.Style != "" {
			fmt.Fprintf(&b, "- style: %s\n", s.Tone.Style)
		}
		if s.Tone.Example != "" {
			fmt.Fprintf(&b, "- example: %s\n", strings.TrimSpace(s.Tone.Example))
		}
	}

	if len(s.ContinuityRules) > 0 {
		b.WriteString("\nContinuity rules:\n")
		for _, rule := range s.ContinuityRules {
			fmt.Fprintf(&b, "- %s (%s): %s\n", rule.Name, rule.Severity, strings.TrimSpace(rule.Description))
		}
	}

	return strings.TrimRight(b.String(), "\n")
}
