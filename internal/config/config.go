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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/stores"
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

	// EgressAllowedDomains enables verify_offer for these registrable
	// domains (subdomains included). Empty disables page reads entirely.
	EgressAllowedDomains []string

	// DiscoveryStores are hosts whose sitemap is read to find products.
	// Each must be covered by EgressAllowedDomains. Their page lists are
	// kept in DiscoveryDir. OCG_STORES names some of the catalog, and adds
	// them here, or to AgentStores, and to EgressAllowedDomains.
	DiscoveryStores []string
	DiscoveryDir    string
	// AgentStores are hosts whose platform answers searches of agents, by the
	// name of the platform.
	AgentStores map[stores.Search][]string
	// AgentLists are those of AgentStores whose sitemap may be read as well, to
	// know if they are worth a request.
	AgentLists []string

	// MelhorEnvioToken enables quote_shipping. The API requires a
	// User-Agent naming the application and a contact e-mail.
	MelhorEnvioToken     Secret
	MelhorEnvioUserAgent string
	MelhorEnvioSandbox   bool

	// APIToken, when set, is required as a Bearer token on /v1 and /mcp.
	APIToken Secret
	// AllowedHosts are names, besides localhost and IP addresses, that the
	// API answers to without a token (protection against DNS rebinding).
	AllowedHosts []string

	// Country (ISO 3166-1 alpha-2) and Locale (BCP 47) scope searches.
	// Brazil is the only supported market for now.
	Country string
	Locale  string

	LogLevel        slog.Level
	ShutdownTimeout time.Duration

	// Monitoring (V1C-144). WatchInterval is the base interval between
	// checks of a watch; MaxWatches bounds active watches; observations
	// older than ObservationRetention are deleted, except each offer's
	// latest.
	WatchInterval        time.Duration
	MaxWatches           int
	ObservationRetention time.Duration

	// InferenceMode is "mock" only: models are an experiment of the benchmark
	// (ADR 0020).
	InferenceMode string
	// PaymentsEnabled must stay false: payments are out of the MVP.
	PaymentsEnabled bool
}

// Load reads the configuration through getenv (os.Getenv in production) and
// validates it. All problems are reported together.
func Load(getenv func(string) string) (Config, error) { return load(getenv, true) }

// LoadTools loads the configuration for the stdio MCP server, which does
// not use the database.
func LoadTools(getenv func(string) string) (Config, error) { return load(getenv, false) }

func load(getenv func(string) string, needDB bool) (Config, error) {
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

	cfg.MelhorEnvioUserAgent = get("OCG_MELHORENVIO_USER_AGENT", "")
	cfg.MelhorEnvioSandbox = boolean("OCG_MELHORENVIO_SANDBOX", true)
	for key, dst := range map[string]*Secret{
		"OCG_MELHORENVIO_TOKEN_FILE": &cfg.MelhorEnvioToken,
		"OCG_API_TOKEN_FILE":         &cfg.APIToken,
	} {
		if path := get(key, ""); path != "" {
			v, err := readSecretFile(path)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", key, err))
			}
			*dst = v
		}
	}
	for _, d := range strings.Split(get("OCG_EGRESS_ALLOWED_DOMAINS", ""), ",") {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
			cfg.EgressAllowedDomains = append(cfg.EgressAllowedDomains, d)
		}
	}

	for _, h := range strings.Split(get("OCG_DISCOVERY_STORES", ""), ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" && !slices.Contains(cfg.DiscoveryStores, h) {
			cfg.DiscoveryStores = append(cfg.DiscoveryStores, h)
		}
	}
	cfg.DiscoveryDir = get("OCG_DISCOVERY_DIR", "")

	var named []string
	for _, id := range strings.Split(get("OCG_STORES", ""), ",") {
		if id = strings.ToLower(strings.TrimSpace(id)); id != "" {
			named = append(named, id)
		}
	}
	known, err := stores.Find(named)
	if err != nil {
		errs = append(errs, fmt.Errorf("OCG_STORES: %w", err))
	}
	for _, s := range known {
		if !slices.Contains(cfg.EgressAllowedDomains, s.Domain()) {
			cfg.EgressAllowedDomains = append(cfg.EgressAllowedDomains, s.Domain())
		}
		if slices.Contains(cfg.DiscoveryStores, s.Host) {
			continue // the operator chose the sitemap
		}
		switch {
		case s.Search == "":
			cfg.DiscoveryStores = append(cfg.DiscoveryStores, s.Host)
		case !slices.Contains(cfg.AgentStores[s.Search], s.Host):
			if cfg.AgentStores == nil {
				cfg.AgentStores = map[stores.Search][]string{}
			}
			cfg.AgentStores[s.Search] = append(cfg.AgentStores[s.Search], s.Host)
			if s.ListToo {
				cfg.AgentLists = append(cfg.AgentLists, s.Host)
			}
		}
	}

	for _, h := range strings.Split(get("OCG_ALLOWED_HOSTS", ""), ",") {
		if h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), "."); h != "" {
			cfg.AllowedHosts = append(cfg.AllowedHosts, h)
		}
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

	duration := func(key, def string, lo, hi time.Duration) time.Duration {
		raw := get(key, def)
		d, err := time.ParseDuration(raw)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: %q is not a duration", key, raw))
		case d < lo || d > hi:
			errs = append(errs, fmt.Errorf("%s: %s is outside [%s, %s]", key, d, lo, hi))
		}
		return d
	}
	cfg.WatchInterval = duration("OCG_WATCH_INTERVAL", "6h", 15*time.Minute, 7*24*time.Hour)
	cfg.ObservationRetention = duration("OCG_OBSERVATION_RETENTION", "4320h", 24*time.Hour, 10*365*24*time.Hour)
	rawMax := get("OCG_MAX_WATCHES", "100")
	if n, err := strconv.Atoi(rawMax); err != nil || n < 1 || n > 10000 {
		errs = append(errs, fmt.Errorf("OCG_MAX_WATCHES: %q is not 1 to 10000", rawMax))
	} else {
		cfg.MaxWatches = n
	}

	errs = append(errs, cfg.validate(needDB)...)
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

