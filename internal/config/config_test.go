package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
)

func TestConnectionStringKeepsValuesUnchanged(t *testing.T) {
	for _, value := range []string{"has space", "'start", `back\slash`} {
		t.Run(value, func(t *testing.T) {
			db := DatabaseConfig{Host: "/run/" + value, Port: "5433", User: value + "-user", Password: value, Name: value + "-db", SSLMode: "disable"}

			got, err := pq.NewConfig(db.ConnectionString())
			if err != nil {
				t.Fatalf("NewConfig: %v", err)
			}
			if got.Host != db.Host || got.Port != 5433 || got.User != db.User || got.Password != db.Password || got.Database != db.Name || got.SSLMode != pq.SSLModeDisable {
				t.Fatalf("parsed host=%q port=%d user=%q password=%q dbname=%q sslmode=%q", got.Host, got.Port, got.User, got.Password, got.Database, got.SSLMode)
			}
		})
	}
}

func TestDBNameConnStringEscapesQuotes(t *testing.T) {
	db := DatabaseConfig{Name: "o'brien"}

	got, err := pq.NewConfig(db.DBNameConnString())
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	if got.Database != db.Name {
		t.Fatalf("parsed dbname=%q, want %q", got.Database, db.Name)
	}
}

func TestFileMonitorValidation(t *testing.T) {
	tests := []struct {
		name    string
		enabled bool
		checks  []FileMonitorCheckConfig
		// wantErrContains asserts the field label from formatErrors so the
		// test fails if a neighboring rule fires instead of the one under
		// test. Empty means the config must validate cleanly.
		wantErrContains string
	}{
		{
			// nil and empty checks hit the identical len==0 branch.
			name:            "enabled with no checks",
			enabled:         true,
			checks:          nil,
			wantErrContains: "filemonitor.checks must have at least one entry when enabled",
		},
		{
			name:    "enabled with valid check",
			enabled: true,
			checks:  []FileMonitorCheckConfig{{Path: "/data/news.mp3", MaxAgeMinutes: 30}},
		},
		{
			name:    "disabled with empty checks",
			enabled: false,
			checks:  []FileMonitorCheckConfig{},
		},
		{
			name:            "zero max age",
			enabled:         true,
			checks:          []FileMonitorCheckConfig{{Path: "/data/news.mp3", MaxAgeMinutes: 0}},
			wantErrContains: "filemonitor.checks[0].maxageminutes is required",
		},
		{
			name:            "missing path",
			enabled:         true,
			checks:          []FileMonitorCheckConfig{{MaxAgeMinutes: 30}},
			wantErrContains: "filemonitor.checks[0].path is required",
		},
		{
			name:    "duplicate paths",
			enabled: true,
			checks: []FileMonitorCheckConfig{
				{Path: "/data/news.mp3", MaxAgeMinutes: 10},
				{Path: "/data/news.mp3", MaxAgeMinutes: 30},
			},
			wantErrContains: "filemonitor.path is duplicated (/data/news.mp3)",
		},
		{
			name:            "relative path",
			enabled:         true,
			checks:          []FileMonitorCheckConfig{{Path: "data/news.mp3", MaxAgeMinutes: 30}},
			wantErrContains: "filemonitor.checks[0].path must be an absolute path",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := minimalConfig()
			cfg.FileMonitor.Enabled = tt.enabled
			cfg.FileMonitor.Checks = tt.checks

			err := validate(cfg)
			if tt.wantErrContains == "" {
				if err != nil {
					t.Fatalf("validate() error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("validate() error = nil, want message containing %q", tt.wantErrContains)
			}
			if !strings.Contains(err.Error(), tt.wantErrContains) {
				t.Errorf("validate() error %q missing %q", err.Error(), tt.wantErrContains)
			}
		})
	}
}

// TestGetters checks the getters below both unset (default) and configured, so a
// getter that ignores its field or loses its fallback fails one of the rows.
func TestGetters(t *testing.T) {
	unset := &APIConfig{}
	configured := &APIConfig{
		RequestTimeoutSeconds:    11,
		UploadReadTimeoutSeconds: 12,
		ReadTimeoutSeconds:       13,
		WriteTimeoutSeconds:      14,
		IdleTimeoutSeconds:       15,
		MaxUploadBodyBytes:       16,
		RateLimitRequests:        10,
		RateLimitWindowSeconds:   5,
	}
	tests := []struct {
		name string
		got  any
		want any
	}{
		{"GetRequestTimeout default", unset.GetRequestTimeout(), 30 * time.Second},
		{"GetRequestTimeout configured", configured.GetRequestTimeout(), 11 * time.Second},
		{"GetUploadReadTimeout default", unset.GetUploadReadTimeout(), 180 * time.Second},
		{"GetUploadReadTimeout configured", configured.GetUploadReadTimeout(), 12 * time.Second},
		{"GetReadTimeout default", unset.GetReadTimeout(), 30 * time.Second},
		{"GetReadTimeout configured", configured.GetReadTimeout(), 13 * time.Second},
		{"GetWriteTimeout default", unset.GetWriteTimeout(), 60 * time.Second},
		{"GetWriteTimeout configured", configured.GetWriteTimeout(), 14 * time.Second},
		{"GetIdleTimeout default", unset.GetIdleTimeout(), 120 * time.Second},
		{"GetIdleTimeout configured", configured.GetIdleTimeout(), 15 * time.Second},
		{"GetMaxUploadBodyBytes default", unset.GetMaxUploadBodyBytes(), int64(70 * 1024 * 1024)},
		{"GetMaxUploadBodyBytes configured", configured.GetMaxUploadBodyBytes(), int64(16)},
		{"GetRateLimitRequests default", unset.GetRateLimitRequests(), 120},
		{"GetRateLimitRequests configured", configured.GetRateLimitRequests(), 10},
		{"GetRateLimitWindow default", unset.GetRateLimitWindow(), 60 * time.Second},
		{"GetRateLimitWindow configured", configured.GetRateLimitWindow(), 5 * time.Second},
		{"GetMaxPixels default", (&ImageConfig{}).GetMaxPixels(), int64(25_000_000)},
		{"GetMaxPixels configured", (&ImageConfig{MaxPixels: 123}).GetMaxPixels(), int64(123)},
		{"Interval zero", (&FileMonitorConfig{}).Interval(), 60 * time.Second},
		{"Interval negative", (&FileMonitorConfig{IntervalSeconds: -5}).Interval(), 60 * time.Second},
		{"Interval configured", (&FileMonitorConfig{IntervalSeconds: 90}).Interval(), 90 * time.Second},
		{"StatTimeout zero", (&FileMonitorCheckConfig{}).StatTimeout(), 5 * time.Second},
		{"StatTimeout negative", (&FileMonitorCheckConfig{StatTimeoutSec: -1}).StatTimeout(), 5 * time.Second},
		{"StatTimeout configured", (&FileMonitorCheckConfig{StatTimeoutSec: 12}).StatTimeout(), 12 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("%s = %v, want %v", tt.name, tt.got, tt.want)
			}
		})
	}
}

