// Package config loads and validates the load balancer's JSON configuration.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// Duration is a time.Duration that is written in JSON as a string like "5s".
type Duration struct {
	time.Duration
}

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duration must be a string like \"5s\": %w", err)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	d.Duration = v
	return nil
}

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

type Config struct {
	Listen      string      `json:"listen"`
	AdminListen string      `json:"admin_listen"`
	Strategy    string      `json:"strategy"`
	MaxRetries  int         `json:"max_retries"`
	Backends    []string    `json:"backends"`
	HealthCheck HealthCheck `json:"health_check"`
}

type HealthCheck struct {
	Path               string   `json:"path"`
	Interval           Duration `json:"interval"`
	Timeout            Duration `json:"timeout"`
	UnhealthyThreshold int      `json:"unhealthy_threshold"`
	HealthyThreshold   int      `json:"healthy_threshold"`
}

// Default returns a config with every optional field filled in.
// Fields present in the JSON file override these.
func Default() Config {
	return Config{
		Listen:      ":8080",
		AdminListen: ":9090",
		Strategy:    "round-robin",
		MaxRetries:  1,
		HealthCheck: HealthCheck{
			Path:               "/health",
			Interval:           Duration{5 * time.Second},
			Timeout:            Duration{2 * time.Second},
			UnhealthyThreshold: 3,
			HealthyThreshold:   2,
		},
	}
}

// Load reads the file at path, applies defaults, and validates the result.
func Load(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open config: %w", err)
	}
	defer f.Close()

	cfg := Default()
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields() // catch typos like "intervall"
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", path, err)
	}
	return &cfg, nil
}

func (c *Config) Validate() error {
	var errs []error
	if len(c.Backends) == 0 {
		errs = append(errs, errors.New("at least one backend is required"))
	}
	if c.Listen == "" || c.AdminListen == "" {
		errs = append(errs, errors.New("listen and admin_listen must be set"))
	}
	if c.Listen == c.AdminListen {
		errs = append(errs, errors.New("listen and admin_listen must differ"))
	}
	if c.MaxRetries < 0 {
		errs = append(errs, errors.New("max_retries must be >= 0"))
	}
	seen := map[string]bool{}
	for _, b := range c.Backends {
		if seen[b] {
			errs = append(errs, fmt.Errorf("backend %q is listed more than once", b))
		}
		seen[b] = true
	}
	hc := c.HealthCheck
	if hc.Interval.Duration <= 0 || hc.Timeout.Duration <= 0 {
		errs = append(errs, errors.New("health_check interval and timeout must be > 0"))
	}
	if hc.UnhealthyThreshold < 1 || hc.HealthyThreshold < 1 {
		errs = append(errs, errors.New("health_check thresholds must be >= 1"))
	}
	if hc.Path == "" || hc.Path[0] != '/' {
		errs = append(errs, errors.New("health_check path must start with /"))
	}
	return errors.Join(errs...)
}
