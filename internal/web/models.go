package web

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	schemapkg "github.com/threadkeep/threadkeep/internal/schema"
	"github.com/threadkeep/threadkeep/internal/storage"
)

type PageData struct {
	Title string
}

type OnboardingPageData struct {
	PageData
	Values OnboardingValues
	Error  string
}

type LoginPageData struct {
	PageData
	Next     string
	Username string
	Error    string
}

type OnboardingValues struct {
	Name    string
	System  string
	Premise string
	PCs     string
}

type WikiPageData struct {
	PageData
	Campaign       storage.Campaign
	Counts         []EntityTypeCount
	Groups         []EntityGroup
	RetiredGroups  []EntityGroup
	RecentSessions []storage.Entity
}

type EntityTypeCount struct {
	Type   storage.EntityType
	TypeID string
	Label  string
	Count  int
}

type EntityGroup struct {
	Type     storage.EntityType
	TypeID   string
	Label    string
	Entities []storage.Entity
}

type EntityDetailPageData struct {
	PageData
	Campaign         storage.Campaign
	Entity           storage.Entity
	Type             string
	TypeName         string
	Status           string
	Fields           []FieldView
	Sections         []SectionView
	Archived         bool
	CanEdit          bool
	CanRetireRestore bool
}

type FieldView struct {
	Label string
	Value string
	HTML  string
}

type SectionView struct {
	ID    string
	Label string
	HTML  string
	Empty bool
}

type EntityFormPageData struct {
	PageData
	Campaign    storage.Campaign
	Action      string
	SubmitLabel string
	CancelURL   string
	CancelLabel string
	Entity      storage.Entity
	Type        storage.EntityType
	TypeID      string
	TypeName    string
	Name        string
	Fields      []FormField
	Sections    []FormSection
	Error       string
	IsNew       bool
}

type FormField struct {
	Name      string
	Label     string
	Kind      string
	Value     string
	Checked   bool
	Required  bool
	Options   []FormOption
	Promoted  bool
	FieldType string
}

type FormOption struct {
	Value string
	Label string
}

type FormSection struct {
	ID        string
	Label     string
	FieldName string
	Value     string
	Required  bool
	Rows      int
}

type entityContent struct {
	Sections         map[string]any `json:"sections"`
	StructuredFields map[string]any `json:"structured_fields"`
}

var wikilinkPattern = regexp.MustCompile(`\[\[([^\]]+)\]\]`)

func parseEntityContent(raw json.RawMessage) entityContent {
	content := entityContent{
		Sections:         make(map[string]any),
		StructuredFields: make(map[string]any),
	}
	if len(raw) == 0 {
		return content
	}
	if err := json.Unmarshal(raw, &content); err != nil {
		content.Sections["content"] = string(raw)
	}
	if content.Sections == nil {
		content.Sections = make(map[string]any)
	}
	if content.StructuredFields == nil {
		content.StructuredFields = make(map[string]any)
	}
	return content
}

