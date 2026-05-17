package seed

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
	"gopkg.in/yaml.v3"
)

type relationshipFrontmatter struct {
	Type       string `yaml:"type"`
	To         string `yaml:"to"`
	Target     string `yaml:"target"`
	Qualifier  any    `yaml:"qualifier"`
	Confidence string `yaml:"confidence"`
	Visibility string `yaml:"visibility"`
}

type entityFrontmatter struct {
	Type            string                    `yaml:"type"`
	Name            string                    `yaml:"name"`
	Status          *string                   `yaml:"status"`
	NameKnown       *bool                     `yaml:"name_known"`
	CurrentLocation string                    `yaml:"current_location"`
	ParentLocation  string                    `yaml:"parent_location"`
	Parent          string                    `yaml:"parent"`
	PrimaryImage    string                    `yaml:"primary_image"`
	Relationships   []relationshipFrontmatter `yaml:"relationships"`
}

func parseDirectory(root string, effective schemapkg.Schema, requireCampaign bool) (parsedCampaign, error) {
	var campaign parsedCampaign
	if requireCampaign {
		metadata, err := parseCampaignFile(filepath.Join(root, "campaign.yaml"))
		if err != nil {
			return parsedCampaign{}, err
		}
		campaign.Metadata = metadata
		if metadata.PrimaryImage != "" {
			banner, err := resolveImageSource(filepath.Join(root, "campaign.yaml"), metadata.PrimaryImage)
			if err != nil {
				return parsedCampaign{}, fmt.Errorf("campaign.yaml primary_image: %w", err)
			}
			campaign.BannerSource = banner
		}
	}

	aliases := folderAliases(effective)
	var errs validationErrors
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "schema" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(entry.Name()) != ".md" {
			return nil
		}
		entity, warnings, err := parseEntityFile(root, path, effective, aliases)
		if err != nil {
			errs.add("%s: %v", path, err)
			return nil
		}
		campaign.Entities = append(campaign.Entities, entity)
		campaign.Warnings = append(campaign.Warnings, warnings...)
		return nil
	})
	if err != nil {
		return parsedCampaign{}, fmt.Errorf("walk seed directory: %w", err)
	}
	if len(errs) > 0 {
		return parsedCampaign{}, errs
	}
	sort.Slice(campaign.Entities, func(i, j int) bool {
		if campaign.Entities[i].Type == campaign.Entities[j].Type {
			return campaign.Entities[i].Name < campaign.Entities[j].Name
		}
		return campaign.Entities[i].Type < campaign.Entities[j].Type
	})
	return campaign, nil
}

func parseCampaignFile(path string) (campaignFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return campaignFile{}, fmt.Errorf("campaign.yaml is required for new seed loads")
		}
		return campaignFile{}, fmt.Errorf("read campaign.yaml: %w", err)
	}
	var campaign campaignFile
	if err := yaml.Unmarshal(data, &campaign); err != nil {
		return campaignFile{}, fmt.Errorf("parse campaign.yaml: %w", err)
	}
	if strings.TrimSpace(campaign.Name) == "" {
		return campaignFile{}, fmt.Errorf("campaign.yaml name is required")
	}
	return campaign, nil
}

