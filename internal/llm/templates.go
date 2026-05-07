package llm

import (
	"bytes"
	"fmt"
	"text/template"
)

func RenderTemplate(name string, source string, data any) (string, error) {
	tmpl, err := template.New(name).Option("missingkey=error").Parse(source)
	if err != nil {
		return "", fmt.Errorf("parse prompt template %q: %w", name, err)
	}
	var out bytes.Buffer
	if err := tmpl.Execute(&out, data); err != nil {
		return "", fmt.Errorf("render prompt template %q: %w", name, err)
	}
	return out.String(), nil
}
