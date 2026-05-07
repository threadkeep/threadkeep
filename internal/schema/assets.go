package schema

import "embed"

//go:embed default.yaml meta_schema.json
var embeddedFiles embed.FS

func MetaSchemaJSON() ([]byte, error) {
	return embeddedFiles.ReadFile("meta_schema.json")
}
