package config_test

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("ENV", "development")
	t.Setenv("DB_PASSWORD", "")
	t.Setenv("SERVER_PORT", "")
	t.Setenv("MAX_CONNECTIONS", "")
	t.Setenv("DB_PORT", "")
	t.Setenv("DB_MAX_OPEN_CONNS", "")
	t.Setenv("RATE_LIMIT_CONNECTIONS", "")
	t.Setenv("RATE_LIMIT_WINDOW", "")
	t.Setenv("DB_SSLMODE", "")
	t.Setenv("SERVER_HOST", "")
	t.Setenv("DB_HOST", "")
	t.Setenv("DB_USER", "")
	t.Setenv("DB_NAME", "")
	t.Setenv("SSH_KEY_PATH", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("SERVICE_VERSION", "")

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "development", cfg.Env)
	assert.Equal(t, 6969, cfg.ServerPort)
	assert.Equal(t, "disable", cfg.DBSSLMode)
	assert.Equal(t, 5, cfg.RateLimitCount)
	assert.Equal(t, time.Second, cfg.RateLimitWindow)
	assert.Equal(t, 25, cfg.DBMaxOpenConns)
	assert.Equal(t, "http://localhost:4317", cfg.OTelEndpoint)
	assert.NotEmpty(t, cfg.ServiceVersion)
}

func TestLoad_ProductionRequiresPassword(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("DB_PASSWORD", "")
	t.Setenv("DB_SSLMODE", "require")

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DB_PASSWORD")
}

func TestLoad_SSLModeDefaultsToTLSOutsideDevelopment(t *testing.T) {
	for env, want := range map[string]string{"development": "disable", "staging": "require", "production": "require"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("ENV", env)
			t.Setenv("DB_PASSWORD", "secret")
			t.Setenv("DB_SSLMODE", "")
			t.Setenv("PROXY_PROTOCOL", "false")

			cfg, err := config.Load()
			require.NoError(t, err)
			assert.Equal(t, want, cfg.DBSSLMode)
		})
	}
}

func TestLoad_InvalidPort(t *testing.T) {
	t.Setenv("ENV", "development")
	t.Setenv("SERVER_PORT", "not-a-number")

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "SERVER_PORT")
}

func TestValidate_RateLimit(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{
		Env:             "development",
		RateLimitCount:  0,
		RateLimitWindow: time.Second,
	}
	err := cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "RATE_LIMIT_CONNECTIONS")
}

func TestConfig_DSNRoundTripsAnyPassword(t *testing.T) {
	t.Parallel()

	passwords := []struct {
		name  string
		value string
	}{
		{name: "ordinary", value: "secret"},
		{name: "empty", value: ""},
		{name: "spaced", value: "two words"},
		{name: "looks like more keywords", value: " dbname=other sslmode=disable"},
	}

	for _, pw := range passwords {
		t.Run(pw.name, func(t *testing.T) {
			t.Parallel()
			cfg := &config.Config{
				DBHost:     "localhost",
				DBUser:     "postgres",
				DBPassword: config.Secret(pw.value),
				DBName:     "tty_cards",
				DBPort:     5432,
				DBSSLMode:  "disable",
			}

			parsed, err := url.Parse(cfg.DSN())
			require.NoError(t, err)

			assert.Equal(t, "localhost:5432", parsed.Host)
			assert.Equal(t, "/tty_cards", parsed.Path)
			assert.Equal(t, "postgres", parsed.User.Username())
			password, _ := parsed.User.Password()
			assert.Equal(t, pw.value, password, "the driver must read back the configured password")
			assert.Equal(t, "disable", parsed.Query().Get("sslmode"))
			assert.Equal(t, "UTC", parsed.Query().Get("TimeZone"))
		})
	}
}

