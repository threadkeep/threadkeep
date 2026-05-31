package ingest

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
)

const (
	ResolutionStatusResolved  = "resolved"
	ResolutionStatusNew       = "new"
	ResolutionStatusAmbiguous = "ambiguous"
)

type EntityCandidate struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Archived bool   `json:"archived,omitempty"`
}

type EntityResolutionResult struct {
	Mentions []MentionResolution `json:"mentions"`
}

type MentionResolution struct {
	Text       string            `json:"text"`
	RoughType  string            `json:"rough_type"`
	Context    string            `json:"context,omitempty"`
	Status     string            `json:"status"`
	Confidence string            `json:"confidence"`
	Match      *EntityMatch      `json:"match,omitempty"`
	Candidates []EntityMatch     `json:"candidates,omitempty"`
	Reason     string            `json:"reason,omitempty"`
	Metadata   map[string]string `json:"metadata,omitempty"`
}

type EntityMatch struct {
	ID       int64   `json:"id"`
	Type     string  `json:"type"`
	Name     string  `json:"name"`
	Archived bool    `json:"archived,omitempty"`
	Score    float64 `json:"score"`
}

func ResolveMentions(extraction MentionExtractionResult, candidates []EntityCandidate) EntityResolutionResult {
	result := EntityResolutionResult{Mentions: make([]MentionResolution, 0, len(extraction.Mentions))}
	index := buildCandidateIndex(candidates)
	for _, mention := range extraction.Mentions {
		result.Mentions = append(result.Mentions, resolveMention(mention, index))
	}
	return result
}

func MarshalEntityResolutionResult(result EntityResolutionResult) (json.RawMessage, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("marshal entity resolution result: %w", err)
	}
	return data, nil
}

func UnmarshalEntityResolutionResult(data json.RawMessage) (EntityResolutionResult, error) {
	if len(data) == 0 {
		return EntityResolutionResult{}, nil
	}
	var result EntityResolutionResult
	if err := json.Unmarshal(data, &result); err != nil {
		return EntityResolutionResult{}, fmt.Errorf("decode entity resolution result: %w", err)
	}
	return normalizeEntityResolutionResult(result), nil
}

type indexedCandidate struct {
	EntityCandidate
	normalizedName string
	tokens         []string
}

func buildCandidateIndex(candidates []EntityCandidate) []indexedCandidate {
	index := make([]indexedCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		candidate.Name = strings.TrimSpace(candidate.Name)
		candidate.Type = strings.TrimSpace(candidate.Type)
		if candidate.ID == 0 || candidate.Name == "" {
			continue
		}
		tokens := nameTokens(candidate.Name)
		if len(tokens) == 0 {
			continue
		}
		index = append(index, indexedCandidate{
			EntityCandidate: candidate,
			normalizedName:  strings.Join(tokens, " "),
			tokens:          tokens,
		})
	}
	return index
}

func resolveMention(mention Mention, candidates []indexedCandidate) MentionResolution {
	resolution := MentionResolution{
		Text:       strings.TrimSpace(mention.Text),
		RoughType:  strings.TrimSpace(mention.RoughType),
		Context:    strings.TrimSpace(mention.Context),
		Status:     ResolutionStatusNew,
		Confidence: "none",
	}
	mentionTokens := nameTokens(resolution.Text)
	if len(mentionTokens) == 0 {
		resolution.Reason = "empty mention text"
		return resolution
	}
	mentionName := strings.Join(mentionTokens, " ")
	roughTypes := roughTypeSet(resolution.RoughType)
	requireExactName := requiresExactNameForResolution(roughTypes)

	scored := make([]scoredMatch, 0, len(candidates))
	for _, candidate := range candidates {
		exactName := mentionName == candidate.normalizedName
		if requireExactName && !exactName {
			continue
		}
		nameScore := nameSimilarity(mentionName, mentionTokens, candidate.normalizedName, candidate.tokens)
		if nameScore < 0.68 {
			continue
		}
		score := nameScore
		typeRelation := typeRelation(roughTypes, candidate.Type)
		switch typeRelation {
		case typeRelationStrong:
			score += 0.03
		case typeRelationWeak:
			score += 0.01
		case typeRelationConflict:
			score -= 0.12
		}
		if candidate.Archived {
			score -= 0.03
		}
		score = math.Max(0, math.Min(1, score))
		if score < 0.68 {
			continue
		}
		scored = append(scored, scoredMatch{
			EntityMatch: EntityMatch{
				ID:       candidate.ID,
				Type:     candidate.Type,
				Name:     candidate.Name,
				Archived: candidate.Archived,
				Score:    roundScore(score),
			},
			exactName:    exactName,
			typeRelation: typeRelation,
		})
	}
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].exactName != scored[j].exactName {
			return scored[i].exactName
		}
		if scored[i].Score != scored[j].Score {
			return scored[i].Score > scored[j].Score
		}
		if scored[i].typeRelation != scored[j].typeRelation {
			return scored[i].typeRelation > scored[j].typeRelation
		}
		return scored[i].Name < scored[j].Name
	})

	if len(scored) == 0 {
		resolution.Reason = "no existing page matched strongly enough"
		return resolution
	}

	top := scored[0]
	closeCandidates := closeResolutionCandidates(scored)
	if shouldResolve(top, closeCandidates) {
		resolution.Status = ResolutionStatusResolved
		resolution.Confidence = confidenceForScore(top.Score)
		match := top.EntityMatch
		resolution.Match = &match
		resolution.Reason = "matched existing page by name"
		return resolution
	}
	if shouldMarkAmbiguous(top, closeCandidates) {
		resolution.Status = ResolutionStatusAmbiguous
		resolution.Confidence = "low"
		resolution.Candidates = entityMatches(closeCandidates)
		resolution.Reason = "multiple existing pages are plausible"
		return resolution
	}

	resolution.Reason = "closest existing page was below the resolution threshold"
	if top.Score >= 0.72 {
		resolution.Candidates = entityMatches(scored[:1])
	}
	return resolution
}

