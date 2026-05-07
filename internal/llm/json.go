package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

func parseStructuredJSON(text string) (json.RawMessage, error) {
	text = strings.TrimSpace(stripCodeFence(text))
	if text == "" {
		return nil, fmt.Errorf("empty structured response")
	}
	if json.Valid([]byte(text)) {
		var compact bytes.Buffer
		if err := json.Compact(&compact, []byte(text)); err != nil {
			return nil, err
		}
		return compact.Bytes(), nil
	}
	extracted, err := extractFirstJSONObject(text)
	if err != nil {
		return nil, err
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, extracted); err != nil {
		return nil, err
	}
	return compact.Bytes(), nil
}

func stripCodeFence(text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "```") {
		return text
	}
	lines := strings.Split(text, "\n")
	if len(lines) < 2 {
		return text
	}
	if strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
		return strings.Join(lines[1:len(lines)-1], "\n")
	}
	return text
}

func extractFirstJSONObject(text string) ([]byte, error) {
	start := strings.Index(text, "{")
	if start < 0 {
		return nil, fmt.Errorf("no JSON object found")
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(text); i++ {
		ch := text[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				out := []byte(text[start : i+1])
				if !json.Valid(out) {
					return nil, fmt.Errorf("extracted object is not valid JSON")
				}
				return out, nil
			}
		}
	}
	return nil, fmt.Errorf("unterminated JSON object")
}
