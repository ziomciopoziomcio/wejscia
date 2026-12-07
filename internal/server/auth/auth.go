package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"

	"wejscia/internal/config"
	"wejscia/internal/models"
	"wejscia/internal/server/db"
)

const (
	sessionCookieName = "wejscia_session"
	stateCookieName   = "wejscia_oauth_state"
)

type UserSession struct {
	Sub   string   `json:"sub"`
	Email string   `json:"email"`
	Name  string   `json:"name"`
	Roles []string `json:"roles"`
	SID   string   `json:"sid,omitempty"`
	jwt.RegisteredClaims
}

func (u *UserSession) HasRole(role string) bool {
	for _, r := range u.Roles {
		if r == role {
			return true
		}
	}
	return false
}

func (u *UserSession) HasAnyRole(roles ...string) bool {
	for _, want := range roles {
		if u.HasRole(want) {
			return true
		}
	}
	return false
}

func (u *UserSession) IsAdmin() bool {
	return u.HasRole(models.RoleAdmin)
}

func (u *UserSession) IsWychowawca() bool {
	return u.HasRole(models.RoleWychowawca)
}

func (u *UserSession) IsPortier() bool {
	return u.HasRole(models.RolePortier)
}

type contextKey string

const userContextKey contextKey = "wejscia_user"

func UserFromContext(ctx context.Context) *UserSession {
	u, _ := ctx.Value(userContextKey).(*UserSession)
	return u
}

type Manager struct {
	cfg           *config.ServerConfig
	store         *db.Store
	provider      *oidc.Provider
	oauth2Config  oauth2.Config
	verifier      *oidc.IDTokenVerifier
	endSessionURL string
	idTokens      sync.Map // sid -> raw id_token for OIDC logout
	onForbidden   func(w http.ResponseWriter, r *http.Request)
}

func NewManager(ctx context.Context, cfg *config.ServerConfig, store *db.Store, onForbidden func(w http.ResponseWriter, r *http.Request)) (*Manager, error) {
	m := &Manager{
		cfg:         cfg,
		store:       store,
		onForbidden: onForbidden,
	}

	if cfg.DevBypassAuth {
		return m, nil
	}

	provider, err := oidc.NewProvider(ctx, cfg.KeycloakIssuerURL)
	if err != nil {
		return nil, fmt.Errorf("oidc provider init: %w", err)
	}
	m.provider = provider
	m.verifier = provider.Verifier(&oidc.Config{ClientID: cfg.KeycloakClientID})
	m.oauth2Config = oauth2.Config{
		ClientID:     cfg.KeycloakClientID,
		ClientSecret: cfg.KeycloakClientSecret,
		RedirectURL:  cfg.KeycloakRedirectURL,
		Endpoint:     provider.Endpoint(),
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}

	var meta struct {
		EndSessionEndpoint string `json:"end_session_endpoint"`
	}
	if err := provider.Claims(&meta); err == nil && meta.EndSessionEndpoint != "" {
		m.endSessionURL = meta.EndSessionEndpoint
	} else {
		m.endSessionURL = strings.TrimRight(cfg.KeycloakIssuerURL, "/") + "/protocol/openid-connect/logout"
	}

	return m, nil
}

func (m *Manager) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if m.cfg.DevBypassAuth {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	state := randomBase64(24)
	http.SetCookie(w, &http.Cookie{
		Name:     stateCookieName,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   300,
	})
	http.Redirect(w, r, m.oauth2Config.AuthCodeURL(state), http.StatusFound)
}

func (m *Manager) HandleCallback(w http.ResponseWriter, r *http.Request) {
	if m.cfg.DevBypassAuth {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	stateCookie, err := r.Cookie(stateCookieName)
	if err != nil || stateCookie.Value != r.URL.Query().Get("state") {
		http.Error(w, "Nieprawidłowy parametr stanu logowania.", http.StatusBadRequest)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: stateCookieName, Value: "", Path: "/", MaxAge: -1})

	code := r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "Brak kodu autoryzacji.", http.StatusBadRequest)
		return
	}

	token, err := m.oauth2Config.Exchange(r.Context(), code)
	if err != nil {
		http.Error(w, "Błąd wymiany tokenu OIDC.", http.StatusUnauthorized)
		return
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok {
		http.Error(w, "Brak id_token w odpowiedzi OIDC.", http.StatusUnauthorized)
		return
	}

	idToken, err := m.verifier.Verify(r.Context(), rawIDToken)
	if err != nil {
		http.Error(w, "Weryfikacja tokenu tożsamości nie powiodła się.", http.StatusUnauthorized)
		return
	}

	var claims map[string]any
	if err := idToken.Claims(&claims); err != nil {
		http.Error(w, "Błąd odczytu danych użytkownika.", http.StatusUnauthorized)
		return
	}

	sub, _ := claims["sub"].(string)
	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)
	if name == "" {
		name, _ = claims["preferred_username"].(string)
	}
	if name == "" {
		name = email
	}

	roles := extractRoles(claims, m.cfg.KeycloakClientID)
	// Also check access_token claims if roles weren't mapped into id_token
	if len(roles) == 0 && token.AccessToken != "" {
		if accessClaims := parseUnverifiedJWTClaims(token.AccessToken); accessClaims != nil {
			roles = extractRoles(accessClaims, m.cfg.KeycloakClientID)
		}
	}

	_ = m.store.UpsertKnownUser(models.KnownUser{
		Sub:   sub,
		Email: email,
		Name:  name,
		Roles: strings.Join(roles, ","),
	})

	sid := randomBase64(16)
	m.idTokens.Store(sid, rawIDToken)

	sess := UserSession{
		Sub:   sub,
		Email: email,
		Name:  name,
		Roles: roles,
		SID:   sid,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(12 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}

	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, sess).SignedString([]byte(m.cfg.SessionSecret))
	if err != nil {
		http.Error(w, "Błąd tworzenia sesji.", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    signed,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   12 * 3600,
	})
	http.Redirect(w, r, "/", http.StatusFound)
}

