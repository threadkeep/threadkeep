package auth

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/threadkeep/threadkeep/internal/config"
)

func TestAuthenticateAndSessionCookie(t *testing.T) {
	manager := newTestManager(t)
	now := time.Date(2026, 5, 7, 20, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }

	if !manager.Authenticate("keeper", "secret") {
		t.Fatal("expected configured credentials to authenticate")
	}
	if manager.Authenticate("keeper", "wrong") {
		t.Fatal("wrong password authenticated")
	}

	cookie := manager.LoginCookie()
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(cookie)
	if !manager.IsAuthenticated(req) {
		t.Fatal("fresh session cookie was not authenticated")
	}

	manager.now = func() time.Time { return now.Add(25 * time.Hour) }
	if manager.IsAuthenticated(req) {
		t.Fatal("expired session cookie authenticated")
	}
}

func TestTamperedSessionCookieFails(t *testing.T) {
	manager := newTestManager(t)
	cookie := manager.LoginCookie()
	cookie.Value += "x"
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(cookie)
	if manager.IsAuthenticated(req) {
		t.Fatal("tampered session cookie authenticated")
	}
}

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	manager, err := NewManager(config.AuthConfig{
		Username:        "keeper",
		Password:        "secret",
		CookieSecret:    "test-cookie-secret",
		CookieName:      "tk_test",
		SessionTTLHours: 24,
	})
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	return manager
}