func parseEntityFile(root string, path string, effective schemapkg.Schema, aliases map[string]string) (parsedEntity, []string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return parsedEntity{}, nil, fmt.Errorf("read: %w", err)
	}
	frontmatterData, body, err := splitFrontmatter(data)
	if err != nil {
		return parsedEntity{}, nil, err
	}

	var fm entityFrontmatter
	var raw map[string]any
	if len(frontmatterData) > 0 {
		if err := yaml.Unmarshal(frontmatterData, &fm); err != nil {
			return parsedEntity{}, nil, fmt.Errorf("parse frontmatter: %w", err)
		}
		if err := yaml.Unmarshal(frontmatterData, &raw); err != nil {
			return parsedEntity{}, nil, fmt.Errorf("parse frontmatter fields: %w", err)
		}
	}

	entityType, err := resolveEntityType(root, path, fm.Type, effective, aliases)
	if err != nil {
		return parsedEntity{}, nil, err
	}
	name, sections, warnings, err := parseMarkdownBody(path, body, effective.EntityTypes[string(entityType)])
	if err != nil {
		return parsedEntity{}, nil, err
	}
	if fm.Name != "" && !sameEntityName(fm.Name, name) {
		return parsedEntity{}, nil, fmt.Errorf("frontmatter name %q does not match H1 %q", fm.Name, name)
	}
	if !sameEntityName(nameFromFilename(path), name) {
		return parsedEntity{}, nil, fmt.Errorf("H1 %q does not match filename %q", name, nameFromFilename(path))
	}

	structuredFields := structuredFields(raw)
	currentLocation, err := optionalRef(fm.CurrentLocation, "current_location")
	if err != nil {
		return parsedEntity{}, nil, err
	}
	parentValue := fm.ParentLocation
	if parentValue == "" {
		parentValue = fm.Parent
	}
	parent, err := optionalRef(parentValue, "parent_location")
	if err != nil {
		return parsedEntity{}, nil, err
	}

	relationships, relationshipLinks, err := parseRelationships(fm.Relationships)
	if err != nil {
		return parsedEntity{}, nil, err
	}
	links := relationshipLinks
	if currentLocation != "" {
		links = append(links, currentLocation)
	}
	if parent != "" {
		links = append(links, parent)
	}
	for _, section := range sections {
		links = append(links, extractWikilinks(section)...)
	}
	for _, value := range structuredFields {
		links = append(links, extractWikilinksFromValue(value)...)
	}

	var imageSource string
	if fm.PrimaryImage != "" {
		imageSource, err = resolveImageSource(path, fm.PrimaryImage)
		if err != nil {
			return parsedEntity{}, nil, fmt.Errorf("primary_image: %w", err)
		}
	}

	status := cleanStringPtr(fm.Status)
	if status == nil && entityType == storage.EntityTypeSession {
		status = seedStringPtr(storage.SessionStatusCompleted)
	}

	return parsedEntity{
		Path:                path,
		Type:                entityType,
		Name:                name,
		NameKnown:           fm.NameKnown,
		Status:              status,
		CurrentLocationName: currentLocation,
		ParentName:          parent,
		Sections:            sections,
		StructuredFields:    structuredFields,
		Relationships:       relationships,
		Wikilinks:           uniqueStrings(links),
		PrimaryImageSource:  imageSource,
	}, warnings, nil
}

func seedStringPtr(value string) *string {
	return &value
}

func resolveImageSource(referencingFile string, value string) (string, error) {
	cleaned := strings.TrimSpace(value)
	if cleaned == "" {
		return "", nil
	}
	if filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("absolute paths are not allowed; use a path relative to the entity file")
	}
	resolved := filepath.Clean(filepath.Join(filepath.Dir(referencingFile), cleaned))
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("read %q: %w", value, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%q is a directory", value)
	}
	return resolved, nil
}

func splitFrontmatter(data []byte) ([]byte, []byte, error) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(data, []byte("---\n")) {
		return nil, data, nil
	}
	closing := bytes.Index(data[4:], []byte("\n---\n"))
	if closing < 0 {
		return nil, nil, fmt.Errorf("frontmatter opened with --- but no closing --- found")
	}
	closing += 4
	return data[4:closing], data[closing+5:], nil
}

func parseMarkdownBody(path string, body []byte, def schemapkg.EntityType) (string, map[string]string, []string, error) {
	lines := strings.Split(string(body), "\n")
	h1Index := -1
	name := ""
	for i, line := range lines {
		if strings.HasPrefix(line, "# ") {
			h1Index = i
			name = strings.TrimSpace(strings.TrimPrefix(line, "# "))
			break
		}
		if strings.TrimSpace(line) != "" {
			return "", nil, nil, fmt.Errorf("content before H1 is not allowed")
		}
	}
	if h1Index < 0 || name == "" {
		return "", nil, nil, fmt.Errorf("missing H1 entity name")
	}

	sections := make(map[string]string)
	defaultID := defaultSectionID(def)
	currentID := defaultID
	var current []string
	flush := func() {
		text := strings.TrimSpace(strings.Join(current, "\n"))
		if text != "" {
			if sections[currentID] != "" {
				sections[currentID] += "\n\n" + text
			} else {
				sections[currentID] = text
			}
		}
		current = nil
	}

	for _, line := range lines[h1Index+1:] {
		if strings.HasPrefix(line, "## ") {
			flush()
			currentID = sectionID(strings.TrimSpace(strings.TrimPrefix(line, "## ")))
			continue
		}
		current = append(current, line)
	}
	flush()

	var warnings []string
	knownSections := make(map[string]bool, len(def.Sections))
	for _, section := range def.Sections {
		knownSections[section] = true
	}
	for section := range sections {
		if !knownSections[section] {
			warnings = append(warnings, fmt.Sprintf("%s: preserving unknown section %q", path, section))
		}
	}
	for _, required := range def.RequiredSections {
		if strings.TrimSpace(sections[required]) == "" {
			return "", nil, nil, fmt.Errorf("required section %q is missing or empty", required)
		}
	}
	return name, sections, warnings, nil
}

