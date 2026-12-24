package config

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type envReader struct {
	err error
}

func (r *envReader) fail(key string, err error) {
	r.err = errors.Join(r.err, fmt.Errorf("invalid %s: %w", key, err))
}

func readParsed[T any](r *envReader, key string, fallback T, parse func(string) (T, error)) T {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := parse(raw)
	if err != nil {
		r.fail(key, err)
		return fallback
	}
	return value
}

func (r *envReader) int(key string, fallback int) int {
	return readParsed(r, key, fallback, strconv.Atoi)
}

func (r *envReader) duration(key string, fallback time.Duration) time.Duration {
	return readParsed(r, key, fallback, time.ParseDuration)
}

func (r *envReader) bool(key string, fallback bool) bool {
	return readParsed(r, key, fallback, strconv.ParseBool)
}

func (r *envReader) logLevel(key string) slog.Level {
	level := slog.LevelInfo
	if raw := os.Getenv(key); raw != "" {
		if err := level.UnmarshalText([]byte(raw)); err != nil {
			r.fail(key, err)
		}
	}
	return level
}

func (r *envReader) endpointURL(key, fallback string) string {
	raw := getEnv(key, fallback)
	endpoint, err := url.Parse(raw)
	if err == nil && !isHTTPEndpoint(endpoint) {
		err = errors.New("want an http:// or https:// URL such as http://alloy:4317")
	}
	if err != nil {
		r.fail(key, err)
	}
	return raw
}

func isHTTPEndpoint(endpoint *url.URL) bool {
	return (endpoint.Scheme == "http" || endpoint.Scheme == "https") && endpoint.Host != ""
}

func (r *envReader) prefixes(key string) []netip.Prefix {
	var prefixes []netip.Prefix
	for field := range strings.SplitSeq(os.Getenv(key), ",") {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(field)
		// net.ParseCIDR (the PROXY listener) reads ::ffff:0.0.0.0/96 as 0.0.0.0/0 and netip (the stats API) does not.
		if err == nil && prefix.Addr().Is4In6() {
			err = fmt.Errorf("%s is IPv4-mapped; write the IPv4 network instead", field)
		}
		if err != nil {
			r.fail(key, err)
		}
		// A refused entry stays in the list, so Validate does not also call the variable missing.
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes
}

func resolveEnvironment() (string, error) {
	env := getEnv("ENV", envDevelopment)
	switch env {
	case envProduction:
	case envDevelopment, envStaging:
		if err := loadDotEnv(); err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("invalid ENV %q: want production, staging or development", env)
	}
	return env, nil
}

func loadDotEnv() error {
	content, err := os.ReadFile(".env")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load .env: %w", err)
	}
	// godotenv's own error is dropped: it quotes the rest of the file, secrets included.
	vars, err := godotenv.UnmarshalBytes(content)
	if err != nil {
		return fmt.Errorf("load .env: line %d is not KEY=value, or opens a quote that is never closed",
			firstUnparsableLine(string(content)))
	}
	if _, ok := vars["ENV"]; ok {
		return errors.New("ENV in .env is never read: remove it and set ENV in the process environment")
	}
	return setMissingEnv(vars)
}

func firstUnparsableLine(content string) int {
	parsed, lastGood, line := "", 0, 0
	for text := range strings.Lines(content) {
		line++
		parsed += text
		if _, err := godotenv.Unmarshal(parsed); err == nil {
			lastGood = line
		}
	}
	return lastGood + 1
}

func setMissingEnv(vars map[string]string) error {
	for key, value := range vars {
		if _, present := os.LookupEnv(key); present {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("load .env: a value has no name or holds a NUL byte: %w", err)
		}
	}
	return nil
}

func getEnv(key string, fallback string) string {
	return cmp.Or(os.Getenv(key), fallback)
}