// maxDiscoveryStores bounds how many stores one search may ask.
const maxDiscoveryStores = 30

var domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func (c Config) validate(needDB bool) []error {
	var errs []error

	if err := checkListenAddr(c.HTTPAddr, c.AllowNonLoopback); err != nil {
		errs = append(errs, fmt.Errorf("OCG_HTTP_ADDR: %w", err))
	}

	for _, d := range c.EgressAllowedDomains {
		if !domainRe.MatchString(d) {
			errs = append(errs, fmt.Errorf("OCG_EGRESS_ALLOWED_DOMAINS: %q is not a public domain name", d))
		}
	}
	for _, h := range c.DiscoveryStores {
		if !domainRe.MatchString(h) || !slices.ContainsFunc(c.EgressAllowedDomains, func(d string) bool { return h == d || strings.HasSuffix(h, "."+d) }) {
			errs = append(errs, fmt.Errorf("OCG_DISCOVERY_STORES: %q must be a host name covered by OCG_EGRESS_ALLOWED_DOMAINS", h))
		}
	}
	if len(c.DiscoveryStores) > maxDiscoveryStores {
		errs = append(errs, fmt.Errorf("OCG_DISCOVERY_STORES: at most %d stores", maxDiscoveryStores))
	}
	if len(c.DiscoveryStores) > 0 && c.DiscoveryDir == "" {
		errs = append(errs, errors.New("OCG_DISCOVERY_DIR: required with OCG_DISCOVERY_STORES"))
	}
	for _, h := range c.AllowedHosts {
		if strings.ContainsAny(h, "/:*@ ") {
			errs = append(errs, fmt.Errorf("OCG_ALLOWED_HOSTS: %q must be a host name without scheme, port or wildcard", h))
		}
	}
	if c.MelhorEnvioToken != "" && !strings.Contains(c.MelhorEnvioUserAgent, "@") {
		errs = append(errs, errors.New("OCG_MELHORENVIO_USER_AGENT: required with a token; Melhor Envio asks for an application name and contact e-mail"))
	}
	if c.APIToken != "" && len(c.APIToken.Reveal()) < 32 {
		errs = append(errs, errors.New("OCG_API_TOKEN_FILE: token must have at least 32 characters (e.g. openssl rand -hex 32)"))
	}

	// The stdio MCP server never connects to the database.
	if needDB && c.DatabaseURL == "" {
		errs = append(errs, errors.New("OCG_DATABASE_URL: required"))
	} else if u := c.DatabaseURL.Reveal(); needDB && !strings.HasPrefix(u, "postgres://") && !strings.HasPrefix(u, "postgresql://") {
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
