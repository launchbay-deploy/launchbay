package config

import (
	"fmt"
	"launchbay/internal/signin"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/kelseyhightower/envconfig"
)

// Config holds all application configuration
type Config struct {
	// Server configuration
	ServerPort int    `envconfig:"SERVER_PORT" default:"8080"`
	ServerHost string `envconfig:"SERVER_HOST" default:"0.0.0.0"`

	// Database configuration
	DBHost     string `envconfig:"DB_HOST" default:"localhost"`
	DBPort     int    `envconfig:"DB_PORT" default:"5432"`
	DBUser     string `envconfig:"DB_USER" default:"launchbay"`
	DBPassword string `envconfig:"DB_PASSWORD" default:"launchbay"`
	DBName     string `envconfig:"DB_NAME" default:"launchbay"`
	DBSSLMode  string `envconfig:"DB_SSLMODE" default:"disable"`

	// API configuration
	APITitle string `envconfig:"API_TITLE" default:"LaunchBay API"`
	// APIVersion overrides the version the build was stamped with. Leave it
	// unset to report the build's own version; see buildinfo.Version.
	APIVersion string `envconfig:"API_VERSION"`

	// NATS configuration
	NATSURL string `envconfig:"NATS_URL" default:"nats://localhost:4222"`

	// River Queue database configuration (defaults to same host/user as main DB)
	RiverDBHost     string `envconfig:"RIVER_DB_HOST"`
	RiverDBPort     int    `envconfig:"RIVER_DB_PORT"`
	RiverDBUser     string `envconfig:"RIVER_DB_USER"`
	RiverDBPassword string `envconfig:"RIVER_DB_PASSWORD"`
	RiverDBName     string `envconfig:"RIVER_DB_NAME" default:"launchbay_queue"`
	RiverDBSSLMode  string `envconfig:"RIVER_DB_SSLMODE"`

	// API Instance ID (defaults to hostname if not set)
	APIID string `envconfig:"API_ID"`

	// Logger configuration
	LogLevel  string `envconfig:"LOG_LEVEL" default:"info"`
	LogFormat string `envconfig:"LOG_FORMAT" default:"text"`

	// Ent ORM configuration
	EntDebug bool `envconfig:"ENT_DEBUG" default:"false"`

	// GitHub App configuration. Optional: without it, the GitHub integration
	// (GitHub connections and the GitHub Actions step) is unavailable and says
	// so when used. Each installation registers a GitHub App of its own.
	GitHubAppName           string `envconfig:"GITHUB_APP_NAME" default:""`
	GitHubAppID             string `envconfig:"GITHUB_APP_ID" default:""`
	GitHubAppPrivateKeyPath string `envconfig:"GITHUB_APP_PRIVATE_KEY_PATH" default:""`

	// Secret configured on the GitHub App itself, used to verify the
	// X-Hub-Signature-256 header on incoming webhook deliveries. A GitHub App
	// has a single webhook URL and a single secret shared by every installation,
	// so this is global rather than per-organization.
	//
	// Webhook deliveries are rejected when this is unset.
	GitHubWebhookSecret string `envconfig:"GITHUB_WEBHOOK_SECRET" default:""`

	// Frontend configuration
	FrontendBaseURL string `envconfig:"FRONTEND_BASE_URL" default:"http://localhost:5173"`

	// JWT Authentication configuration
	JWTSecret           string `envconfig:"JWT_SECRET" required:"true"`
	JWTAccessExpiration int    `envconfig:"JWT_ACCESS_EXPIRATION" default:"3600"` // 1 hour in seconds
	// JWTRefreshExpiration defaults by sign-in method when unset: 12 hours for
	// oidc, 7 days for password.
	JWTRefreshExpiration int `envconfig:"JWT_REFRESH_EXPIRATION" default:"0"`

	// Sign-in configuration, resolved by signin.Resolve
	SignInMethod             string `envconfig:"SIGN_IN_METHOD" default:""`
	OIDCIssuer               string `envconfig:"OIDC_ISSUER" default:""`
	OIDCClientID             string `envconfig:"OIDC_CLIENT_ID" default:""`
	OIDCTrustUnverifiedEmail bool   `envconfig:"OIDC_TRUST_UNVERIFIED_EMAIL" default:"false"`
	// OIDCClientSecret makes the API redeem the authorization code instead of
	// the browser, for identity providers such as Google that require a
	// secret at the token endpoint. See docs/sign-in.md.
	OIDCClientSecret string `envconfig:"OIDC_CLIENT_SECRET" default:""`

	// Deprecated sign-in configuration from when Auth0 was the only identity
	// provider
	Auth0Enabled  bool   `envconfig:"AUTH0_ENABLED" default:"false"`
	Auth0Issuer   string `envconfig:"AUTH0_ISSUER" default:""`
	Auth0ClientID string `envconfig:"AUTH0_CLIENT_ID" default:""`
	Auth0JWKSURL  string `envconfig:"AUTH0_JWKS_URL" default:""`
	Auth0Audience string `envconfig:"AUTH0_AUDIENCE" default:""`

	// ArtifactBucket is where artifacts are stored: gs://bucket for Google
	// Cloud Storage or s3://bucket for S3 and S3-compatible stores, with an
	// optional folder (gs://bucket/launchbay/) and, for S3-compatible stores
	// that need it, ?path_style=true. Credentials come from the cloud's own
	// environment. Optional: without a bucket, artifact storage is off and
	// the artifact endpoints say so. See storage.ParseBucketURL.
	ArtifactBucket string `envconfig:"ARTIFACT_BUCKET" default:""`

	// Secrets configuration
	//
	// SecretsEncryptionKeys is the key ring the built-in database secret
	// backend encrypts with: a comma-separated list of `id:base64key`, each
	// key 32 bytes once decoded. The API refuses to start without it rather
	// than accept secrets it cannot encrypt.
	//
	// Rotation is additive: append a new key and it becomes the one new
	// writes use, while older ciphertext keeps reading until it is rewritten.
	// SecretsEncryptionPrimaryKeyID overrides which key encrypts.
	SecretsEncryptionKeys         string `envconfig:"SECRETS_ENCRYPTION_KEYS" default:""`
	SecretsEncryptionPrimaryKeyID string `envconfig:"SECRETS_ENCRYPTION_PRIMARY_KEY_ID" default:""`

	// SecretsBackends declares backends beyond the built-in database one, as
	// semicolon-separated entries of comma-separated key=value pairs:
	//
	//	name=team-vault,type=vault;name=cluster,type=kubernetes,orgs=acme|beta
	//
	// name and type are required, centralized defaults to false, and orgs is a
	// pipe-separated allowlist of organization names. A name also becomes an
	// satellite's environment prefix, so two names that differ only by hyphen
	// against underscore are refused. See secrets.ParseInstanceConfigs.
	SecretsBackends string `envconfig:"SECRETS_BACKENDS" default:""`

	// CORS configuration
	// Comma-separated list of allowed origins, or "*" for all origins
	CORSAllowedOrigins string `envconfig:"CORS_ALLOWED_ORIGINS" default:"*"`

	// MCP configuration
	//
	// MCPEnabled mounts the MCP server at /mcp together with the OAuth
	// authorization server it needs (/.well-known/*, /oauth/*). Off by default.
	// It requires APIPublicURL, because the metadata documents advertise
	// absolute URLs and access tokens name the MCP server as their audience.
	MCPEnabled bool `envconfig:"MCP_ENABLED" default:"false"`

	// APIPublicURL is the API's externally reachable base URL, exactly as
	// clients use it, such as https://launchbay-api.example.com. No path.
	APIPublicURL string `envconfig:"API_PUBLIC_URL" default:""`
}

