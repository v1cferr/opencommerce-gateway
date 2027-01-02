package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/stores"
)

const testDSN = "postgres://ocg:hunter2-secret@127.0.0.1:5432/opencommerce"

func env(kv map[string]string) func(string) string {
	return func(k string) string { return kv[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"OCG_DATABASE_URL": testDSN}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != "127.0.0.1:8080" {
		t.Errorf("HTTPAddr = %q, want loopback default", cfg.HTTPAddr)
	}
	if cfg.ShutdownTimeout != 15*time.Second {
		t.Errorf("ShutdownTimeout = %s", cfg.ShutdownTimeout)
	}
	if cfg.Country != "BR" || cfg.Locale != "pt-BR" {
		t.Errorf("region defaults = %s/%s", cfg.Country, cfg.Locale)
	}
	if cfg.LogLevel != slog.LevelInfo || !cfg.MigrateOnStart || cfg.PaymentsEnabled || cfg.InferenceMode != "mock" {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if cfg.DatabaseURL.Reveal() != testDSN {
		t.Error("DatabaseURL not loaded")
	}
}

func TestLoadRejects(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"missing database", map[string]string{}, "OCG_DATABASE_URL: required"},
		{"non-postgres database", map[string]string{"OCG_DATABASE_URL": "mysql://x"}, "postgres:// or postgresql://"},
		{"public bind", map[string]string{"OCG_HTTP_ADDR": "0.0.0.0:8080"}, "not a loopback address"},
		{"empty host bind", map[string]string{"OCG_HTTP_ADDR": ":8080"}, "not a loopback address"},
		{"hostname bind", map[string]string{"OCG_HTTP_ADDR": "example.com:8080"}, "not a loopback address"},
		{"bad port", map[string]string{"OCG_HTTP_ADDR": "127.0.0.1:99999"}, "invalid port"},
		{"no port", map[string]string{"OCG_HTTP_ADDR": "127.0.0.1"}, "not host:port"},
		{"payments", map[string]string{"OCG_PAYMENTS_ENABLED": "true"}, "payments are outside the MVP"},
		{"live inference", map[string]string{"OCG_INFERENCE_MODE": "anthropic"}, "only \"mock\""},
		{"bad bool", map[string]string{"OCG_MIGRATE_ON_START": "yes please"}, "not a boolean"},
		{"bad level", map[string]string{"OCG_LOG_LEVEL": "loud"}, "OCG_LOG_LEVEL"},
		{"other country", map[string]string{"OCG_COUNTRY": "AR"}, "only \"BR\""},
		{"bad locale", map[string]string{"OCG_LOCALE": "pt_BR"}, "OCG_LOCALE"},
		{"egress ip", map[string]string{"OCG_EGRESS_ALLOWED_DOMAINS": "loja.example,127.0.0.1"}, "127.0.0.1"},
		{"egress localhost", map[string]string{"OCG_EGRESS_ALLOWED_DOMAINS": "localhost"}, "localhost"},
		{"allowed host with port", map[string]string{"OCG_ALLOWED_HOSTS": "gateway:8080"}, "OCG_ALLOWED_HOSTS"},
		{"allowed host wildcard", map[string]string{"OCG_ALLOWED_HOSTS": "*.example"}, "OCG_ALLOWED_HOSTS"},
		{"bad timeout", map[string]string{"OCG_SHUTDOWN_TIMEOUT": "soon"}, "not a duration"},
		{"zero timeout", map[string]string{"OCG_SHUTDOWN_TIMEOUT": "0s"}, "outside (0, 5m]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := map[string]string{"OCG_DATABASE_URL": testDSN}
			if tt.name == "missing database" {
				delete(e, "OCG_DATABASE_URL")
			}
			for k, v := range tt.env {
				e[k] = v
			}
			_, err := Load(env(e))
			if err == nil {
				t.Fatal("Load succeeded, want error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

func TestLoadAcceptsDeliberateExposure(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"OCG_DATABASE_URL":       testDSN,
		"OCG_HTTP_ADDR":          "0.0.0.0:8080",
		"OCG_ALLOW_NON_LOOPBACK": "true",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != "0.0.0.0:8080" {
		t.Errorf("HTTPAddr = %q", cfg.HTTPAddr)
	}
}

func TestLoadAcceptsLoopbackForms(t *testing.T) {
	for _, addr := range []string{"localhost:1", "[::1]:8080", "127.0.0.2:0"} {
		if _, err := Load(env(map[string]string{"OCG_DATABASE_URL": testDSN, "OCG_HTTP_ADDR": addr})); err != nil {
			t.Errorf("%s: %v", addr, err)
		}
	}
}

func TestSecretNeverPrints(t *testing.T) {
	cfg, err := Load(env(map[string]string{"OCG_DATABASE_URL": testDSN}))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	logger.Info("config", "database_url", cfg.DatabaseURL, "config", cfg)
	fmt.Fprintf(&buf, "%v %+v %#v %s", cfg, cfg, cfg, cfg.DatabaseURL)
	if strings.Contains(buf.String(), "hunter2") {
		t.Fatalf("secret leaked: %s", buf.String())
	}
}

func TestInvalidDatabaseURLErrorDoesNotLeak(t *testing.T) {
	_, err := Load(env(map[string]string{"OCG_DATABASE_URL": "mysql://user:hunter2@db"}))
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("want error without secret, got %v", err)
	}
}

func TestDatabasePasswordFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pw")
	if err := os.WriteFile(path, []byte("from-file-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(env(map[string]string{
		"OCG_DATABASE_URL":           "postgres://ocg@127.0.0.1/db",
		"OCG_DATABASE_PASSWORD_FILE": path,
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DatabasePassword.Reveal() != "from-file-secret" {
		t.Errorf("trailing newline not trimmed or value wrong")
	}

	keyPath := filepath.Join(dir, "lomadee")
	if err := os.WriteFile(keyPath, []byte("lomadee-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(env(map[string]string{"OCG_DATABASE_URL": testDSN, "OCG_LOMADEE_API_KEY_FILE": keyPath}))
	if err != nil || cfg.LomadeeAPIKey.Reveal() != "lomadee-key" {
		t.Errorf("lomadee key: %v", err)
	}
	if _, err := Load(env(map[string]string{"OCG_DATABASE_URL": testDSN, "OCG_LOMADEE_API_KEY_FILE": filepath.Join(dir, "nope")})); err == nil {
		t.Error("missing key file accepted")
	}

	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{empty, filepath.Join(dir, "missing")} {
		_, err := Load(env(map[string]string{"OCG_DATABASE_URL": testDSN, "OCG_DATABASE_PASSWORD_FILE": p}))
		if err == nil || !strings.Contains(err.Error(), "OCG_DATABASE_PASSWORD_FILE") {
			t.Errorf("%s: got %v", p, err)
		}
	}
}

func TestOptionalCapabilities(t *testing.T) {
	dir := t.TempDir()
	write := func(name, v string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(v+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	token := write("api", strings.Repeat("a", 32))
	me := write("me", "me-token")
	cfg, err := Load(env(map[string]string{
		"OCG_DATABASE_URL":           testDSN,
		"OCG_EGRESS_ALLOWED_DOMAINS": " Loja.example, outra.example.com ,",
		"OCG_MELHORENVIO_TOKEN_FILE": me,
		"OCG_MELHORENVIO_USER_AGENT": "ocg (ops@example.invalid)",
		"OCG_API_TOKEN_FILE":         token,
		"OCG_ALLOWED_HOSTS":          " Gateway, ocg.lan. ,",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(cfg.EgressAllowedDomains, ",") != "loja.example,outra.example.com" ||
		strings.Join(cfg.AllowedHosts, ",") != "gateway,ocg.lan" ||
		cfg.MelhorEnvioToken.Reveal() != "me-token" || !cfg.MelhorEnvioSandbox || len(cfg.APIToken.Reveal()) != 32 {
		t.Fatalf("cfg = %+v", cfg)
	}

	for name, vars := range map[string]map[string]string{
		"token without user agent": {"OCG_MELHORENVIO_TOKEN_FILE": me},
		"short api token":          {"OCG_API_TOKEN_FILE": write("short", "abc")},
	} {
		vars["OCG_DATABASE_URL"] = testDSN
		if _, err := Load(env(vars)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	if _, err := Load(env(map[string]string{})); err == nil {
		t.Error("Load must require the database")
	}
	if _, err := LoadTools(env(map[string]string{})); err != nil {
		t.Errorf("LoadTools must not require the database: %v", err)
	}
}

func TestMonitoringSettings(t *testing.T) {
	env := map[string]string{"OCG_DATABASE_URL": "postgres://u@h/db"}
	get := func(k string) string { return env[k] }
	cfg, err := Load(get)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.WatchInterval != 6*time.Hour || cfg.MaxWatches != 100 || cfg.ObservationRetention != 180*24*time.Hour {
		t.Errorf("defaults: %v %d %v", cfg.WatchInterval, cfg.MaxWatches, cfg.ObservationRetention)
	}
	for k, v := range map[string]string{
		"OCG_WATCH_INTERVAL":        "1m", // too aggressive for third-party sites
		"OCG_MAX_WATCHES":           "0",
		"OCG_OBSERVATION_RETENTION": "1h",
	} {
		env[k] = v
		if _, err := Load(get); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%s accepted: %v", k, v, err)
		}
		delete(env, k)
	}
}

// Naming a store of the catalog allows its domain and searches it.
func TestStoresByName(t *testing.T) {
	kv := map[string]string{"OCG_DATABASE_URL": testDSN, "OCG_STORES": " kabum, patoloco,kabum", "OCG_DISCOVERY_DIR": "/tmp/x"}
	cfg, err := Load(env(kv))
	if err != nil || strings.Join(cfg.DiscoveryStores, " ") != "www.kabum.com.br patoloco.com.br" || strings.Join(cfg.EgressAllowedDomains, " ") != "kabum.com.br patoloco.com.br" {
		t.Fatalf("%q, %q, %v", cfg.DiscoveryStores, cfg.EgressAllowedDomains, err)
	}
	// With the older settings, for stores that are not in the catalog.
	kv["OCG_EGRESS_ALLOWED_DOMAINS"], kv["OCG_DISCOVERY_STORES"] = "kabum.com.br,loja.com.br", "www.loja.com.br,www.kabum.com.br"
	cfg, err = Load(env(kv))
	if err != nil || strings.Join(cfg.DiscoveryStores, " ") != "www.loja.com.br www.kabum.com.br patoloco.com.br" || strings.Join(cfg.EgressAllowedDomains, " ") != "kabum.com.br loja.com.br patoloco.com.br" {
		t.Fatalf("%q, %q, %v", cfg.DiscoveryStores, cfg.EgressAllowedDomains, err)
	}
	// A store that answers searches needs no sitemap, and no folder for one.
	cfg, err = Load(env(map[string]string{"OCG_DATABASE_URL": testDSN, "OCG_STORES": "guerra-digital,ciapc,guerra-digital"}))
	if err != nil || len(cfg.DiscoveryStores) != 0 || strings.Join(cfg.AgentStores[stores.Nuvemshop], " ") != "www.guerradigital.com.br" || strings.Join(cfg.AgentStores[stores.Tray], " ") != "www.ciapc.com.br" || strings.Join(cfg.EgressAllowedDomains, " ") != "guerradigital.com.br ciapc.com.br" {
		t.Fatalf("%+v, %v", cfg, err)
	}
	for _, bad := range []string{"kabun", "pichau"} {
		kv["OCG_STORES"] = bad
		if _, err := Load(env(kv)); err == nil || !strings.Contains(err.Error(), "OCG_STORES") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestDiscoveryStores(t *testing.T) {
	ok := map[string]string{
		"OCG_DATABASE_URL": testDSN, "OCG_EGRESS_ALLOWED_DOMAINS": "loja.com.br,outra.com.br",
		"OCG_DISCOVERY_STORES": "www.Loja.com.br, outra.com.br,www.loja.com.br", "OCG_DISCOVERY_DIR": "/tmp/x",
	}
	cfg, err := Load(env(ok))
	if err != nil || strings.Join(cfg.DiscoveryStores, " ") != "www.loja.com.br outra.com.br" {
		t.Fatalf("stores = %q, %v", cfg.DiscoveryStores, err)
	}
	many := make([]string, maxDiscoveryStores+1)
	for i := range many {
		many[i] = fmt.Sprintf("l%d.loja.com.br", i)
	}
	for key, bad := range map[string]string{
		"OCG_EGRESS_ALLOWED_DOMAINS": "outra.com.br", // www.loja.com.br is not covered
		"OCG_DISCOVERY_DIR":          "",
		"OCG_DISCOVERY_STORES":       strings.Join(many, ","),
	} {
		kv := map[string]string{}
		for k, v := range ok {
			kv[k] = v
		}
		kv[key] = bad
		if _, err := Load(env(kv)); err == nil || !strings.Contains(err.Error(), "OCG_DISCOVERY") {
			t.Errorf("%s = %.40q: %v", key, bad, err)
		}
	}
}
