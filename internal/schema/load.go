package schema

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type LoadResult struct {
	Schema      Schema
	Warnings    []Diagnostic
	CustomFiles []string
}

func LoadDefault() (Schema, error) {
	data, err := embeddedFiles.ReadFile("default.yaml")
	if err != nil {
		return Schema{}, fmt.Errorf("read embedded default schema: %w", err)
	}
	var effective Schema
	if err := yaml.Unmarshal(data, &effective); err != nil {
		return Schema{}, fmt.Errorf("parse embedded default schema: %w", err)
	}
	effective.normalize()
	if err := effective.Validate(); err != nil {
		return Schema{}, err
	}
	return effective, nil
}

func LoadCampaign(root string) (LoadResult, error) {
	effective, err := LoadDefault()
	if err != nil {
		return LoadResult{}, err
	}
	result := LoadResult{Schema: effective}
	customDir := filepath.Join(root, "schema", "custom")
	for _, name := range []string{"core.yaml", "entity_types.yaml", "relationships.yaml", "continuity_rules.yaml", "voice.yaml"} {
		path := filepath.Join(customDir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return LoadResult{}, fmt.Errorf("read schema customization %s: %w", path, err)
		}
		if len(bytes.TrimSpace(data)) == 0 {
			result.CustomFiles = append(result.CustomFiles, path)
			continue
		}
		warnings, err := applyCustomization(&effective, name, path, data)
		if err != nil {
			return LoadResult{}, err
		}
		result.Warnings = append(result.Warnings, warnings...)
		result.CustomFiles = append(result.CustomFiles, path)
	}
	effective.normalize()
	if err := effective.Validate(); err != nil {
		return LoadResult{}, err
	}
	result.Schema = effective
	return result, nil
}

func MarshalEffective(s Schema) ([]byte, error) {
	s.normalize()
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return yaml.Marshal(s)
}

func WriteEffective(root string, s Schema) (string, error) {
	data, err := MarshalEffective(s)
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, "schema", ".effective.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create schema directory: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("write effective schema: %w", err)
	}
	return path, nil
}
