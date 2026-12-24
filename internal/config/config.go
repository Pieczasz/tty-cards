// Package config reads the server's environment into one validated Config, failing the boot on any malformed value.
package config

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strconv"
	"time"
)

const DefaultAPIPort = 6970
const fallbackVersion = "0.1.0"
const exampleDBPassword Secret = "your_local_database_password"

const (
	envProduction  = "production"
	envDevelopment = "development"
	envStaging     = "staging"
)

type Config struct {
	Env            string
	ServerHost     string
	ServerPort     int
	ServiceVersion string

	APIPort              int
	APIAllowOrigin       string
	APIRequestsPerMinute int
	APITrustProxy        bool

	ProxyProtocol     bool
	ProxyTrustedCIDRs []netip.Prefix

	MaxConnections int
	SSHKeyPath     string

	DBHost         string
	DBPort         int
	DBUser         string
	DBName         string
	DBPassword     Secret
	DBSSLMode      string
	DBMaxOpenConns int

	OTelEndpoint string
	LogLevel     slog.Level

	RateLimitCount          int
	RateLimitWindow         time.Duration
	RegistrationLimit       int
	RegistrationWindow      time.Duration
	RegistrationLimitWide   int
	RegistrationGlobalLimit int
}

func (c *Config) IsProduction() bool { return c.Env == envProduction }

func (c *Config) IsDevelopment() bool { return c.Env == envDevelopment }

func (c *Config) LogEnvironment(ctx context.Context) {
	if c.IsProduction() {
		slog.InfoContext(ctx, "environment resolved", "environment", c.Env)
		return
	}
	slog.WarnContext(ctx, "environment is not production: set ENV=production on a production host",
		"environment", c.Env)
}

