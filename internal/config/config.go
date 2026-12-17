// Package config loads and validates the gateway configuration from the
// environment. Invalid configuration fails at startup, never at first use.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

// Secret holds a value that must never reach logs or error messages.
// Its String, GoString and LogValue methods all redact it.
type Secret string

const redacted = "[REDACTED]"

func (Secret) String() string                 { return redacted }
func (Secret) GoString() string               { return redacted }
func (Secret) LogValue() slog.Value           { return slog.StringValue(redacted) }
func (s Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Reveal returns the raw value. Call it only where the value is consumed.
func (s Secret) Reveal() string { return string(s) }

// Config is the validated gateway configuration.
type Config struct {
	// HTTPAddr is the listen address. It must be a loopback address unless
	// AllowNonLoopback is set, so a default install is never exposed.
	HTTPAddr         string
	AllowNonLoopback bool

	DatabaseURL Secret
	// DatabasePassword, when set, overrides any password in DatabaseURL.
	// It is read from OCG_DATABASE_PASSWORD_FILE so the password can stay
	// out of the process environment (Docker and Compose secrets).
	DatabasePassword Secret
	MigrateOnStart   bool

	// LomadeeAPIKey enables the Lomadee search provider when set. It is
	// read from OCG_LOMADEE_API_KEY_FILE only, never from a plain variable.
	LomadeeAPIKey Secret

	// Country (ISO 3166-1 alpha-2) and Locale (BCP 47) scope searches.
	// Brazil is the only supported market for now.
	Country string
	Locale  string

	LogLevel        slog.Level
	ShutdownTimeout time.Duration

	// InferenceMode is "mock" only in this milestone; live inference arrives
	// with V1C-141 behind a budget guard.
	InferenceMode string
	// PaymentsEnabled must stay false: payments are out of the MVP.
	PaymentsEnabled bool
}

// Load reads the configuration through getenv (os.Getenv in production) and
// validates it. All problems are reported together.
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	boolean := func(key string, def bool) bool {
		raw := get(key, strconv.FormatBool(def))
		v, err := strconv.ParseBool(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not a boolean", key, raw))
		}
		return v
	}

	cfg := Config{
		HTTPAddr:         get("OCG_HTTP_ADDR", "127.0.0.1:8080"),
		AllowNonLoopback: boolean("OCG_ALLOW_NON_LOOPBACK", false),
		DatabaseURL:      Secret(getenv("OCG_DATABASE_URL")),
		MigrateOnStart:   boolean("OCG_MIGRATE_ON_START", true),
		InferenceMode:    get("OCG_INFERENCE_MODE", "mock"),
		Country:          get("OCG_COUNTRY", "BR"),
		Locale:           get("OCG_LOCALE", "pt-BR"),
		PaymentsEnabled:  boolean("OCG_PAYMENTS_ENABLED", false),
	}

	if path := get("OCG_DATABASE_PASSWORD_FILE", ""); path != "" {
		pw, err := readSecretFile(path)
		if err != nil {
			errs = append(errs, fmt.Errorf("OCG_DATABASE_PASSWORD_FILE: %w", err))
		}
		cfg.DatabasePassword = pw
	}

	if path := get("OCG_LOMADEE_API_KEY_FILE", ""); path != "" {
		key, err := readSecretFile(path)
		if err != nil {
			errs = append(errs, fmt.Errorf("OCG_LOMADEE_API_KEY_FILE: %w", err))
		}
		cfg.LomadeeAPIKey = key
	}

	if err := cfg.LogLevel.UnmarshalText([]byte(get("OCG_LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("OCG_LOG_LEVEL: %w", err))
	}

	rawTimeout := get("OCG_SHUTDOWN_TIMEOUT", "15s")
	timeout, err := time.ParseDuration(rawTimeout)
	switch {
	case err != nil:
		errs = append(errs, fmt.Errorf("OCG_SHUTDOWN_TIMEOUT: %q is not a duration", rawTimeout))
	case timeout <= 0 || timeout > 5*time.Minute:
		errs = append(errs, fmt.Errorf("OCG_SHUTDOWN_TIMEOUT: %s is outside (0, 5m]", timeout))
	}
	cfg.ShutdownTimeout = timeout

	errs = append(errs, cfg.validate()...)
	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return cfg, nil
}

// readSecretFile returns the file's content without its trailing newline.
// Errors name the path but never the content.
func readSecretFile(path string) (Secret, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the operator chooses this path.
	if err != nil {
		return "", fmt.Errorf("cannot read %s", path)
	}
	v := strings.TrimRight(string(b), "\r\n")
	if v == "" {
		return "", fmt.Errorf("%s is empty", path)
	}
	return Secret(v), nil
}

func (c Config) validate() []error {
	var errs []error

	if err := checkListenAddr(c.HTTPAddr, c.AllowNonLoopback); err != nil {
		errs = append(errs, fmt.Errorf("OCG_HTTP_ADDR: %w", err))
	}

	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("OCG_DATABASE_URL: required"))
	} else if u := c.DatabaseURL.Reveal(); !strings.HasPrefix(u, "postgres://") && !strings.HasPrefix(u, "postgresql://") {
		// The value is a secret: report the problem, never the value.
		errs = append(errs, errors.New("OCG_DATABASE_URL: must be a postgres:// or postgresql:// URL"))
	}

	if c.Country != "BR" {
		errs = append(errs, fmt.Errorf("OCG_COUNTRY: %q is not supported yet; only \"BR\"", c.Country))
	}
	if c.Locale != "pt-BR" && c.Locale != "en-US" {
		errs = append(errs, fmt.Errorf("OCG_LOCALE: %q is not supported; use \"pt-BR\" or \"en-US\"", c.Locale))
	}

	if c.InferenceMode != "mock" {
		errs = append(errs, fmt.Errorf("OCG_INFERENCE_MODE: %q is not supported yet; only \"mock\"", c.InferenceMode))
	}
	if c.PaymentsEnabled {
		errs = append(errs, errors.New("OCG_PAYMENTS_ENABLED: payments are outside the MVP and cannot be enabled"))
	}
	return errs
}

// checkListenAddr accepts host:port where host is a loopback IP or
// "localhost", unless allowNonLoopback is set.
func checkListenAddr(addr string, allowNonLoopback bool) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%q is not host:port", addr)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("%q has an invalid port", addr)
	}
	if allowNonLoopback {
		return nil
	}
	if host == "localhost" {
		return nil
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.IsLoopback() {
		return fmt.Errorf("%q is not a loopback address; set OCG_ALLOW_NON_LOOPBACK=true to expose the gateway deliberately", addr)
	}
	return nil
}
