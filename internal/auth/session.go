package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/threadkeep/threadkeep/internal/config"
)

type Manager struct {
	username     string
	password     string
	cookieSecret []byte
	cookieName   string
	ttl          time.Duration
	cookieSecure bool
	now          func() time.Time
}

type Claims struct {
	Subject   string `json:"sub"`
	ExpiresAt int64  `json:"exp"`
	IssuedAt  int64  `json:"iat"`
}

func NewManager(cfg config.AuthConfig) (*Manager, error) {
	username := strings.TrimSpace(cfg.Username)
	if username == "" {
		return nil, fmt.Errorf("auth username is required")
	}
	if cfg.Password == "" {
		return nil, fmt.Errorf("auth password is required")
	}
	if cfg.CookieSecret == "" {
		return nil, fmt.Errorf("auth cookie_secret is required")
	}
	cookieName := strings.TrimSpace(cfg.CookieName)
	if cookieName == "" {
		cookieName = "threadkeep_session"
	}
	ttlHours := cfg.SessionTTLHours
	if ttlHours <= 0 {
		ttlHours = 168
	}
	return &Manager{
		username:     username,
		password:     cfg.Password,
		cookieSecret: []byte(cfg.CookieSecret),
		cookieName:   cookieName,
		ttl:          time.Duration(ttlHours) * time.Hour,
		cookieSecure: cfg.CookieSecure,
		now:          time.Now,
	}, nil
}

func (m *Manager) Authenticate(username string, password string) bool {
	usernameOK := subtle.ConstantTimeCompare([]byte(strings.TrimSpace(username)), []byte(m.username)) == 1
	passwordOK := subtle.ConstantTimeCompare([]byte(password), []byte(m.password)) == 1
	return usernameOK && passwordOK
}

func (m *Manager) IsAuthenticated(r *http.Request) bool {
	cookie, err := r.Cookie(m.cookieName)
	if err != nil {
		return false
	}
	claims, err := m.parseCookieValue(cookie.Value)
	if err != nil {
		return false
	}
	return claims.Subject == m.username && m.now().Unix() < claims.ExpiresAt
}

func (m *Manager) LoginCookie() *http.Cookie {
	now := m.now()
	claims := Claims{
		Subject:   m.username,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(m.ttl).Unix(),
	}
	value, err := m.signClaims(claims)
	if err != nil {
		// signClaims only fails if Claims stops being JSON-serializable.
		panic(err)
	}
	return &http.Cookie{
		Name:     m.cookieName,
		Value:    value,
		Path:     "/",
		Expires:  now.Add(m.ttl),
		MaxAge:   int(m.ttl.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   m.cookieSecure,
	}
}

func (m *Manager) LogoutCookie() *http.Cookie {
	return &http.Cookie{
		Name:     m.cookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   m.cookieSecure,
	}
}

func (m *Manager) signClaims(claims Claims) (string, error) {
	data, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(data)
	signature := m.sign(payload)
	return payload + "." + signature, nil
}

func (m *Manager) parseCookieValue(value string) (Claims, error) {
	payload, signature, ok := strings.Cut(value, ".")
	if !ok || payload == "" || signature == "" {
		return Claims{}, fmt.Errorf("invalid session cookie")
	}
	expected := m.sign(payload)
	if subtle.ConstantTimeCompare([]byte(signature), []byte(expected)) != 1 {
		return Claims{}, fmt.Errorf("invalid session signature")
	}
	data, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return Claims{}, err
	}
	var claims Claims
	if err := json.Unmarshal(data, &claims); err != nil {
		return Claims{}, err
	}
	if claims.Subject == "" || claims.ExpiresAt == 0 {
		return Claims{}, fmt.Errorf("invalid session claims")
	}
	return claims, nil
}

func (m *Manager) sign(payload string) string {
	mac := hmac.New(sha256.New, m.cookieSecret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