func TestLoad_BlankEnvFallsBackToDefault(t *testing.T) {
	blanked := []string{
		"SERVER_HOST", "SSH_KEY_PATH", "DB_HOST", "DB_USER", "DB_NAME",
		"DB_SSLMODE", "OTEL_EXPORTER_OTLP_ENDPOINT", "SERVICE_VERSION",
	}
	t.Setenv("ENV", "development")
	for _, key := range blanked {
		t.Setenv(key, "")
	}

	cfg, err := config.Load()
	require.NoError(t, err)

	assert.Equal(t, "0.0.0.0", cfg.ServerHost)
	assert.Equal(t, ".tty-cards/host_key", cfg.SSHKeyPath)
	assert.Equal(t, "localhost", cfg.DBHost)
	assert.Equal(t, "postgres", cfg.DBUser)
	assert.Equal(t, "tty_cards", cfg.DBName)
	assert.Equal(t, "disable", cfg.DBSSLMode)
	assert.Equal(t, "http://localhost:4317", cfg.OTelEndpoint)
	assert.NotEmpty(t, cfg.ServiceVersion, "version always resolves to something")
}

func TestLoad_StatsAPIDefaults(t *testing.T) {
	t.Setenv("ENV", "development")
	t.Setenv("API_REQUESTS_PER_MINUTE", "")
	t.Setenv("API_ALLOW_ORIGIN", "")

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, 120, cfg.APIRequestsPerMinute)
	assert.Equal(t, "*", cfg.APIAllowOrigin)

	t.Setenv("API_REQUESTS_PER_MINUTE", "0")
	_, err = config.Load()
	require.ErrorContains(t, err, "API_REQUESTS_PER_MINUTE")
}

func TestLoad_TrustProxyDefaultsToOff(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{name: "unset", value: "", want: false},
		{name: "explicitly false", value: "false", want: false},
		{name: "zero", value: "0", want: false},
		{name: "opted in", value: "true", want: true},
		{name: "opted in with a one", value: "1", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ENV", "development")
			t.Setenv("API_TRUST_PROXY", tt.value)

			cfg, err := config.Load()
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.APITrustProxy)
		})
	}
}

func TestLoad_BoolEnvTypoFailsTheBoot(t *testing.T) {
	for _, key := range []string{"API_TRUST_PROXY", "PROXY_PROTOCOL"} {
		for _, value := range []string{"yes", "off", "ture"} {
			t.Run(key+"="+value, func(t *testing.T) {
				t.Setenv("ENV", "development")
				t.Setenv(key, value)

				_, err := config.Load()
				require.ErrorContains(t, err, "invalid "+key)
			})
		}
	}
}

func TestLoad_BoolEnvs(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("DB_PASSWORD", "secret")
	t.Setenv("PROXY_PROTOCOL", "0")

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.False(t, cfg.ProxyProtocol)
}

func TestLoad_OTelEndpointIsAURL(t *testing.T) {
	for _, tc := range []struct {
		env, want string
	}{
		{env: "development", want: "http://localhost:4317"},
		{env: "staging", want: "http://localhost:4317"},
		{env: "production", want: "https://localhost:4317"},
	} {
		t.Run("default in "+tc.env, func(t *testing.T) {
			t.Setenv("ENV", tc.env)
			t.Setenv("DB_PASSWORD", "secret")
			t.Setenv("DB_SSLMODE", "require")
			t.Setenv("PROXY_PROTOCOL", "false")
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")

			cfg, err := config.Load()
			require.NoError(t, err)
			assert.Equal(t, tc.want, cfg.OTelEndpoint)
		})
	}
	for _, endpoint := range []string{"http://alloy:4317", "https://otel.example.com:4317"} {
		t.Run("accepts "+endpoint, func(t *testing.T) {
			t.Setenv("ENV", "development")
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", endpoint)

			cfg, err := config.Load()
			require.NoError(t, err)
			assert.Equal(t, endpoint, cfg.OTelEndpoint)
		})
	}
	for _, endpoint := range []string{"alloy:4317", "localhost:4317", "%%%", "grpc://alloy:4317", "http://"} {
		t.Run("refuses "+endpoint, func(t *testing.T) {
			t.Setenv("ENV", "development")
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", endpoint)

			_, err := config.Load()
			require.ErrorContains(t, err, "invalid OTEL_EXPORTER_OTLP_ENDPOINT")
		})
	}
}

