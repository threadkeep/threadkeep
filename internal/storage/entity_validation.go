package storage

import "fmt"

var defaultStatusVocabularies = map[EntityType]map[string]bool{
	EntityTypeNPC: {
		"alive":     true,
		"dead":      true,
		"missing":   true,
		"unknown":   true,
		"in_hiding": true,
	},
	EntityTypePC: {
		"active":   true,
		"retired":  true,
		"dead":     true,
		"departed": true,
	},
	EntityTypeLocation: {
		"intact":    true,
		"damaged":   true,
		"destroyed": true,
		"abandoned": true,
		"hidden":    true,
		"lost":      true,
	},
	EntityTypeFaction: {
		"active":     true,
		"fragmented": true,
		"dissolved":  true,
		"hidden":     true,
		"defeated":   true,
	},
	EntityTypeItem: {
		"in_use":    true,
		"hidden":    true,
		"lost":      true,
		"destroyed": true,
		"sealed":    true,
	},
	EntityTypePlotThread: {
		"open":      true,
		"advancing": true,
		"dormant":   true,
		"resolved":  true,
		"abandoned": true,
	},
	EntityTypeLoreConcept: {
		"established":  true,
		"hypothesized": true,
		"retconned":    true,
	},
}

func validateEntityStatus(entityType EntityType, status *string) error {
	if entityType == EntityTypeSession {
		if status != nil {
			return fmt.Errorf("session status must be null")
		}
		return nil
	}

	vocabulary, ok := defaultStatusVocabularies[entityType]
	if !ok {
		return nil
	}
	if status == nil || *status == "" {
		return fmt.Errorf("%s status is required", entityType)
	}
	if !vocabulary[*status] {
		return fmt.Errorf("%s status %q is not valid", entityType, *status)
	}
	return nil
}
