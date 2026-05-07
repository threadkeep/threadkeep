package seed

import (
	"regexp"
	"strings"
)

var wikilinkPattern = regexp.MustCompile(`\[\[([^\]|#]+)(?:[|#][^\]]*)?\]\]`)

func extractWikilinks(text string) []string {
	matches := wikilinkPattern.FindAllStringSubmatch(text, -1)
	links := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		name := strings.TrimSpace(match[1])
		if name != "" {
			links = append(links, name)
		}
	}
	return links
}

func parseRequiredWikilink(value string) (string, error) {
	links := extractWikilinks(value)
	if len(links) != 1 || strings.TrimSpace(value) != "[["+links[0]+"]]" {
		return "", errString("expected a single [[Wikilink]]")
	}
	return links[0], nil
}

func extractWikilinksFromValue(value any) []string {
	switch typed := value.(type) {
	case string:
		return extractWikilinks(typed)
	case []any:
		var links []string
		for _, item := range typed {
			links = append(links, extractWikilinksFromValue(item)...)
		}
		return links
	case map[string]any:
		var links []string
		for _, item := range typed {
			links = append(links, extractWikilinksFromValue(item)...)
		}
		return links
	case map[any]any:
		var links []string
		for _, item := range typed {
			links = append(links, extractWikilinksFromValue(item)...)
		}
		return links
	default:
		return nil
	}
}