func TestLoad_ReportsEveryInvalidVariable(t *testing.T) {
	t.Setenv("ENV", "development")
	t.Setenv("SERVER_PORT", "x")
	t.Setenv("REGISTRATION_WINDOW", "an hour")
	t.Setenv("LOG_LEVEL", "loud")

	_, err := config.Load()
	require.Error(t, err)
	for _, key := range []string{"SERVER_PORT", "REGISTRATION_WINDOW", "LOG_LEVEL"} {
		assert.ErrorContains(t, err, "invalid "+key)
	}
}

func TestLoad_ReportsUnparsableAndOutOfRangeVariablesTogether(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("DB_PASSWORD", "")
	t.Setenv("DB_SSLMODE", "disable")
	t.Setenv("SERVER_PORT", "x")
	t.Setenv("API_PORT", "99999")
	t.Setenv("MAX_CONNECTIONS", "0")
	t.Setenv("PROXY_TRUSTED_CIDRS", "10.0.0.0/33,::/0,nonsense")

	_, err := config.Load()
	require.Error(t, err)
	for _, want := range []string{
		"DB_PASSWORD is required",
		"DB_SSLMODE=disable",
		"invalid SERVER_PORT",
		"API_PORT must be between 1 and 65535",
		"MAX_CONNECTIONS must be at least 1",
		"10.0.0.0/33",
		"PROXY_TRUSTED_CIDRS must not contain ::/0",
		"nonsense",
	} {
		require.ErrorContains(t, err, want)
	}
	assert.NotContains(t, err.Error(), "SERVER_PORT must be between", "one mistake is reported once")
	assert.NotContains(t, err.Error(), "PROXY_TRUSTED_CIDRS is required", "a malformed list is not a missing one")
}

func TestLoad_PortsAreInRange(t *testing.T) {
	for _, key := range []string{"SERVER_PORT", "API_PORT", "DB_PORT"} {
		for value, valid := range map[string]bool{"-5": false, "0": false, "1": true, "65535": true, "65536": false} {
			t.Run(key+"="+value, func(t *testing.T) {
				t.Setenv("ENV", "development")
				t.Setenv(key, value)

				_, err := config.Load()
				if valid {
					require.NoError(t, err)
					return
				}
				require.ErrorContains(t, err, key+" must be between 1 and 65535")
			})
		}
	}
}

func TestLoad_ExplicitSSLModeIsHonored(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("DB_PASSWORD", "secret")
	t.Setenv("DB_SSLMODE", "verify-full")
	t.Setenv("PROXY_PROTOCOL", "false")

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "verify-full", cfg.DBSSLMode)
}

func TestResolveEnv_DotEnvLoadedOutsideProductionOnly(t *testing.T) {
	tests := []struct {
		name       string
		env        string
		wantDBName string
	}{
		{name: "development reads .env", env: "development", wantDBName: "from_dotenv"},
		{name: "staging reads .env", env: "staging", wantDBName: "from_dotenv"},
		{name: "production ignores .env", env: "production", wantDBName: "tty_cards"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_NAME=from_dotenv\n"), 0o600))
			t.Chdir(dir)

			t.Setenv("ENV", tt.env)
			t.Setenv("DB_PASSWORD", "secret")
			t.Setenv("PROXY_PROTOCOL", "false")
			// godotenv never overrides a variable already present, so this one has to be absent.
			t.Setenv("DB_NAME", "")
			require.NoError(t, os.Unsetenv("DB_NAME"))

			cfg, err := config.Load()
			require.NoError(t, err)
			assert.Equal(t, tt.wantDBName, cfg.DBName)
			assert.Equal(t, tt.env, cfg.Env)
		})
	}
}

