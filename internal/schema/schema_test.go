package schema

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDefaultSchema(t *testing.T) {
	effective, err := LoadDefault()
	if err != nil {
		t.Fatalf("load default: %v", err)
	}
	if effective.Version != CurrentVersion {
		t.Fatalf("version = %d, want %d", effective.Version, CurrentVersion)
	}
	if len(effective.EntityTypes) != 8 {
		t.Fatalf("entity types = %d, want 8", len(effective.EntityTypes))
	}
	if got := strings.Join(effective.EntityTypes["npc"].IndexColumns, ","); got != "name,status,current_location,last_touched" {
		t.Fatalf("npc index columns = %q", got)
	}
	if got := strings.Join(effective.EntityTypes["session"].IndexColumns, ","); got != "name,status,date" {
		t.Fatalf("session index columns = %q", got)
	}
	if got := effective.EntityTypes["npc"].PrimarySection; got != "identity" {
		t.Fatalf("npc primary section = %q, want identity", got)
	}
	if got := effective.EntityTypes["plot_thread"].PrimarySection; got != "summary" {
		t.Fatalf("plot thread primary section = %q, want summary", got)
	}
	for _, entityType := range []string{"npc", "pc", "location", "faction", "item", "plot_thread", "session", "lore_concept"} {
		if !containsField(effective.EntityTypes[entityType].StructuredFields, "visibility", "visibility") {
			t.Fatalf("%s structured fields should include visibility", entityType)
		}
	}
	if got := effective.EntityTypes["npc"].VisibilityDefaults.Sections["identity"]; got != "public" {
		t.Fatalf("npc identity visibility = %q, want public", got)
	}
	if got := effective.EntityTypes["npc"].VisibilityDefaults.Sections["dm_notes"]; got != "dm_only" {
		t.Fatalf("npc dm_notes visibility = %q, want dm_only", got)
	}
	if got := effective.EntityTypes["session"].VisibilityDefaults.Sections["raw_notes"]; got != "dm_only" {
		t.Fatalf("session raw_notes visibility = %q, want dm_only", got)
	}
	if err := effective.ValidateEntityStatus("npc", strPtr("alive")); err != nil {
		t.Fatalf("validate npc status: %v", err)
	}
	if err := effective.ValidateEntityStatus("session", strPtr("draft")); err != nil {
		t.Fatalf("validate session status: %v", err)
	}
	if err := effective.ValidateEntityStatus("session", strPtr("review_failed")); err != nil {
		t.Fatalf("validate failed review session status: %v", err)
	}
	if err := effective.ValidateEntityStatus("session", strPtr("recorded")); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("session status err = %v, want not valid", err)
	}
	if prompt := effective.PromptFragment(); !strings.Contains(prompt, "Entity types:") || !strings.Contains(prompt, "dead_npc_speaking") {
		t.Fatalf("prompt fragment missing expected content:\n%s", prompt)
	}
	meta, err := MetaSchemaJSON()
	if err != nil {
		t.Fatalf("load meta-schema: %v", err)
	}
	if !strings.Contains(string(meta), "Threadkeep Custom Schema Files") {
		t.Fatalf("meta-schema missing title")
	}
}

func TestLoadCampaignMergesCustomizations(t *testing.T) {
	root := t.TempDir()
	customDir := filepath.Join(root, "schema", "custom")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		t.Fatalf("mkdir custom schema: %v", err)
	}
	writeFile(t, filepath.Join(customDir, "core.yaml"), `
linking:
  fuzzy_match_threshold: 0.9
  ambiguity_picker: true
  unresolved_creates_draft: false
`)
	writeFile(t, filepath.Join(customDir, "entity_types.yaml"), `
entity_types:
  npc:
    add_sections: [noble_titles]
    index_columns: [name, noble_title, status]
    primary_section: noble_titles
    visibility_defaults:
      sections:
        noble_titles: public
      fields:
        noble_title: public
    add_status_values: [politically_disgraced]
    add_fields:
      - name: noble_title
        type: string
  add:
    - name: deity
      display_name: Deity
      folder_aliases: [deities]
      index_columns: [name, status, domains]
      primary_section: domains
      sections: [identity, domains, worshippers, history, dm_notes]
      required_sections: [identity]
      status_values: [active, slumbering, dead]
`)
	writeFile(t, filepath.Join(customDir, "relationships.yaml"), `
relationship_types:
  add:
    - name: worshipped_by
      symmetric: false
      from: deity
      to: [npc, faction]
`)
	writeFile(t, filepath.Join(customDir, "continuity_rules.yaml"), `
continuity_rules:
  disable: [implicit_entity_long_referenced]
  add:
    - name: no_divine_resurrection
      severity: warn
      description: Dead gods do not return without an explicit omen.
`)
	writeFile(t, filepath.Join(customDir, "voice.yaml"), `
tone:
  voice: past_tense_third_person
  style: direct, ominous
  example: |
    The omen appeared once. No one understood it yet.
`)

	loaded, err := LoadCampaign(root)
	if err != nil {
		t.Fatalf("load campaign schema: %v", err)
	}
	if len(loaded.CustomFiles) != 5 {
		t.Fatalf("custom files = %d, want 5", len(loaded.CustomFiles))
	}
	if err := loaded.Schema.ValidateEntityStatus("npc", strPtr("politically_disgraced")); err != nil {
		t.Fatalf("custom npc status should validate: %v", err)
	}
	if err := loaded.Schema.ValidateEntityStatus("deity", strPtr("slumbering")); err != nil {
		t.Fatalf("custom deity status should validate: %v", err)
	}
	if _, ok := loaded.Schema.EntityTypes["deity"]; !ok {
		t.Fatal("custom deity entity type missing")
	}
	if !contains(loaded.Schema.EntityTypes["npc"].Sections, "noble_titles") {
		t.Fatalf("npc sections = %#v, want noble_titles", loaded.Schema.EntityTypes["npc"].Sections)
	}
	if got := strings.Join(loaded.Schema.EntityTypes["npc"].IndexColumns, ","); got != "name,noble_title,status" {
		t.Fatalf("custom npc index columns = %q", got)
	}
	if got := loaded.Schema.EntityTypes["npc"].PrimarySection; got != "noble_titles" {
		t.Fatalf("custom npc primary section = %q, want noble_titles", got)
	}
	if got := loaded.Schema.EntityTypes["npc"].VisibilityDefaults.Sections["noble_titles"]; got != "public" {
		t.Fatalf("custom npc noble_titles visibility = %q, want public", got)
	}
	if got := loaded.Schema.EntityTypes["npc"].VisibilityDefaults.Fields["noble_title"]; got != "public" {
		t.Fatalf("custom npc noble_title field visibility = %q, want public", got)
	}
	if got := strings.Join(loaded.Schema.EntityTypes["deity"].IndexColumns, ","); got != "name,status,domains" {
		t.Fatalf("custom deity index columns = %q", got)
	}
	if got := loaded.Schema.EntityTypes["deity"].PrimarySection; got != "domains" {
		t.Fatalf("custom deity primary section = %q, want domains", got)
	}
	if containsRule(loaded.Schema.ContinuityRules, "implicit_entity_long_referenced") {
		t.Fatal("disabled continuity rule still present")
	}
	if !containsRule(loaded.Schema.ContinuityRules, "no_divine_resurrection") {
		t.Fatal("custom continuity rule missing")
	}
	if _, err := os.Stat(filepath.Join(root, "schema", ".effective.yaml")); !os.IsNotExist(err) {
		t.Fatalf("LoadCampaign wrote .effective.yaml; err=%v", err)
	}

	path, err := WriteEffective(root, loaded.Schema)
	if err != nil {
		t.Fatalf("write effective: %v", err)
	}
	if filepath.Base(path) != ".effective.yaml" {
		t.Fatalf("effective path = %s", path)
	}
}

