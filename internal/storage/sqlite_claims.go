package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const proseClaimPathPrefix = "anchor:"

type entityClaim struct {
	sectionID string
	claimPath string
	claimHash string
	text      string
	kind      claimKind
	ordinal   int
}

type claimKind string

const (
	claimKindProse      claimKind = "prose"
	claimKindStructured claimKind = "structured"
)

type storedClaim struct {
	sectionID string
	claimPath string
	claimHash string
	eventType ProvenanceEventType
}

func recordEntityClaimsTx(ctx context.Context, tx *sql.Tx, entityID int64, sessionID int64, oldContent json.RawMessage, newContent json.RawMessage) error {
	newClaims, err := decomposeContentClaims(newContent)
	if err != nil {
		return fmt.Errorf("decompose new claims: %w", err)
	}
	storedClaims, err := loadCurrentClaimsTx(ctx, tx, entityID)
	if err != nil {
		return err
	}

	var oldClaims []entityClaim
	if len(oldContent) != 0 {
		oldClaims, err = decomposeContentClaims(oldContent)
		if err != nil {
			return fmt.Errorf("decompose old claims: %w", err)
		}
		assignStoredClaimPaths(oldClaims, storedClaims)
	}

	assignNewClaimPaths(newClaims, oldClaims, storedClaims)

	now := nowString()
	usedPaths := make(map[string]bool, len(newClaims))
	for _, claim := range newClaims {
		key := claimKey(claim.sectionID, claim.claimPath)
		usedPaths[key] = true

		stored, ok := storedClaims[key]
		switch {
		case !ok:
			if err := insertClaimProvenanceTx(ctx, tx, entityID, sessionID, claim, ProvenanceEstablished, now); err != nil {
				return err
			}
		case stored.claimHash != claim.claimHash:
			if err := insertClaimProvenanceTx(ctx, tx, entityID, sessionID, claim, ProvenanceModified, now); err != nil {
				return err
			}
		}
	}

	for key, stored := range storedClaims {
		if usedPaths[key] {
			continue
		}
		claim := entityClaim{
			sectionID: stored.sectionID,
			claimPath: stored.claimPath,
			claimHash: stored.claimHash,
		}
		if err := insertClaimProvenanceTx(ctx, tx, entityID, sessionID, claim, ProvenanceDeprecated, now); err != nil {
			return err
		}
	}
	return nil
}

func insertClaimProvenanceTx(ctx context.Context, tx *sql.Tx, entityID int64, sessionID int64, claim entityClaim, eventType ProvenanceEventType, occurredAt string) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO claim_provenance (
			entity_id, section_id, claim_path, claim_hash, session_id, event_type, occurred_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?);
	`, entityID, claim.sectionID, claim.claimPath, claim.claimHash, sessionID, eventType, occurredAt); err != nil {
		return fmt.Errorf("insert claim provenance: %w", err)
	}
	return nil
}

func loadCurrentClaimsTx(ctx context.Context, tx *sql.Tx, entityID int64) (map[string]storedClaim, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT section_id, claim_path, claim_hash, event_type
		FROM claim_provenance
		WHERE entity_id = ?
		ORDER BY occurred_at, id;
	`, entityID)
	if err != nil {
		return nil, fmt.Errorf("load current claims: %w", err)
	}
	defer rows.Close()

	latest := make(map[string]storedClaim)
	for rows.Next() {
		var claim storedClaim
		var eventType string
		if err := rows.Scan(&claim.sectionID, &claim.claimPath, &claim.claimHash, &eventType); err != nil {
			return nil, fmt.Errorf("scan current claim: %w", err)
		}
		claim.eventType = ProvenanceEventType(eventType)
		latest[claimKey(claim.sectionID, claim.claimPath)] = claim
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate current claims: %w", err)
	}

	current := make(map[string]storedClaim)
	for key, claim := range latest {
		if claim.eventType != ProvenanceDeprecated {
			current[key] = claim
		}
	}
	return current, nil
}

func decomposeContentClaims(content json.RawMessage) ([]entityClaim, error) {
	if len(content) == 0 {
		return nil, nil
	}

	var decoded any
	if err := json.Unmarshal(content, &decoded); err != nil {
		return nil, err
	}

	root, ok := decoded.(map[string]any)
	if !ok {
		text, err := compactJSON(decoded)
		if err != nil {
			return nil, err
		}
		return []entityClaim{newStructuredClaim("content", "/", text)}, nil
	}

	sectionRoot := root
	if nestedSections, ok := root["sections"].(map[string]any); ok {
		sectionRoot = nestedSections
	}

	sectionIDs := sortedMapKeys(sectionRoot)
	claims := make([]entityClaim, 0)
	for _, sectionID := range sectionIDs {
		claims = append(claims, decomposeSectionClaims(sectionID, sectionRoot[sectionID])...)
	}
	return claims, nil
}

func decomposeSectionClaims(sectionID string, value any) []entityClaim {
	if text, ok := value.(string); ok {
		paragraphs := splitParagraphs(text)
		claims := make([]entityClaim, 0, len(paragraphs))
		for i, paragraph := range paragraphs {
			claims = append(claims, newProseClaim(sectionID, paragraph, i))
		}
		return claims
	}

	var claims []entityClaim
	decomposeStructuredClaims(sectionID, "/", value, &claims)
	return claims
}