func (m *Manager) HandleLogout(w http.ResponseWriter, r *http.Request) {
	sess := m.readSession(r)
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: "", Path: "/", MaxAge: -1})

	if m.cfg.DevBypassAuth || m.endSessionURL == "" {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	u, err := url.Parse(m.endSessionURL)
	if err != nil {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	q := u.Query()
	q.Set("post_logout_redirect_uri", m.cfg.PublicURL+"/")
	q.Set("client_id", m.cfg.KeycloakClientID)
	if sess != nil && sess.SID != "" {
		if rawID, ok := m.idTokens.LoadAndDelete(sess.SID); ok {
			if idStr, ok := rawID.(string); ok && idStr != "" {
				q.Set("id_token_hint", idStr)
			}
		}
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// RequireAuth ensures the user is authenticated (or injects dev user if DEV_BYPASS_AUTH=true).
func (m *Manager) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.cfg.DevBypassAuth {
			devUser := &UserSession{
				Sub:   "dev-user",
				Email: "admin@sosnowa.it",
				Name:  "Administrator (Tryb Deweloperski)",
				Roles: m.cfg.DevBypassRoles,
			}
			_ = m.store.UpsertKnownUser(models.KnownUser{
				Sub:   devUser.Sub,
				Email: devUser.Email,
				Name:  devUser.Name,
				Roles: strings.Join(devUser.Roles, ","),
			})
			ctx := context.WithValue(r.Context(), userContextKey, devUser)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		sess := m.readSession(r)
		if sess == nil {
			http.Redirect(w, r, "/auth/login", http.StatusFound)
			return
		}
		if !sess.HasAnyRole(models.RoleAdmin, models.RoleWychowawca, models.RolePortier) {
			m.renderForbidden(w, r)
			return
		}
		ctx := context.WithValue(r.Context(), userContextKey, sess)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireRoles checks that the authenticated user has at least one of the specified roles.
func (m *Manager) RequireRoles(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := UserFromContext(r.Context())
			if u == nil || !u.HasAnyRole(roles...) {
				m.renderForbidden(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (m *Manager) renderForbidden(w http.ResponseWriter, r *http.Request) {
	if m.onForbidden != nil {
		m.onForbidden(w, r)
		return
	}
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte("403 - Brak uprawnień do wyświetlenia tej strony."))
}

func (m *Manager) readSession(r *http.Request) *UserSession {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	var sess UserSession
	tok, err := jwt.ParseWithClaims(c.Value, &sess, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return []byte(m.cfg.SessionSecret), nil
	})
	if err != nil || !tok.Valid {
		return nil
	}
	return &sess
}

func extractRoles(claims map[string]any, clientID string) []string {
	seen := map[string]bool{}
	var roles []string
	addRole := func(r string) {
		if r != "" && !seen[r] {
			seen[r] = true
			roles = append(roles, r)
		}
	}

	if ra, ok := claims["realm_access"].(map[string]any); ok {
		if list, ok := ra["roles"].([]any); ok {
			for _, item := range list {
				if s, ok := item.(string); ok {
					addRole(s)
				}
			}
		}
	}

	if resAccess, ok := claims["resource_access"].(map[string]any); ok && clientID != "" {
		if clientObj, ok := resAccess[clientID].(map[string]any); ok {
			if list, ok := clientObj["roles"].([]any); ok {
				for _, item := range list {
					if s, ok := item.(string); ok {
						addRole(s)
					}
				}
			}
		}
	}

	return roles
}

func parseUnverifiedJWTClaims(raw string) map[string]any {
	parts := strings.Split(raw, ".")
	if len(parts) < 2 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var claims map[string]any
	if err := json.Unmarshal(b, &claims); err != nil {
		return nil
	}
	return claims
}

func randomBase64(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
