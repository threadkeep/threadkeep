package storage

type schemaForValidation interface {
	ValidateEntityStatus(entityType string, status *string) error
}

func validateEntityStatus(effective schemaForValidation, entityType EntityType, status *string) error {
	return effective.ValidateEntityStatus(string(entityType), status)
}
