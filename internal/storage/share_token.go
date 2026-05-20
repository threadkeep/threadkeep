package storage

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
)

const campaignShareTokenBytes = 32

func NewCampaignShareToken() (string, error) {
	token := make([]byte, campaignShareTokenBytes)
	if _, err := rand.Read(token); err != nil {
		return "", fmt.Errorf("generate campaign share token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(token), nil
}

func validateCampaignShareToken(token string) error {
	token = strings.TrimSpace(token)
	if len(token) < 32 {
		return fmt.Errorf("campaign share token is too short")
	}
	for _, r := range token {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return fmt.Errorf("campaign share token contains invalid characters")
	}
	return nil
}
