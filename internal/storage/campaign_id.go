package storage

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
)

type campaignIDContextKey struct{}

// WithCampaignID scopes storage calls to a campaign without changing the
// globally active campaign. Public share routes use this for token-scoped reads.
func WithCampaignID(ctx context.Context, campaignID string) context.Context {
	return context.WithValue(ctx, campaignIDContextKey{}, strings.TrimSpace(campaignID))
}

func campaignIDFromContext(ctx context.Context) (string, bool) {
	value, ok := ctx.Value(campaignIDContextKey{}).(string)
	value = strings.TrimSpace(value)
	return value, ok && value != ""
}

func NewCampaignID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate campaign id: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4],
		b[4:6],
		b[6:8],
		b[8:10],
		b[10:16],
	), nil
}

func validateCampaignID(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("campaign id is required")
	}
	if strings.TrimSpace(id) == "1" {
		return fmt.Errorf("campaign id cannot use the legacy singleton id")
	}
	if len(id) > 80 {
		return fmt.Errorf("campaign id is too long")
	}
	return nil
}
