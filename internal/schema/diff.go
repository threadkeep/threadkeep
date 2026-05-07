package schema

import (
	"fmt"
	"sort"
)

type DiffChange struct {
	Kind        string
	Path        string
	Description string
}

func Diff(from Schema, to Schema) []DiffChange {
	var changes []DiffChange

	for _, id := range sortedKeys(from.EntityTypes) {
		if _, ok := to.EntityTypes[id]; !ok {
			changes = append(changes, DiffChange{
				Kind:        "removed",
				Path:        "entity_types." + id,
				Description: fmt.Sprintf("entity type %q was removed", id),
			})
		}
	}
	for _, id := range sortedKeys(to.EntityTypes) {
		if _, ok := from.EntityTypes[id]; !ok {
			changes = append(changes, DiffChange{
				Kind:        "added",
				Path:        "entity_types." + id,
				Description: fmt.Sprintf("entity type %q was added", id),
			})
		}
	}

	for _, id := range sortedKeys(from.StatusVocabularies) {
		oldValues := set(from.StatusVocabularies[id])
		newValues, ok := to.StatusVocabularies[id]
		if !ok {
			changes = append(changes, DiffChange{
				Kind:        "removed",
				Path:        "status_vocabularies." + id,
				Description: fmt.Sprintf("status vocabulary %q was removed", id),
			})
			continue
		}
		for _, value := range sortedValues(oldValues) {
			if !containsString(newValues, value) {
				changes = append(changes, DiffChange{
					Kind:        "removed",
					Path:        "status_vocabularies." + id + "." + value,
					Description: fmt.Sprintf("status value %q was removed from %q", value, id),
				})
			}
		}
	}
	for _, id := range sortedKeys(to.StatusVocabularies) {
		oldValues, ok := from.StatusVocabularies[id]
		if !ok {
			changes = append(changes, DiffChange{
				Kind:        "added",
				Path:        "status_vocabularies." + id,
				Description: fmt.Sprintf("status vocabulary %q was added", id),
			})
			continue
		}
		oldSet := set(oldValues)
		for _, value := range to.StatusVocabularies[id] {
			if !oldSet[value] {
				changes = append(changes, DiffChange{
					Kind:        "added",
					Path:        "status_vocabularies." + id + "." + value,
					Description: fmt.Sprintf("status value %q was added to %q", value, id),
				})
			}
		}
	}

	changes = appendNameDiffs(changes, "relationship_types", relationshipNames(from.RelationshipTypes), relationshipNames(to.RelationshipTypes))
	changes = appendNameDiffs(changes, "continuity_rules", continuityRuleNames(from.ContinuityRules), continuityRuleNames(to.ContinuityRules))

	sort.SliceStable(changes, func(i, j int) bool {
		if changes[i].Path == changes[j].Path {
			return changes[i].Kind < changes[j].Kind
		}
		return changes[i].Path < changes[j].Path
	})
	return changes
}

func appendNameDiffs(changes []DiffChange, path string, oldNames map[string]bool, newNames map[string]bool) []DiffChange {
	for _, name := range sortedValues(oldNames) {
		if !newNames[name] {
			changes = append(changes, DiffChange{
				Kind:        "removed",
				Path:        path + "." + name,
				Description: fmt.Sprintf("%s %q was removed", path, name),
			})
		}
	}
	for _, name := range sortedValues(newNames) {
		if !oldNames[name] {
			changes = append(changes, DiffChange{
				Kind:        "added",
				Path:        path + "." + name,
				Description: fmt.Sprintf("%s %q was added", path, name),
			})
		}
	}
	return changes
}

func relationshipNames(values []RelationshipType) map[string]bool {
	names := make(map[string]bool, len(values))
	for _, value := range values {
		names[value.Name] = true
	}
	return names
}

func continuityRuleNames(values []ContinuityRule) map[string]bool {
	names := make(map[string]bool, len(values))
	for _, value := range values {
		names[value.Name] = true
	}
	return names
}

func set(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[value] = true
	}
	return out
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedValues(values map[string]bool) []string {
	out := make([]string, 0, len(values))
	for value := range values {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