type relationScore int

const (
	typeRelationConflict relationScore = iota
	typeRelationUnknown
	typeRelationWeak
	typeRelationStrong
)

type scoredMatch struct {
	EntityMatch
	exactName    bool
	typeRelation relationScore
}

func closeResolutionCandidates(matches []scoredMatch) []scoredMatch {
	if len(matches) == 0 {
		return nil
	}
	topScore := matches[0].Score
	close := make([]scoredMatch, 0, min(len(matches), 5))
	for _, match := range matches {
		if len(close) == 5 {
			break
		}
		if match.Score >= 0.78 && topScore-match.Score <= 0.08 {
			close = append(close, match)
		}
	}
	if len(close) == 0 {
		close = append(close, matches[0])
	}
	return close
}

func shouldResolve(top scoredMatch, closeCandidates []scoredMatch) bool {
	if top.Score < 0.86 {
		return false
	}
	if top.exactName && noOtherExactMatches(closeCandidates) {
		return true
	}
	if len(closeCandidates) <= 1 {
		return true
	}
	return top.Score-closeCandidates[1].Score >= 0.08
}

func noOtherExactMatches(matches []scoredMatch) bool {
	for i, match := range matches {
		if i == 0 {
			continue
		}
		if match.exactName {
			return false
		}
	}
	return true
}

func shouldMarkAmbiguous(top scoredMatch, closeCandidates []scoredMatch) bool {
	return top.Score >= 0.78 && len(closeCandidates) > 1
}

func entityMatches(matches []scoredMatch) []EntityMatch {
	entities := make([]EntityMatch, 0, len(matches))
	for _, match := range matches {
		entities = append(entities, match.EntityMatch)
	}
	return entities
}

func confidenceForScore(score float64) string {
	switch {
	case score >= 0.96:
		return "high"
	case score >= 0.9:
		return "medium"
	default:
		return "low"
	}
}

func nameSimilarity(a string, aTokens []string, b string, bTokens []string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	common := commonTokenCount(aTokens, bTokens)
	if common == 0 {
		return levenshteinSimilarity(a, b)
	}

	union := len(uniqueTokenSet(aTokens)) + len(uniqueTokenSet(bTokens)) - common
	jaccard := float64(common) / float64(union)
	shortCoverage := float64(common) / float64(min(len(uniqueTokenSet(aTokens)), len(uniqueTokenSet(bTokens))))
	longCoverage := float64(common) / float64(max(len(uniqueTokenSet(aTokens)), len(uniqueTokenSet(bTokens))))
	tokenScore := 0.55*jaccard + 0.35*shortCoverage + 0.10*longCoverage
	if shortCoverage == 1 {
		tokenScore = math.Max(tokenScore, 0.84+0.08*longCoverage)
	}
	if phrasePrefix(aTokens, bTokens) || phrasePrefix(bTokens, aTokens) {
		tokenScore = math.Max(tokenScore, 0.9)
	}
	if genericExtension(aTokens, bTokens) || genericExtension(bTokens, aTokens) {
		tokenScore = math.Min(tokenScore, 0.78)
	}
	return math.Max(tokenScore, levenshteinSimilarity(a, b))
}

func nameTokens(value string) []string {
	var builder strings.Builder
	for _, r := range strings.ToLower(value) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r):
			builder.WriteRune(r)
		default:
			builder.WriteRune(' ')
		}
	}
	tokens := strings.Fields(builder.String())
	for len(tokens) > 0 && slices.Contains([]string{"a", "an", "the"}, tokens[0]) {
		tokens = tokens[1:]
	}
	return tokens
}

func phrasePrefix(shorter []string, longer []string) bool {
	if len(shorter) == 0 || len(shorter) > len(longer) {
		return false
	}
	for i, token := range shorter {
		if longer[i] != token {
			return false
		}
	}
	return true
}