// SatelliteConfig holds all satellite configuration
type SatelliteConfig struct {
	// Server connection
	ServerAddr    string `envconfig:"SATELLITE_SERVER_ADDR" default:"localhost:8080"`
	OrgID         string `envconfig:"SATELLITE_ORG_ID"`
	SatelliteName string `envconfig:"SATELLITE_NAME"`
	APIKey        string `envconfig:"SATELLITE_API_KEY"`
	UseTLS        bool   `envconfig:"SATELLITE_USE_TLS" default:"false"`

	// Targeting configuration
	TargetsJSON string `envconfig:"SATELLITE_TARGETS_JSON"`

	// Capabilities (comma-separated list)
	Capabilities string `envconfig:"SATELLITE_CAPABILITIES"`

	// Execution configuration
	MaxParallelTasks int `envconfig:"SATELLITE_MAX_PARALLEL_TASKS" default:"0"`

	// A Vault backend's settings are per backend name, not global, so they are
	// read from the environment directly rather than declared here. See
	// satelliteexec.VaultConfigsFromEnvironment.

	// Logger configuration
	LogLevel  string `envconfig:"SATELLITE_LOG_LEVEL" default:"debug"`
	LogFormat string `envconfig:"SATELLITE_LOG_FORMAT" default:"text"`
}