func TestResolveEnv_ENVInDotEnvFailsTheBoot(t *testing.T) {
	for _, process := range []string{"", "development", "staging"} {
		t.Run("process ENV="+process, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"), []byte("ENV=staging\n"), 0o600))
			t.Chdir(dir)
			t.Setenv("ENV", process)
			if process == "" {
				require.NoError(t, os.Unsetenv("ENV"))
			}

			_, err := config.Load()
			require.ErrorContains(t, err, "ENV in .env")
		})
	}
}

func TestResolveEnv_MalformedDotEnvFailsTheBoot(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_NAME=\"unterminated\nnot a pair\n"), 0o600))
	t.Chdir(dir)
	t.Setenv("ENV", "development")

	_, err := config.Load()
	require.ErrorContains(t, err, ".env")
}

func TestResolveEnv_DotEnvErrorNamesTheLineAndNoSecret(t *testing.T) {
	tests := []struct {
		name    string
		content string
		line    string
	}{
		{
			name:    "a bad name, whose tail the parser would quote",
			content: "DB_NAME=x\nDB-PORT=1\nDB_PASSWORD=hunter2-db\nGRAFANA_ADMIN_PASSWORD=hunter2-grafana\n",
			line:    "line 2",
		},
		{
			name:    "an unclosed quote around the secret itself",
			content: "# comment\n\nDB_PASSWORD=\"hunter2-db\n",
			line:    "line 3",
		},
		{
			name:    "a name without a value, after a quoted value of two lines",
			content: "MOTD=\"one\ntwo\"\nDB_PASSWORD hunter2-db\nDB_NAME=x\n",
			line:    "line 3",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"), []byte(tt.content), 0o600))
			t.Chdir(dir)
			t.Setenv("ENV", "development")

			_, err := config.Load()
			require.ErrorContains(t, err, "load .env: "+tt.line)
			assert.NotContains(t, err.Error(), "hunter2")
		})
	}
}

func TestResolveEnv_DotEnvValueWithoutANameFailsTheBoot(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"), []byte("=hunter2\n"), 0o600))
	t.Chdir(dir)
	t.Setenv("ENV", "development")

	_, err := config.Load()
	require.ErrorContains(t, err, "load .env: a value has no name")
	assert.NotContains(t, err.Error(), "hunter2")
}

func TestResolveEnv_UnreadableDotEnvFailsTheBoot(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".env"), 0o700))
	t.Chdir(dir)
	t.Setenv("ENV", "development")

	_, err := config.Load()
	require.ErrorContains(t, err, "load .env: ")
}

func TestResolveEnv_ProcessEnvironmentWinsOverDotEnv(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_NAME=from_dotenv\n"), 0o600))
	t.Chdir(dir)
	t.Setenv("ENV", "development")
	t.Setenv("DB_NAME", "from_process")

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "from_process", cfg.DBName)
}

func TestResolveEnv_UnknownIsAnError(t *testing.T) {
	for _, env := range []string{"wat", "prod", "Production"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("ENV", env)

			_, err := config.Load()
			require.Error(t, err)
			assert.Contains(t, err.Error(), "ENV")
		})
	}
}