func TestAPIAuthenticationValidation(t *testing.T) {
	tests := []struct {
		name            string
		enabled         bool
		keys            []string
		wantErrContains string
	}{
		{name: "disabled without keys", enabled: false},
		{name: "enabled with minimum-length key", enabled: true, keys: []string{"0123456789abcdef"}},
		{
			name:            "enabled with nil keys",
			enabled:         true,
			wantErrContains: "api.keys must have at least one entry when enabled",
		},
		{
			name:            "enabled with empty keys",
			enabled:         true,
			keys:            []string{},
			wantErrContains: "api.keys must have at least one entry when enabled",
		},
		{
			name:            "enabled with empty key",
			enabled:         true,
			keys:            []string{""},
			wantErrContains: "api.keys[0] is required",
		},
		{
			name:            "enabled with short key",
			enabled:         true,
			keys:            []string{"short-key"},
			wantErrContains: "api.keys[0] must be at least 16",
		},
		{
			name:            "disabled with short key",
			enabled:         false,
			keys:            []string{"short-key"},
			wantErrContains: "api.keys[0] must be at least 16",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := minimalConfig()
			cfg.API.Enabled = tt.enabled
			cfg.API.Keys = tt.keys

			err := validate(cfg)
			if tt.wantErrContains == "" {
				if err != nil {
					t.Fatalf("validate() error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("validate() error = nil, want message containing %q", tt.wantErrContains)
			}
			if !strings.Contains(err.Error(), tt.wantErrContains) {
				t.Errorf("validate() error %q missing %q", err.Error(), tt.wantErrContains)
			}
		})
	}
}

func TestExampleConfigRequiresAPIKey(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "config.example.json"))
	if err != nil {
		t.Fatalf("read example config: %v", err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("decode example config: %v", err)
	}
	if !cfg.API.Enabled {
		t.Fatal("example config must enable API authentication")
	}
	if len(cfg.API.Keys) != 0 {
		t.Fatalf("example API keys = %q, want empty list that requires operator configuration", cfg.API.Keys)
	}

	// The example intentionally leaves the API key and database password blank;
	// filling both must be all an operator needs for a valid configuration.
	cfg.API.Keys = []string{"test-random-api-key"}
	cfg.Database.Password = "test-database-password"
	if err := validate(&cfg); err != nil {
		t.Fatalf("validate(configured example) error = %v, want nil", err)
	}
}