func decomposeStructuredClaims(sectionID string, pointer string, value any, claims *[]entityClaim) {
	switch typed := value.(type) {
	case map[string]any:
		for _, key := range sortedMapKeys(typed) {
			decomposeStructuredClaims(sectionID, joinJSONPointer(pointer, key), typed[key], claims)
		}
	case []any:
		for i, item := range typed {
			decomposeStructuredClaims(sectionID, joinJSONPointer(pointer, fmt.Sprintf("%d", i)), item, claims)
		}
	default:
		text, err := compactJSON(typed)
		if err != nil {
			return
		}
		*claims = append(*claims, newStructuredClaim(sectionID, pointer, pointer+" = "+text))
	}
}

func newProseClaim(sectionID string, text string, ordinal int) entityClaim {
	return entityClaim{
		sectionID: sectionID,
		text:      text,
		claimHash: hashClaim(text),
		kind:      claimKindProse,
		ordinal:   ordinal,
	}
}

func newStructuredClaim(sectionID string, pointer string, text string) entityClaim {
	return entityClaim{
		sectionID: sectionID,
		claimPath: "json:" + pointer,
		text:      text,
		claimHash: hashClaim(text),
		kind:      claimKindStructured,
	}
}

func assignStoredClaimPaths(claims []entityClaim, storedClaims map[string]storedClaim) {
	bySectionHash := make(map[string][]storedClaim, len(storedClaims))
	for _, stored := range storedClaims {
		key := stored.sectionID + "\x00" + stored.claimHash
		bySectionHash[key] = append(bySectionHash[key], stored)
	}

	for i := range claims {
		if claims[i].kind == claimKindStructured {
			if stored, ok := storedClaims[claimKey(claims[i].sectionID, claims[i].claimPath)]; ok {
				claims[i].claimPath = stored.claimPath
				continue
			}
		}
		hashKey := claims[i].sectionID + "\x00" + claims[i].claimHash
		matches := bySectionHash[hashKey]
		if len(matches) == 0 {
			if claims[i].claimPath == "" {
				claims[i].claimPath = newProseClaimPath(claims[i].sectionID, claims[i].text)
			}
			continue
		}
		claims[i].claimPath = matches[0].claimPath
		bySectionHash[hashKey] = matches[1:]
	}
}

func assignNewClaimPaths(newClaims []entityClaim, oldClaims []entityClaim, storedClaims map[string]storedClaim) {
	assignStoredClaimPaths(newClaims, storedClaims)

	usedOld := make(map[int]bool)
	for i := range newClaims {
		if newClaims[i].claimPath != "" {
			if _, ok := storedClaims[claimKey(newClaims[i].sectionID, newClaims[i].claimPath)]; ok {
				continue
			}
			if newClaims[i].kind == claimKindStructured {
				continue
			}
		}

		matchIndex := bestOldClaimMatch(newClaims[i], oldClaims, usedOld)
		if matchIndex >= 0 {
			newClaims[i].claimPath = oldClaims[matchIndex].claimPath
			usedOld[matchIndex] = true
			continue
		}

		if newClaims[i].claimPath == "" {
			newClaims[i].claimPath = newProseClaimPath(newClaims[i].sectionID, newClaims[i].text)
		}
	}
}

func bestOldClaimMatch(claim entityClaim, oldClaims []entityClaim, usedOld map[int]bool) int {
	bestIndex := -1
	bestScore := 0.0
	for i, oldClaim := range oldClaims {
		if usedOld[i] || oldClaim.sectionID != claim.sectionID || oldClaim.kind != claim.kind {
			continue
		}
		if claim.kind == claimKindStructured {
			if oldClaim.claimPath == claim.claimPath {
				return i
			}
			continue
		}
		score := similarityRatio(claim.text, oldClaim.text)
		if claim.ordinal == oldClaim.ordinal {
			score += 0.15
		}
		if score > bestScore {
			bestScore = score
			bestIndex = i
		}
	}
	if bestScore < 0.55 {
		return -1
	}
	return bestIndex
}

func similarityRatio(a string, b string) float64 {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" || b == "" {
		if a == b {
			return 1
		}
		return 0
	}
	if a == b {
		return 1
	}
	ar := []rune(a)
	br := []rune(b)
	previous := make([]int, len(br)+1)
	current := make([]int, len(br)+1)
	for i := 1; i <= len(ar); i++ {
		for j := 1; j <= len(br); j++ {
			if ar[i-1] == br[j-1] {
				current[j] = previous[j-1] + 1
			} else if previous[j] > current[j-1] {
				current[j] = previous[j]
			} else {
				current[j] = current[j-1]
			}
		}
		previous, current = current, previous
		for j := range current {
			current[j] = 0
		}
	}
	longest := len(ar)
	if len(br) > longest {
		longest = len(br)
	}
	return float64(previous[len(br)]) / float64(longest)
}

func splitParagraphs(text string) []string {
	var paragraphs []string
	var current []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			if len(current) > 0 {
				paragraphs = append(paragraphs, strings.Join(current, "\n"))
				current = nil
			}
			continue
		}
		current = append(current, line)
	}
	if len(current) > 0 {
		paragraphs = append(paragraphs, strings.Join(current, "\n"))
	}
	return paragraphs
}

func compactJSON(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func hashClaim(text string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(text)))
	return hex.EncodeToString(sum[:])
}

func newProseClaimPath(sectionID string, text string) string {
	sum := sha256.Sum256([]byte(sectionID + "\x00" + strings.TrimSpace(text)))
	return proseClaimPathPrefix + hex.EncodeToString(sum[:4])
}

func claimKey(sectionID string, claimPath string) string {
	return sectionID + "\x00" + claimPath
}

func sortedMapKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func joinJSONPointer(base string, token string) string {
	escaped := strings.ReplaceAll(token, "~", "~0")
	escaped = strings.ReplaceAll(escaped, "/", "~1")
	if base == "" || base == "/" {
		return "/" + escaped
	}
	return base + "/" + escaped
}