func TestValidate_OnlyDevelopmentMayUsePlaintext(t *testing.T) {
	t.Parallel()
	base := func(env, mode, host string) *config.Config {
		return &config.Config{
			Env: env, DBPassword: "secret", DBHost: host, DBSSLMode: mode,
			ServerPort: 6969, APIPort: 6970, DBPort: 5432,
			RateLimitCount: 5, RateLimitWindow: time.Second, DBMaxOpenConns: 25,
			MaxConnections: 1, APIRequestsPerMinute: 1,
			RegistrationLimit: 1, RegistrationWindow: time.Hour,
			RegistrationLimitWide: 1, RegistrationGlobalLimit: 1,
		}
	}

	tests := []struct {
		env, mode, host string
		wantErr         bool
	}{
		{env: "production", mode: "require", host: "db.example.com"},
		{env: "production", mode: "verify-ca", host: "db.example.com"},
		{env: "production", mode: "verify-full", host: "db.example.com"},
		{env: "production", mode: "prefer", host: "db.example.com", wantErr: true},
		{env: "production", mode: "allow", host: "db.example.com", wantErr: true},
		{env: "production", mode: "disable", host: "db.example.com", wantErr: true},
		{env: "production", mode: "disable", host: "db", wantErr: true},
		{env: "production", mode: "disable", host: "localhost", wantErr: true},
		{env: "production", mode: "prefer", host: "127.0.0.1", wantErr: true},
		{env: "staging", mode: "require", host: "db"},
		{env: "staging", mode: "disable", host: "db", wantErr: true},
		{env: "development", mode: "disable", host: "db"},
		{env: "development", mode: "prefer", host: "db.example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.env+"/"+tt.mode+"@"+tt.host, func(t *testing.T) {
			t.Parallel()
			err := base(tt.env, tt.mode, tt.host).Validate()
			if !tt.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "DB_SSLMODE="+tt.mode)
			require.ErrorContains(t, err, "ENV="+tt.env)
			require.ErrorContains(t, err, "require, verify-ca or verify-full")
		})
	}
}

func TestLoad_RegistrationBudgetIsConfigurable(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		t.Setenv("ENV", "development")
		t.Setenv("REGISTRATION_LIMIT", "")
		t.Setenv("REGISTRATION_LIMIT_WIDE", "")
		t.Setenv("REGISTRATION_GLOBAL_LIMIT", "")
		t.Setenv("REGISTRATION_WINDOW", "")

		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Equal(t, 5, cfg.RegistrationLimit)
		assert.Equal(t, 20, cfg.RegistrationLimitWide)
		assert.Equal(t, 600, cfg.RegistrationGlobalLimit)
		assert.Equal(t, time.Hour, cfg.RegistrationWindow)
	})
	t.Run("override", func(t *testing.T) {
		t.Setenv("ENV", "development")
		t.Setenv("REGISTRATION_LIMIT", "10000")
		t.Setenv("REGISTRATION_LIMIT_WIDE", "20000")
		t.Setenv("REGISTRATION_GLOBAL_LIMIT", "30000")
		t.Setenv("REGISTRATION_WINDOW", "1m")

		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Equal(t, 10000, cfg.RegistrationLimit)
		assert.Equal(t, 20000, cfg.RegistrationLimitWide)
		assert.Equal(t, 30000, cfg.RegistrationGlobalLimit)
		assert.Equal(t, time.Minute, cfg.RegistrationWindow)
	})
	t.Run("an unparsable window fails the boot", func(t *testing.T) {
		t.Setenv("ENV", "development")
		t.Setenv("REGISTRATION_WINDOW", "an hour")

		_, err := config.Load()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "REGISTRATION_WINDOW")
	})
}

func TestLoad_RateLimitWindowIsADuration(t *testing.T) {
	t.Run("a duration", func(t *testing.T) {
		t.Setenv("ENV", "development")
		t.Setenv("RATE_LIMIT_WINDOW", "250ms")

		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Equal(t, 250*time.Millisecond, cfg.RateLimitWindow)
	})
	t.Run("a bare number is not a duration", func(t *testing.T) {
		t.Setenv("ENV", "development")
		t.Setenv("RATE_LIMIT_WINDOW", "1000")

		_, err := config.Load()
		require.ErrorContains(t, err, "RATE_LIMIT_WINDOW")
	})
}