// LoadSatellite loads satellite configuration from environment variables
func LoadSatellite() (*SatelliteConfig, error) {
	var cfg SatelliteConfig

	if err := envconfig.Process("", &cfg); err != nil {
		return nil, fmt.Errorf("failed to process environment variables: %w", err)
	}

	return &cfg, nil
}

// Load loads configuration from environment variables
func Load() (*Config, error) {
	var cfg Config

	if err := envconfig.Process("", &cfg); err != nil {
		return nil, fmt.Errorf("failed to process environment variables: %w", err)
	}

	// If API_ID is not set, default to hostname
	if cfg.APIID == "" {
		hostname, err := os.Hostname()
		if err != nil {
			return nil, fmt.Errorf("failed to get hostname for API_ID: %w", err)
		}
		cfg.APIID = hostname
	}

	// Default River DB settings to main DB settings if not specified
	if cfg.RiverDBHost == "" {
		cfg.RiverDBHost = cfg.DBHost
	}
	if cfg.RiverDBPort == 0 {
		cfg.RiverDBPort = cfg.DBPort
	}
	if cfg.RiverDBUser == "" {
		cfg.RiverDBUser = cfg.DBUser
	}
	if cfg.RiverDBPassword == "" {
		cfg.RiverDBPassword = cfg.DBPassword
	}
	if cfg.RiverDBSSLMode == "" {
		cfg.RiverDBSSLMode = cfg.DBSSLMode
	}

	if err := cfg.validateMCP(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// validateMCP checks the MCP settings and normalizes APIPublicURL.
func (c *Config) validateMCP() error {
	c.APIPublicURL = strings.TrimRight(strings.TrimSpace(c.APIPublicURL), "/")
	if !c.MCPEnabled {
		return nil
	}
	if c.APIPublicURL == "" {
		return fmt.Errorf("MCP_ENABLED is set but API_PUBLIC_URL is not: set API_PUBLIC_URL to the API's externally reachable base URL, such as https://launchbay-api.example.com")
	}
	u, err := url.Parse(c.APIPublicURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("API_PUBLIC_URL %q must be an absolute http or https URL", c.APIPublicURL)
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("API_PUBLIC_URL %q must be the API's base URL, with no path, query or fragment", c.APIPublicURL)
	}
	return nil
}

// SignInEnv returns the sign-in configuration for signin.Resolve
func (c *Config) SignInEnv() signin.Env {
	return signin.Env{
		SignInMethod:         c.SignInMethod,
		OIDCIssuer:           c.OIDCIssuer,
		OIDCClientID:         c.OIDCClientID,
		OIDCClientSecret:     c.OIDCClientSecret,
		FrontendBaseURL:      c.FrontendBaseURL,
		TrustUnverifiedEmail: c.OIDCTrustUnverifiedEmail,
		RefreshTokenLifetime: time.Duration(c.JWTRefreshExpiration) * time.Second,
		Auth0Enabled:         c.Auth0Enabled,
		Auth0Issuer:          c.Auth0Issuer,
		Auth0ClientID:        c.Auth0ClientID,
		Auth0JWKSURL:         c.Auth0JWKSURL,
		Auth0Audience:        c.Auth0Audience,
	}
}

// ConnectionString returns the PostgreSQL database connection string
func (c *Config) ConnectionString() string {
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		c.DBHost, c.DBPort, c.DBUser, c.DBPassword, c.DBName, c.DBSSLMode)
}

// Address returns the server address in host:port format
func (c *Config) Address() string {
	return fmt.Sprintf("%s:%d", c.ServerHost, c.ServerPort)
}

// RiverConnectionString returns the River database connection string
func (c *Config) RiverConnectionString() string {
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		c.RiverDBHost, c.RiverDBPort, c.RiverDBUser, c.RiverDBPassword, c.RiverDBName, c.RiverDBSSLMode)
}

// CORSOrigins returns the list of allowed CORS origins
// If the value is "*", it returns ["*"] to allow all origins
// Otherwise, it splits the comma-separated list into individual origins
func (c *Config) CORSOrigins() []string {
	if c.CORSAllowedOrigins == "*" {
		return []string{"*"}
	}
	origins := strings.Split(c.CORSAllowedOrigins, ",")
	// Trim whitespace from each origin
	for i, origin := range origins {
		origins[i] = strings.TrimSpace(origin)
	}
	return origins
}
