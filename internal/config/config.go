package config

import (
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

// ServerConfig holds configuration for the central wejscia-server.
type ServerConfig struct {
	Port        string
	PublicURL   string
	DBPath      string
	Timezone    string

	// Keycloak OIDC
	KeycloakIssuerURL    string
	KeycloakClientID     string
	KeycloakClientSecret string
	KeycloakRedirectURL  string
	SessionSecret        string
	DevBypassAuth        bool
	DevBypassRoles       []string

	// SMTP
	SMTPHost string
	SMTPPort int
	SMTPUser string
	SMTPPass string
	SMTPFrom string
	SMTPTLS  bool

	// Google Wallet
	GoogleWalletIssuerID        string
	GoogleWalletClassID         string
	GoogleWalletCredentialsFile string

	// Apple Wallet
	ApplePassCertPath string
	ApplePassKeyPath  string
	ApplePassWWDRPath string
	ApplePassTeamID   string
	ApplePassTypeID   string
}

// TerminalConfig holds configuration for the local wejscia-terminal.
type TerminalConfig struct {
	Host                string
	Port                string
	DBPath              string
	ServerURL           string
	Timezone            string
	AllowedLocalOrigins []string
	SyncIntervalSeconds int
}

// LoadServerConfig reads server configuration from environment variables (and optional .env).
func LoadServerConfig() *ServerConfig {
	_ = godotenv.Load()

	return &ServerConfig{
		Port:                        getEnv("SERVER_PORT", "8094"),
		PublicURL:                   strings.TrimRight(getEnv("PUBLIC_URL", "https://wejscia.sosnowa.it"), "/"),
		DBPath:                      getEnv("DB_PATH", "./data/wejscia.db"),
		Timezone:                    getEnv("TZ", "Europe/Warsaw"),
		KeycloakIssuerURL:           getEnv("KEYCLOAK_ISSUER_URL", "https://sso.sosnowa.it/realms/OSM%20Sosnowa"),
		KeycloakClientID:            getEnv("KEYCLOAK_CLIENT_ID", "wejscia-client"),
		KeycloakClientSecret:        getEnv("KEYCLOAK_CLIENT_SECRET", ""),
		KeycloakRedirectURL:         getEnv("KEYCLOAK_REDIRECT_URL", "https://wejscia.sosnowa.it/auth/callback"),
		SessionSecret:               getEnv("SESSION_SECRET", "dev-secret-change-in-production-32bytes"),
		DevBypassAuth:               getEnvBool("DEV_BYPASS_AUTH", false),
		DevBypassRoles:              splitCSV(getEnv("DEV_BYPASS_ROLES", "wejscia-admin")),
		SMTPHost:                    getEnv("SMTP_HOST", ""),
		SMTPPort:                    getEnvInt("SMTP_PORT", 587),
		SMTPUser:                    getEnv("SMTP_USER", ""),
		SMTPPass:                    getEnv("SMTP_PASS", ""),
		SMTPFrom:                    getEnv("SMTP_FROM", "wejscia@sosnowa.it"),
		SMTPTLS:                     getEnvBool("SMTP_TLS", true),
		GoogleWalletIssuerID:        getEnv("GOOGLE_WALLET_ISSUER_ID", ""),
		GoogleWalletClassID:         getEnv("GOOGLE_WALLET_CLASS_ID", ""),
		GoogleWalletCredentialsFile: getEnv("GOOGLE_WALLET_CREDENTIALS_FILE", ""),
		ApplePassCertPath:           getEnv("APPLE_PASS_CERT_PATH", ""),
		ApplePassKeyPath:            getEnv("APPLE_PASS_KEY_PATH", ""),
		ApplePassWWDRPath:           getEnv("APPLE_PASS_WWDR_PATH", ""),
		ApplePassTeamID:             getEnv("APPLE_PASS_TEAM_ID", ""),
		ApplePassTypeID:             getEnv("APPLE_PASS_TYPE_ID", "pass.it.sosnowa.wejscia"),
	}
}

// LoadTerminalConfig reads local terminal configuration from environment variables (and optional .env).
func LoadTerminalConfig() *TerminalConfig {
	_ = godotenv.Load()

	return &TerminalConfig{
		Host:                getEnv("TERMINAL_HOST", "127.0.0.1"),
		Port:                getEnv("TERMINAL_PORT", "18095"),
		DBPath:              getEnv("TERMINAL_DB_PATH", "./terminal.db"),
		ServerURL:           strings.TrimRight(getEnv("WEJSCIA_SERVER_URL", "https://wejscia.sosnowa.it"), "/"),
		Timezone:            getEnv("TZ", "Europe/Warsaw"),
		AllowedLocalOrigins: splitCSV(getEnv("ALLOWED_LOCAL_ORIGINS", "https://portiernia.org,http://127.0.0.1:8080,http://localhost:8080")),
		SyncIntervalSeconds: getEnvInt("SYNC_INTERVAL_SECONDS", 20),
	}
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if v == "" {
		return fallback
	}
	return v == "true" || v == "1" || v == "yes"
}

func getEnvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