func TestLoad_ProxyTrustedCIDRs(t *testing.T) {
	t.Run("unset trusts every peer, as before", func(t *testing.T) {
		t.Setenv("ENV", "development")
		t.Setenv("PROXY_TRUSTED_CIDRS", "")

		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Empty(t, cfg.ProxyTrustedCIDRs)
	})
	t.Run("a list is parsed", func(t *testing.T) {
		t.Setenv("ENV", "development")
		t.Setenv("PROXY_TRUSTED_CIDRS", "172.30.0.0/24, fd00:30::/64")

		cfg, err := config.Load()
		require.NoError(t, err)
		require.Len(t, cfg.ProxyTrustedCIDRs, 2)
		assert.Equal(t, "172.30.0.0/24", cfg.ProxyTrustedCIDRs[0].String())
		assert.Equal(t, "fd00:30::/64", cfg.ProxyTrustedCIDRs[1].String())
	})
	t.Run("an IPv4-mapped prefix fails the boot", func(t *testing.T) {
		for _, value := range []string{"::ffff:0.0.0.0/96", "::ffff:172.29.69.0/120"} {
			t.Setenv("ENV", "development")
			t.Setenv("PROXY_TRUSTED_CIDRS", value)

			_, err := config.Load()
			require.ErrorContains(t, err, "PROXY_TRUSTED_CIDRS", value)
		}
	})
	t.Run("the list compose sets", func(t *testing.T) {
		t.Setenv("ENV", "development")
		t.Setenv("PROXY_TRUSTED_CIDRS", "172.29.69.0/24,fd6b:1e37:9a52:6969::/64")

		cfg, err := config.Load()
		require.NoError(t, err)
		require.Len(t, cfg.ProxyTrustedCIDRs, 2)
		assert.Equal(t, "172.29.69.0/24", cfg.ProxyTrustedCIDRs[0].String())
		assert.Equal(t, "fd6b:1e37:9a52:6969::/64", cfg.ProxyTrustedCIDRs[1].String())
	})
	t.Run("a typo fails the boot rather than trusting nobody or everybody", func(t *testing.T) {
		t.Setenv("ENV", "development")
		t.Setenv("PROXY_TRUSTED_CIDRS", "172.30.0.0/33")

		_, err := config.Load()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "PROXY_TRUSTED_CIDRS")
	})
}

func TestLoad_ProxyTrustRequiresACIDROutsideDevelopment(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("DB_PASSWORD", "secret")
	t.Setenv("DB_SSLMODE", "require")
	t.Setenv("PROXY_PROTOCOL", "true")

	_, err := config.Load()
	require.ErrorContains(t, err, "PROXY_TRUSTED_CIDRS")
}

func TestLoad_APITrustProxyRequiresACIDROutsideDevelopment(t *testing.T) {
	t.Setenv("ENV", "staging")
	t.Setenv("DB_PASSWORD", "secret")
	t.Setenv("DB_SSLMODE", "require")
	t.Setenv("PROXY_PROTOCOL", "false")
	t.Setenv("API_TRUST_PROXY", "true")

	_, err := config.Load()
	require.ErrorContains(t, err, "PROXY_TRUSTED_CIDRS")
}

func TestLoad_ProxyTrustRejectsTheWholeNet(t *testing.T) {
	for _, cidr := range []string{"0.0.0.0/0", "::/0"} {
		t.Run(cidr, func(t *testing.T) {
			t.Setenv("ENV", "development")
			t.Setenv("PROXY_TRUSTED_CIDRS", cidr)

			_, err := config.Load()
			require.ErrorContains(t, err, "PROXY_TRUSTED_CIDRS")
			require.ErrorContains(t, err, cidr)
		})
	}
}