func TestSchemaRejectsInvalidPrimarySection(t *testing.T) {
	effective, err := LoadDefault()
	if err != nil {
		t.Fatalf("load default: %v", err)
	}
	npc := effective.EntityTypes["npc"]
	npc.PrimarySection = "rumors"
	effective.EntityTypes["npc"] = npc

	err = effective.Validate()
	if err == nil || !strings.Contains(err.Error(), `unknown primary section "rumors"`) {
		t.Fatalf("validate err = %v, want unknown primary section", err)
	}
}

func TestSchemaRejectsInvalidVisibilityDefault(t *testing.T) {
	effective, err := LoadDefault()
	if err != nil {
		t.Fatalf("load default: %v", err)
	}
	npc := effective.EntityTypes["npc"]
	npc.VisibilityDefaults.Sections["identity"] = "party_only"
	effective.EntityTypes["npc"] = npc

	err = effective.Validate()
	if err == nil || !strings.Contains(err.Error(), `invalid visibility "party_only"`) {
		t.Fatalf("validate err = %v, want invalid visibility", err)
	}
}

func TestLoadCampaignRejectsInvalidCustomSchema(t *testing.T) {
	root := t.TempDir()
	customDir := filepath.Join(root, "schema", "custom")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		t.Fatalf("mkdir custom schema: %v", err)
	}
	writeFile(t, filepath.Join(customDir, "relationships.yaml"), `
relationship_types:
  add:
    - name: impossible
      symmetric: false
      from: dragon
      to: npc
`)

	_, err := LoadCampaign(root)
	if err == nil || !strings.Contains(err.Error(), "unknown from entity type") {
		t.Fatalf("invalid schema err = %v, want unknown from entity type", err)
	}
}

func TestDiffReportsSchemaAdditions(t *testing.T) {
	before, err := LoadDefault()
	if err != nil {
		t.Fatalf("load before schema: %v", err)
	}
	after, err := LoadDefault()
	if err != nil {
		t.Fatalf("load after schema: %v", err)
	}
	npc := after.EntityTypes["npc"]
	npc.StatusValues = append(npc.StatusValues, "transformed")
	after.EntityTypes["npc"] = npc
	after.EntityTypes["deity"] = EntityType{
		DisplayName:      "Deity",
		Sections:         []string{"identity"},
		RequiredSections: []string{"identity"},
	}

	changes := Diff(before, after)
	if !containsDiff(changes, "entity_types.deity") {
		t.Fatalf("diff = %#v, want entity_types.deity", changes)
	}
	if !containsDiff(changes, "entity_types.npc.status_values.transformed") {
		t.Fatalf("diff = %#v, want transformed status value", changes)
	}
}

func containsDiff(changes []DiffChange, path string) bool {
	for _, change := range changes {
		if change.Path == path {
			return true
		}
	}
	return false
}

func writeFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.TrimSpace(content)+"\n"), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func strPtr(value string) *string {
	return &value
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsField(fields []StructuredField, name string, fieldType string) bool {
	for _, field := range fields {
		if field.Name == name && field.Type == fieldType {
			return true
		}
	}
	return false
}

func containsRule(rules []ContinuityRule, want string) bool {
	for _, rule := range rules {
		if rule.Name == want {
			return true
		}
	}
	return false
}