func TestAPIConfigValidationRejectsNegativeValues(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{"negative request timeout", func(cfg *Config) { cfg.API.RequestTimeoutSeconds = -1 }},
		{"negative upload read timeout", func(cfg *Config) { cfg.API.UploadReadTimeoutSeconds = -1 }},
		{"negative read timeout", func(cfg *Config) { cfg.API.ReadTimeoutSeconds = -1 }},
		{"negative write timeout", func(cfg *Config) { cfg.API.WriteTimeoutSeconds = -1 }},
		{"negative idle timeout", func(cfg *Config) { cfg.API.IdleTimeoutSeconds = -1 }},
		{"negative max upload body bytes", func(cfg *Config) { cfg.API.MaxUploadBodyBytes = -1 }},
		{"negative rate limit requests", func(cfg *Config) { cfg.API.RateLimitRequests = -1 }},
		{"negative rate limit window", func(cfg *Config) { cfg.API.RateLimitWindowSeconds = -1 }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := minimalConfig()
			tt.mutate(cfg)

			if err := validate(cfg); err == nil {
				t.Fatal("expected validation error for negative API config value, got nil")
			}
		})
	}
}

func TestFileMonitorValidation_LoadFromJSON(t *testing.T) {
	cfgJSON := `{
		"database": {"host":"h","port":"5432","name":"db","user":"u","password":"p","schema":"s","sslmode":"disable"},
		"image": {"target_width":1,"target_height":1,"quality":85},
		"file_monitor": {
			"enabled": true,
			"checks": []
		}
	}`

	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Load(cfgPath)
	if err == nil {
		t.Fatal("expected Load to fail for enabled file_monitor with empty checks")
	}
}

// minimalConfig returns a Config that passes validation with all optional features disabled.
func minimalConfig() *Config {
	cfg := &Config{}

	// Satisfy required database fields.
	cfg.Database = DatabaseConfig{
		Host: "localhost", Port: "5432", Name: "db", User: "u",
		Password: "p", Schema: "testschema", SSLMode: "disable",
	}

	// Satisfy required image fields.
	cfg.Image = ImageConfig{TargetWidth: 1, TargetHeight: 1, Quality: 85}

	return cfg
}