func genericExtension(base []string, expanded []string) bool {
	if len(base) == 0 || len(base) >= len(expanded) || !phrasePrefix(base, expanded) {
		return false
	}
	for _, token := range expanded[len(base):] {
		if !isGenericExtensionToken(token) {
			return false
		}
	}
	return true
}

func isGenericExtensionToken(token string) bool {
	switch token {
	case "agent", "agents", "crew", "docks", "guard", "guards", "hideout", "member", "members", "men", "messenger", "messengers", "patrol", "people", "safehouse", "soldier", "soldiers", "thug", "thugs", "tough", "toughs", "watchman", "watchmen", "woman", "women":
		return true
	default:
		return false
	}
}

func commonTokenCount(a []string, b []string) int {
	aSet := uniqueTokenSet(a)
	bSet := uniqueTokenSet(b)
	count := 0
	for token := range aSet {
		if _, ok := bSet[token]; ok {
			count++
		}
	}
	return count
}

func uniqueTokenSet(tokens []string) map[string]struct{} {
	set := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		if token != "" {
			set[token] = struct{}{}
		}
	}
	return set
}

func levenshteinSimilarity(a string, b string) float64 {
	aRunes := []rune(a)
	bRunes := []rune(b)
	if len(aRunes) == 0 || len(bRunes) == 0 {
		return 0
	}
	distance := levenshteinDistance(aRunes, bRunes)
	return 1 - float64(distance)/float64(max(len(aRunes), len(bRunes)))
}

func levenshteinDistance(a []rune, b []rune) int {
	previous := make([]int, len(b)+1)
	current := make([]int, len(b)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(a); i++ {
		current[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 0
			if a[i-1] != b[j-1] {
				cost = 1
			}
			current[j] = min(
				current[j-1]+1,
				previous[j]+1,
				previous[j-1]+cost,
			)
		}
		previous, current = current, previous
	}
	return previous[len(b)]
}

func roughTypeSet(value string) map[string]struct{} {
	types := map[string]struct{}{}
	for _, part := range strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
		return r == '|' || r == '/' || r == ',' || r == ';' || unicode.IsSpace(r)
	}) {
		part = strings.Trim(part, " ?")
		part = canonicalRoughType(part)
		if part != "" {
			types[part] = struct{}{}
		}
	}
	return types
}

func canonicalRoughType(value string) string {
	switch value {
	case "npc", "pc", "location", "faction", "item", "plot_thread", "session", "lore_concept":
		return value
	case "plot", "thread":
		return "plot_thread"
	case "lore", "concept":
		return "lore_concept"
	case "group", "organization", "org":
		return "faction"
	case "place":
		return "location"
	case "date", "event":
		return value
	case "source", "reference":
		return ""
	default:
		return value
	}
}

func requiresExactNameForResolution(roughTypes map[string]struct{}) bool {
	if _, ok := roughTypes["date"]; ok {
		return true
	}
	if _, ok := roughTypes["event"]; ok {
		return true
	}
	return false
}

func typeRelation(roughTypes map[string]struct{}, entityType string) relationScore {
	entityType = canonicalRoughType(strings.TrimSpace(strings.ToLower(entityType)))
	if len(roughTypes) == 0 || entityType == "" {
		return typeRelationUnknown
	}
	if _, ok := roughTypes[entityType]; ok {
		return typeRelationStrong
	}
	if _, ok := roughTypes["faction"]; ok && entityType == "npc" {
		return typeRelationWeak
	}
	if _, ok := roughTypes["npc"]; ok && entityType == "faction" {
		return typeRelationWeak
	}
	if _, ok := roughTypes["plot_thread"]; ok && entityType == "lore_concept" {
		return typeRelationWeak
	}
	if _, ok := roughTypes["lore_concept"]; ok && entityType == "plot_thread" {
		return typeRelationWeak
	}
	return typeRelationConflict
}

func roundScore(score float64) float64 {
	return math.Round(score*100) / 100
}

func normalizeEntityResolutionResult(result EntityResolutionResult) EntityResolutionResult {
	mentions := make([]MentionResolution, 0, len(result.Mentions))
	for _, mention := range result.Mentions {
		mention.Text = strings.TrimSpace(mention.Text)
		mention.RoughType = strings.TrimSpace(mention.RoughType)
		mention.Context = strings.TrimSpace(mention.Context)
		mention.Status = strings.TrimSpace(mention.Status)
		mention.Confidence = strings.TrimSpace(mention.Confidence)
		mention.Reason = strings.TrimSpace(mention.Reason)
		if mention.Text == "" {
			continue
		}
		if mention.Status == "" {
			mention.Status = ResolutionStatusNew
		}
		if mention.Confidence == "" {
			mention.Confidence = "none"
		}
		mentions = append(mentions, mention)
	}
	return EntityResolutionResult{Mentions: mentions}
}