func resolveEntityType(root string, path string, override string, effective schemapkg.Schema, aliases map[string]string) (storage.EntityType, error) {
	if override != "" {
		if _, ok := effective.EntityTypes[override]; !ok {
			return "", fmt.Errorf("frontmatter type %q is not defined in schema", override)
		}
		return storage.EntityType(override), nil
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", fmt.Errorf("resolve relative path: %w", err)
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 2 {
		return "", fmt.Errorf("file is not under a typed entity folder and frontmatter type is missing")
	}
	if entityType, ok := aliases[parts[0]]; ok {
		return storage.EntityType(entityType), nil
	}
	return "", fmt.Errorf("folder %q is not a registered entity type alias and frontmatter type is missing", parts[0])
}

func folderAliases(effective schemapkg.Schema) map[string]string {
	aliases := make(map[string]string)
	for id, def := range effective.EntityTypes {
		aliases[id] = id
		aliases[id+"s"] = id
		for _, alias := range def.FolderAliases {
			aliases[alias] = id
		}
	}
	return aliases
}

func structuredFields(raw map[string]any) map[string]any {
	out := make(map[string]any)
	for key, value := range raw {
		switch key {
		case "type", "name", "status", "name_known", "current_location", "parent_location", "parent", "primary_image", "relationships":
			continue
		default:
			out[key] = value
		}
	}
	return out
}

func parseRelationships(values []relationshipFrontmatter) ([]parsedRelationship, []string, error) {
	relationships := make([]parsedRelationship, 0, len(values))
	links := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value.Type) == "" {
			return nil, nil, fmt.Errorf("relationship type is required")
		}
		target := value.To
		if target == "" {
			target = value.Target
		}
		targetName, err := parseRequiredWikilink(target)
		if err != nil {
			return nil, nil, fmt.Errorf("relationship %q target: %w", value.Type, err)
		}
		qualifier := json.RawMessage(`{}`)
		if value.Qualifier != nil {
			data, err := json.Marshal(value.Qualifier)
			if err != nil {
				return nil, nil, fmt.Errorf("relationship %q qualifier: %w", value.Type, err)
			}
			qualifier = data
		}
		relationships = append(relationships, parsedRelationship{
			Type:       value.Type,
			ToName:     targetName,
			Qualifier:  qualifier,
			Confidence: storage.Confidence(value.Confidence),
			Visibility: storage.Visibility(value.Visibility),
		})
		links = append(links, targetName)
	}
	return relationships, links, nil
}

func optionalRef(value string, field string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	ref, err := parseRequiredWikilink(value)
	if err != nil {
		return "", fmt.Errorf("%s: %w", field, err)
	}
	return ref, nil
}

func defaultSectionID(def schemapkg.EntityType) string {
	if len(def.RequiredSections) > 0 {
		return def.RequiredSections[0]
	}
	if len(def.Sections) > 0 {
		return def.Sections[0]
	}
	return "body"
}

func sectionID(value string) string {
	var b strings.Builder
	lastUnderscore := false
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

func nameFromFilename(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

func sameEntityName(a string, b string) bool {
	return comparableName(a) == comparableName(b)
}

func comparableName(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func contentJSON(entity parsedEntity) (json.RawMessage, error) {
	content := map[string]any{
		"sections":          entity.Sections,
		"structured_fields": entity.StructuredFields,
	}
	data, err := json.Marshal(content)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func cleanStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	cleaned := strings.TrimSpace(*value)
	if cleaned == "" {
		return nil
	}
	return &cleaned
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		out = append(out, value)
		seen[value] = true
	}
	return out
}
