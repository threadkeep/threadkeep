package ingest

import "embed"

//go:embed prompts/*.tmpl
var embeddedPrompts embed.FS