func TestValidate_LowestAllowedValuesAreValid(t *testing.T) {
	t.Parallel()

	base := func() *config.Config {
		return &config.Config{
			Env:                     "development",
			ServerPort:              1,
			APIPort:                 1,
			DBPort:                  1,
			RateLimitCount:          1,
			RateLimitWindow:         time.Millisecond,
			DBMaxOpenConns:          1,
			MaxConnections:          1,
			APIRequestsPerMinute:    1,
			RegistrationLimit:       1,
			RegistrationWindow:      time.Second,
			RegistrationLimitWide:   1,
			RegistrationGlobalLimit: 1,
		}
	}

	require.NoError(t, base().Validate(), "the documented minimum of each limit is valid")

	tests := []struct {
		name    string
		breakIt func(*config.Config)
		want    string
	}{
		{name: "no connections allowed", breakIt: func(c *config.Config) { c.RateLimitCount = 0 }, want: "RATE_LIMIT_CONNECTIONS"},
		{name: "sub-millisecond window", breakIt: func(c *config.Config) { c.RateLimitWindow = time.Microsecond }, want: "RATE_LIMIT_WINDOW"},
		{name: "no db connections", breakIt: func(c *config.Config) { c.DBMaxOpenConns = 0 }, want: "DB_MAX_OPEN_CONNS"},
		{
			name:    "no api requests allowed",
			breakIt: func(c *config.Config) { c.APIRequestsPerMinute = 0 },
			want:    "API_REQUESTS_PER_MINUTE",
		},
		{name: "no connections at all", breakIt: func(c *config.Config) { c.MaxConnections = 0 }, want: "MAX_CONNECTIONS"},
		{name: "negative connections", breakIt: func(c *config.Config) { c.MaxConnections = -1 }, want: "MAX_CONNECTIONS"},
		{name: "no registrations", breakIt: func(c *config.Config) { c.RegistrationLimit = 0 }, want: "REGISTRATION_LIMIT"},
		{
			name:    "no registrations per /48",
			breakIt: func(c *config.Config) { c.RegistrationLimitWide = 0 },
			want:    "REGISTRATION_LIMIT_WIDE",
		},
		{
			name:    "no registrations at all",
			breakIt: func(c *config.Config) { c.RegistrationGlobalLimit = 0 },
			want:    "REGISTRATION_GLOBAL_LIMIT",
		},
		{
			name:    "sub-second registration window",
			breakIt: func(c *config.Config) { c.RegistrationWindow = time.Millisecond },
			want:    "REGISTRATION_WINDOW",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := base()
			tt.breakIt(cfg)

			err := cfg.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestConfig_PasswordNeverRenders(t *testing.T) {
	t.Parallel()
	const password = "super-secret-value"
	cfg := &config.Config{DBHost: "db", DBUser: "postgres", DBName: "n", DBPort: 5432, DBPassword: password}

	logWith := func(newHandler func(io.Writer) slog.Handler) string {
		var buf bytes.Buffer
		slog.New(newHandler(&buf)).Info("config", "config", cfg, "password", cfg.DBPassword)
		return buf.String()
	}
	marshalled, err := json.Marshal(cfg)
	require.NoError(t, err)

	rendered := map[string]string{
		"%v":           fmt.Sprintf("%v", cfg),
		"%+v":          fmt.Sprintf("%+v", cfg),
		"%#v":          fmt.Sprintf("%#v", cfg),
		"Sprint":       fmt.Sprint(cfg.DBPassword),
		"%q":           fmt.Sprintf("%q", cfg.DBPassword),
		"%x":           fmt.Sprintf("%x", cfg.DBPassword),
		"%d":           fmt.Sprintf("%d", cfg.DBPassword),
		"%t":           fmt.Sprintf("%t", cfg.DBPassword),
		"%s":           fmt.Sprintf("%s", cfg.DBPassword),
		"%10s":         fmt.Sprintf("%10s", cfg.DBPassword),
		"slog text":    logWith(func(w io.Writer) slog.Handler { return slog.NewTextHandler(w, nil) }),
		"slog json":    logWith(func(w io.Writer) slog.Handler { return slog.NewJSONHandler(w, nil) }),
		"json.Marshal": string(marshalled),
	}
	for format, out := range rendered {
		assert.NotContainsf(t, out, password, "%s printed the password", format)
		assert.NotContainsf(t, out, hex.EncodeToString([]byte(password)), "%s printed the password in hex", format)
	}
	assert.Contains(t, rendered["%+v"], "[REDACTED]", "a set password still shows it is set")
	assert.Contains(t, rendered["%+v"], "postgres", "everything else still needs to be readable")
	assert.Contains(t, rendered["slog json"], `"DBPassword":"[REDACTED]"`)
	assert.Contains(t, cfg.DSN(), ":"+password+"@", "the driver still gets the password")
}

func TestSecret_EmptyRendersEmpty(t *testing.T) {
	t.Parallel()
	assert.Empty(t, fmt.Sprint(config.Secret("")))
	assert.Equal(t, "hunter2", config.Secret("hunter2").Reveal())
}

func TestLoad_LogLevel(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    slog.Level
		wantErr bool
	}{
		{name: "unset defaults to info", want: slog.LevelInfo},
		{name: "lowercase name", value: "debug", want: slog.LevelDebug},
		{name: "uppercase name", value: "ERROR", want: slog.LevelError},
		{name: "offset form", value: "WARN+1", want: slog.LevelWarn + 1},
		{name: "a typo fails the boot", value: "verbose", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.value != "" {
				t.Setenv("LOG_LEVEL", tt.value)
			}
			cfg, err := config.Load()
			if tt.wantErr {
				require.ErrorContains(t, err, "invalid LOG_LEVEL")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.LogLevel)
		})
	}
}

func TestConfig_EnvPredicates(t *testing.T) {
	t.Parallel()
	for env, want := range map[string][2]bool{
		"development": {true, false},
		"staging":     {false, false},
		"production":  {false, true},
	} {
		c := &config.Config{Env: env}
		assert.Equal(t, want[0], c.IsDevelopment(), env)
		assert.Equal(t, want[1], c.IsProduction(), env)
	}
}

func TestLogEnvironment_WarnsUnlessProduction(t *testing.T) {
	for env, wantLevel := range map[string]string{
		"":            "WARN",
		"development": "WARN",
		"staging":     "WARN",
		"production":  "INFO",
	} {
		t.Run("ENV="+env, func(t *testing.T) {
			t.Setenv("ENV", env)
			t.Setenv("DB_PASSWORD", "secret")
			t.Setenv("DB_SSLMODE", "")
			t.Setenv("PROXY_PROTOCOL", "false")
			cfg, err := config.Load()
			require.NoError(t, err)

			var logged bytes.Buffer
			original := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, nil)))
			t.Cleanup(func() { slog.SetDefault(original) })
			cfg.LogEnvironment(t.Context())

			var record map[string]any
			require.NoError(t, json.Unmarshal(logged.Bytes(), &record))
			assert.Equal(t, wantLevel, record["level"])
			assert.Equal(t, cmp.Or(env, "development"), record["environment"])
		})
	}
}

func TestLoad_ExamplePasswordIsRefusedOutsideDevelopment(t *testing.T) {
	for env, wantErr := range map[string]bool{"development": false, "staging": true, "production": true} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("ENV", env)
			t.Setenv("DB_PASSWORD", "your_local_database_password")
			t.Setenv("DB_SSLMODE", "")
			t.Setenv("PROXY_PROTOCOL", "false")

			_, err := config.Load()
			if !wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "DB_PASSWORD is the .env.example placeholder")
			require.ErrorContains(t, err, "set a real password")
		})
	}
}

func TestValidate_NamesEveryBadLimitAtOnce(t *testing.T) {
	t.Parallel()

	err := (&config.Config{Env: "development"}).Validate()

	require.ErrorContains(t, err, "RATE_LIMIT_CONNECTIONS")
	require.ErrorContains(t, err, "MAX_CONNECTIONS")
	assert.ErrorContains(t, err, "REGISTRATION_WINDOW")
}