func marshalEntityContent(sections map[string]string, structuredFields map[string]any) (json.RawMessage, error) {
	content := entityContent{
		Sections:         make(map[string]any, len(sections)),
		StructuredFields: structuredFields,
	}
	for key, value := range sections {
		content.Sections[key] = value
	}
	if content.StructuredFields == nil {
		content.StructuredFields = make(map[string]any)
	}
	data, err := json.Marshal(content)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func sectionViews(def schemapkg.EntityType, entity storage.Entity, allEntities []storage.Entity) []SectionView {
	content := parseEntityContent(entity.Content)
	linkIndex := newLinkIndex(allEntities)
	known := make(map[string]bool, len(def.Sections))
	views := make([]SectionView, 0, len(def.Sections)+len(content.Sections))
	for _, id := range def.Sections {
		known[id] = true
		text := sectionText(content.Sections[id])
		views = append(views, SectionView{
			ID:    id,
			Label: displayLabel(id),
			HTML:  renderMarkdown(text, linkIndex),
			Empty: strings.TrimSpace(text) == "",
		})
	}
	extraIDs := make([]string, 0)
	for id := range content.Sections {
		if !known[id] {
			extraIDs = append(extraIDs, id)
		}
	}
	sort.Strings(extraIDs)
	for _, id := range extraIDs {
		text := sectionText(content.Sections[id])
		views = append(views, SectionView{
			ID:    id,
			Label: displayLabel(id),
			HTML:  renderMarkdown(text, linkIndex),
			Empty: strings.TrimSpace(text) == "",
		})
	}
	return views
}

func formSections(def schemapkg.EntityType, entity *storage.Entity) []FormSection {
	values := make(map[string]any)
	if entity != nil {
		values = parseEntityContent(entity.Content).Sections
	}
	required := make(map[string]bool, len(def.RequiredSections))
	for _, id := range def.RequiredSections {
		required[id] = true
	}
	sections := make([]FormSection, 0, len(def.Sections))
	for _, id := range def.Sections {
		value := sectionText(values[id])
		rows := 4
		if len(value) > 260 {
			rows = 7
		}
		sections = append(sections, FormSection{
			ID:        id,
			Label:     displayLabel(id),
			FieldName: "section_" + id,
			Value:     value,
			Required:  required[id],
			Rows:      rows,
		})
	}
	return sections
}

func fieldViews(def schemapkg.EntityType, entity storage.Entity, allEntities []storage.Entity) []FieldView {
	content := parseEntityContent(entity.Content)
	byID := make(map[int64]storage.Entity, len(allEntities))
	for _, candidate := range allEntities {
		byID[candidate.ID] = candidate
	}
	linkIndex := newLinkIndex(allEntities)
	views := make([]FieldView, 0, len(def.StructuredFields))
	for _, field := range def.StructuredFields {
		value := ""
		valueHTML := ""
		switch {
		case field.Name == "status" && field.Type == "status":
			value = statusLabel(entity.Status)
		case field.Name == "name_known" && field.Type == "bool":
			if entity.NameKnown {
				value = "yes"
			} else {
				value = "no"
			}
		case field.Name == "current_location" && field.Type == "ref:location":
			if entity.CurrentLocationID != nil {
				value = entityRefLabel(*entity.CurrentLocationID, byID)
				valueHTML = entityRefHTML(*entity.CurrentLocationID, byID)
			}
		case field.Name == "parent_location" && field.Type == "ref:location":
			if entity.ParentID != nil {
				value = entityRefLabel(*entity.ParentID, byID)
				valueHTML = entityRefHTML(*entity.ParentID, byID)
			}
		default:
			value = formValue(content.StructuredFields[field.Name])
			switch {
			case field.Type == "date":
				value = formatDateValue(value)
			case field.Type == "visibility" || strings.HasPrefix(field.Type, "enum:"):
				value = displayLabel(value)
			case strings.HasPrefix(field.Type, "ref:"):
				valueHTML = renderRefFieldInline(value, linkIndex)
			}
		}
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if valueHTML == "" {
			valueHTML = renderFieldInline(value, linkIndex)
		}
		views = append(views, FieldView{
			Label: displayLabel(field.Name),
			Value: value,
			HTML:  valueHTML,
		})
	}
	return views
}

func entityRefLabel(id int64, entities map[int64]storage.Entity) string {
	if entity, ok := entities[id]; ok {
		return entity.Name
	}
	return "entity #" + strconv.FormatInt(id, 10)
}

func entityRefHTML(id int64, entities map[int64]storage.Entity) string {
	if entity, ok := entities[id]; ok {
		return `<a href="/entities/` + strconv.FormatInt(entity.ID, 10) + `">` + html.EscapeString(entity.Name) + `</a>`
	}
	return html.EscapeString("entity #" + strconv.FormatInt(id, 10))
}

func renderFieldInline(value string, links map[string]storage.Entity) string {
	return renderInline(value, links)
}

func renderRefFieldInline(value string, links map[string]storage.Entity) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if wikilinkPattern.MatchString(value) {
		return renderInline(value, links)
	}
	if entity, ok := links[comparableName(value)]; ok {
		return `<a href="/entities/` + strconv.FormatInt(entity.ID, 10) + `">` + html.EscapeString(value) + `</a>`
	}
	return renderInline(value, links)
}

func formatDateValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed.Format("January 2, 2006")
	}
	if parsed, err := time.Parse("2006-01-02", value); err == nil {
		return parsed.Format("January 2, 2006")
	}
	return value
}

func sectionText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	default:
		data, err := json.MarshalIndent(typed, "", "  ")
		if err != nil {
			return fmt.Sprint(typed)
		}
		return string(data)
	}
}

func renderMarkdown(input string, links map[string]storage.Entity) string {
	input = strings.TrimSpace(input)
	if input == "" {
		return ""
	}
	blocks := splitBlocks(input)
	var out strings.Builder
	for _, block := range blocks {
		lines := strings.Split(block, "\n")
		if allBulletLines(lines) {
			out.WriteString("<ul>")
			for _, line := range lines {
				item := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "-"))
				out.WriteString("<li>")
				out.WriteString(renderInline(item, links))
				out.WriteString("</li>")
			}
			out.WriteString("</ul>")
			continue
		}
		out.WriteString("<p>")
		for i, line := range lines {
			if i > 0 {
				out.WriteString("<br>")
			}
			out.WriteString(renderInline(line, links))
		}
		out.WriteString("</p>")
	}
	return out.String()
}

func splitBlocks(input string) []string {
	normalized := strings.ReplaceAll(input, "\r\n", "\n")
	rawBlocks := regexp.MustCompile(`\n\s*\n`).Split(normalized, -1)
	blocks := make([]string, 0, len(rawBlocks))
	for _, block := range rawBlocks {
		block = strings.TrimSpace(block)
		if block != "" {
			blocks = append(blocks, block)
		}
	}
	return blocks
}

func allBulletLines(lines []string) bool {
	if len(lines) == 0 {
		return false
	}
	for _, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "- ") {
			return false
		}
	}
	return true
}

func renderInline(input string, links map[string]storage.Entity) string {
	var out strings.Builder
	last := 0
	matches := wikilinkPattern.FindAllStringSubmatchIndex(input, -1)
	for _, match := range matches {
		out.WriteString(html.EscapeString(input[last:match[0]]))
		target := input[match[2]:match[3]]
		name, label := splitWikilinkTarget(target)
		if entity, ok := links[comparableName(name)]; ok {
			out.WriteString(`<a href="/entities/`)
			out.WriteString(strconv.FormatInt(entity.ID, 10))
			out.WriteString(`">`)
			out.WriteString(html.EscapeString(label))
			out.WriteString(`</a>`)
		} else {
			out.WriteString(`<span class="unresolved">[[`)
			out.WriteString(html.EscapeString(label))
			out.WriteString(`]]</span>`)
		}
		last = match[1]
	}
	out.WriteString(html.EscapeString(input[last:]))
	return out.String()
}

func splitWikilinkTarget(target string) (string, string) {
	parts := strings.SplitN(target, "|", 2)
	name := strings.TrimSpace(parts[0])
	label := name
	if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
		label = strings.TrimSpace(parts[1])
	}
	return name, label
}

func newLinkIndex(entities []storage.Entity) map[string]storage.Entity {
	index := make(map[string]storage.Entity, len(entities))
	for _, entity := range entities {
		key := comparableName(entity.Name)
		if key != "" {
			index[key] = entity
		}
	}
	return index
}

func comparableName(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func displayLabel(id string) string {
	initialisms := map[string]string{
		"dm":  "DM",
		"npc": "NPC",
		"pc":  "PC",
		"id":  "ID",
	}
	parts := strings.Split(id, "_")
	for i, part := range parts {
		if part == "" {
			continue
		}
		lower := strings.ToLower(part)
		if value, ok := initialisms[lower]; ok {
			parts[i] = value
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}

func statusString(status *string) string {
	if status == nil {
		return ""
	}
	return *status
}

func statusLabel(status *string) string {
	return displayLabel(statusString(status))
}

func intString(value int64) string {
	return strconv.FormatInt(value, 10)
}
