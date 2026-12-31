package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadAppliesDefaults(t *testing.T) {
	cfg, err := Load(writeConfig(t, `{"backends": ["http://localhost:8081"], "health_check": {"interval": "1s"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":8080" || cfg.Strategy != "round-robin" {
		t.Errorf("defaults not applied: %+v", cfg)
	}
	if cfg.HealthCheck.Interval.Duration != time.Second {
		t.Errorf("interval = %v, want 1s", cfg.HealthCheck.Interval)
	}
	if cfg.HealthCheck.Timeout.Duration != 2*time.Second {
		t.Errorf("timeout default lost when health_check was partly set: %v", cfg.HealthCheck.Timeout)
	}
}

func TestLoadRejectsBadConfigs(t *testing.T) {
	cases := map[string]string{
		"no backends":   `{"backends": []}`,
		"unknown field": `{"backends": ["http://x"], "backendz": []}`,
		"bad duration":  `{"backends": ["http://x"], "health_check": {"interval": "soon"}}`,
		"zero interval": `{"backends": ["http://x"], "health_check": {"interval": "0s"}}`,
		"same ports":    `{"backends": ["http://x"], "listen": ":1", "admin_listen": ":1"}`,
		"duplicate":     `{"backends": ["http://x", "http://x"]}`,
		"bad path":      `{"backends": ["http://x"], "health_check": {"path": "health"}}`,
		"neg retries":   `{"backends": ["http://x"], "max_retries": -1}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeConfig(t, body)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestRepoConfigIsValid(t *testing.T) {
	if _, err := Load(filepath.Join("..", "..", "config.json")); err != nil {
		t.Fatal(err)
	}
}