func Load() (*Config, error) {
	environment, err := resolveEnvironment()
	if err != nil {
		return nil, err
	}

	r := &envReader{}
	cfg := &Config{Env: environment}
	r.readServer(cfg)
	r.readStatsAPI(cfg)
	r.readDatabase(cfg)
	r.readTelemetry(cfg)
	r.readRateLimits(cfg)
	if err := errors.Join(r.err, cfg.Validate()); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

func (r *envReader) readServer(cfg *Config) {
	cfg.ServerHost = getEnv("SERVER_HOST", "0.0.0.0")
	cfg.ServerPort = r.int("SERVER_PORT", 6969)
	cfg.ServiceVersion = getEnv("SERVICE_VERSION", detectVersion())
	cfg.ProxyProtocol = r.bool("PROXY_PROTOCOL", true)
	cfg.ProxyTrustedCIDRs = r.prefixes("PROXY_TRUSTED_CIDRS")
	cfg.MaxConnections = r.int("MAX_CONNECTIONS", 1000)
	cfg.SSHKeyPath = getEnv("SSH_KEY_PATH", ".tty-cards/host_key")
}

func (r *envReader) readStatsAPI(cfg *Config) {
	cfg.APIPort = r.int("API_PORT", DefaultAPIPort)
	cfg.APIAllowOrigin = getEnv("API_ALLOW_ORIGIN", "*")
	cfg.APIRequestsPerMinute = r.int("API_REQUESTS_PER_MINUTE", 120)
	cfg.APITrustProxy = r.bool("API_TRUST_PROXY", false)
}

func (r *envReader) readDatabase(cfg *Config) {
	cfg.DBHost = getEnv("DB_HOST", "localhost")
	cfg.DBPort = r.int("DB_PORT", 5432)
	cfg.DBUser = getEnv("DB_USER", "postgres")
	cfg.DBName = getEnv("DB_NAME", "tty_cards")
	cfg.DBPassword = Secret(getEnv("DB_PASSWORD", ""))
	cfg.DBSSLMode = getEnv("DB_SSLMODE", defaultSSLMode(cfg.Env))
	cfg.DBMaxOpenConns = r.int("DB_MAX_OPEN_CONNS", 25)
}

func defaultSSLMode(environment string) string {
	if environment == envDevelopment {
		return "disable"
	}
	return "require"
}

func (r *envReader) readTelemetry(cfg *Config) {
	cfg.OTelEndpoint = r.endpointURL("OTEL_EXPORTER_OTLP_ENDPOINT", defaultOTelEndpoint(cfg.Env))
	cfg.LogLevel = r.logLevel("LOG_LEVEL")
}

func defaultOTelEndpoint(environment string) string {
	if environment == envProduction {
		return "https://localhost:4317"
	}
	return "http://localhost:4317"
}

func (r *envReader) readRateLimits(cfg *Config) {
	cfg.RateLimitCount = r.int("RATE_LIMIT_CONNECTIONS", 5)
	cfg.RateLimitWindow = r.duration("RATE_LIMIT_WINDOW", time.Second)
	cfg.RegistrationLimit = r.int("REGISTRATION_LIMIT", 5)
	cfg.RegistrationWindow = r.duration("REGISTRATION_WINDOW", time.Hour)
	cfg.RegistrationLimitWide = r.int("REGISTRATION_LIMIT_WIDE", 20)
	cfg.RegistrationGlobalLimit = r.int("REGISTRATION_GLOBAL_LIMIT", 600)
}

func (c *Config) Validate() error {
	errs := []error{c.validateDB(), c.validateProxy()}
	for _, check := range []struct {
		bad bool
		msg string
	}{
		{!isPort(c.ServerPort), "SERVER_PORT must be between 1 and 65535"},
		{!isPort(c.APIPort), "API_PORT must be between 1 and 65535"},
		{!isPort(c.DBPort), "DB_PORT must be between 1 and 65535"},
		{c.RateLimitCount < 1, "RATE_LIMIT_CONNECTIONS must be at least 1"},
		{c.RateLimitWindow < time.Millisecond, "RATE_LIMIT_WINDOW must be at least 1ms"},
		{c.APIRequestsPerMinute < 1, "API_REQUESTS_PER_MINUTE must be at least 1"},
		{c.DBMaxOpenConns < 1, "DB_MAX_OPEN_CONNS must be at least 1"},
		{c.MaxConnections < 1, "MAX_CONNECTIONS must be at least 1"},
		{c.RegistrationLimit < 1, "REGISTRATION_LIMIT must be at least 1"},
		{c.RegistrationLimitWide < 1, "REGISTRATION_LIMIT_WIDE must be at least 1"},
		{c.RegistrationGlobalLimit < 1, "REGISTRATION_GLOBAL_LIMIT must be at least 1"},
		{c.RegistrationWindow < time.Second, "REGISTRATION_WINDOW must be at least 1s"},
	} {
		if check.bad {
			errs = append(errs, errors.New(check.msg))
		}
	}
	return errors.Join(errs...)
}

func isPort(n int) bool { return n >= 1 && n <= 65535 }

func (c *Config) validateDB() error {
	return errors.Join(c.validateDBPassword(), c.validateDBSSLMode())
}

func (c *Config) validateDBPassword() error {
	if c.IsProduction() && c.DBPassword == "" {
		return errors.New("DB_PASSWORD is required when ENV=production")
	}
	if !c.IsDevelopment() && c.DBPassword == exampleDBPassword {
		return fmt.Errorf("DB_PASSWORD is the .env.example placeholder; set a real password when ENV=%s", c.Env)
	}
	return nil
}

func (c *Config) validateDBSSLMode() error {
	if c.IsDevelopment() {
		return nil
	}
	switch c.DBSSLMode {
	case "require", "verify-ca", "verify-full":
		return nil
	}
	return fmt.Errorf("DB_SSLMODE=%s is not allowed with ENV=%s; use require, verify-ca or verify-full",
		c.DBSSLMode, c.Env)
}

func (c *Config) validateProxy() error {
	var errs []error
	for _, prefix := range c.ProxyTrustedCIDRs {
		if isWholeInternet(prefix) {
			errs = append(errs, fmt.Errorf("PROXY_TRUSTED_CIDRS must not contain %s", prefix))
		}
	}
	trustsAProxy := c.ProxyProtocol || c.APITrustProxy
	if trustsAProxy && !c.IsDevelopment() && len(c.ProxyTrustedCIDRs) == 0 {
		errs = append(errs, errors.New("PROXY_TRUSTED_CIDRS is required when PROXY_PROTOCOL or API_TRUST_PROXY is enabled outside development"))
	}
	return errors.Join(errs...)
}

func isWholeInternet(prefix netip.Prefix) bool {
	return prefix.Bits() == 0
}

// A URL, not keyword/value pairs: unquoted, an empty or spaced password there swallows the keywords after it.
func (c *Config) DSN() string {
	dsn := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.DBUser, c.DBPassword.Reveal()),
		Host:   net.JoinHostPort(c.DBHost, strconv.Itoa(c.DBPort)),
		Path:   "/" + c.DBName,
		RawQuery: url.Values{
			"sslmode":  {c.DBSSLMode},
			"TimeZone": {"UTC"},
		}.Encode(),
	}
	return dsn.String()
}

func detectVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return fallbackVersion
	}
	return normalizeVersion(info.Main.Version)
}

func normalizeVersion(version string) string {
	if version == "" || version == "(devel)" {
		return fallbackVersion
	}
	return version
}
