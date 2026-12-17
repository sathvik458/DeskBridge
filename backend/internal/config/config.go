// Package config loads Deskbridge server configuration from the environment.
package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	defaultListenAddr    = "localhost:8080"
	defaultLogLevel      = "info"
	defaultShutdownGrace = 10 * time.Second
	defaultDatabasePath  = "deskbridge.db"
	defaultBusyTimeout   = 5 * time.Second
	defaultDeviceTimeout = 90 * time.Second
	defaultSweepInterval = 30 * time.Second
	defaultAllowedOrigin = "http://localhost:5173"
	defaultFilesPath     = "data/files"
	defaultWebPath       = "../frontend/dist"
	defaultSecureCookies = false
)

// Config holds everything the server needs to know at startup.
type Config struct {
	ListenAddr    string
	LogLevel      string
	ShutdownGrace time.Duration
	DatabasePath  string
	BusyTimeout   time.Duration
	DeviceTimeout time.Duration
	SweepInterval time.Duration
	AllowedOrigin string
	FilesPath     string
	WebPath       string
	SecureCookies bool
	MetricsToken  string
}

// Load reads configuration from the environment, applies defaults and validates.
func Load() (Config, error) {
	grace, err := envDuration("DESKBRIDGE_SHUTDOWN_GRACE", defaultShutdownGrace)
	if err != nil {
		return Config{}, err
	}

	busyTimeout, err := envDuration("DESKBRIDGE_BUSY_TIMEOUT", defaultBusyTimeout)
	if err != nil {
		return Config{}, err
	}

	deviceTimeout, err := envDuration("DESKBRIDGE_DEVICE_TIMEOUT", defaultDeviceTimeout)
	if err != nil {
		return Config{}, err
	}

	sweepInterval, err := envDuration("DESKBRIDGE_SWEEP_INTERVAL", defaultSweepInterval)
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		ListenAddr:    envString("DESKBRIDGE_ADDR", defaultListenAddr),
		LogLevel:      envString("DESKBRIDGE_LOG_LEVEL", defaultLogLevel),
		ShutdownGrace: grace,
		DatabasePath:  envString("DESKBRIDGE_DB_PATH", defaultDatabasePath),
		BusyTimeout:   busyTimeout,
		DeviceTimeout: deviceTimeout,
		SweepInterval: sweepInterval,
		AllowedOrigin: envString("DESKBRIDGE_ALLOWED_ORIGIN", defaultAllowedOrigin),
		FilesPath:     envString("DESKBRIDGE_FILES_PATH", defaultFilesPath),
		WebPath:       envString("DESKBRIDGE_WEB_PATH", defaultWebPath),
		SecureCookies: envBool("DESKBRIDGE_SECURE_COOKIES", defaultSecureCookies),
		MetricsToken:  os.Getenv("DESKBRIDGE_METRICS_TOKEN"),
	}

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func (c Config) validate() error {
	if c.ListenAddr == "" {
		return fmt.Errorf("listen address must not be empty")
	}

	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("invalid log level %q: want debug, info, warn or error", c.LogLevel)
	}

	if c.ShutdownGrace <= 0 {
		return fmt.Errorf("shutdown grace must be positive, got %s", c.ShutdownGrace)
	}

	if c.DatabasePath == "" {
		return fmt.Errorf("database path must not be empty")
	}

	if c.BusyTimeout <= 0 {
		return fmt.Errorf("busy timeout must be positive, got %s", c.BusyTimeout)
	}

	if c.SweepInterval <= 0 {
		return fmt.Errorf("sweep interval must be positive, got %s", c.SweepInterval)
	}

	if c.FilesPath == "" {
		return fmt.Errorf("files path must not be empty")
	}

	if c.DeviceTimeout <= c.SweepInterval {
		return fmt.Errorf("device timeout (%s) must be longer than the sweep interval (%s)", c.DeviceTimeout, c.SweepInterval)
	}

	return nil
}

// envString returns the value of key, treating empty the same as unset.
func envString(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// Off by default because development is plain http on localhost; the deployment
// that terminates TLS is the one that has to turn it on.
func envBool(key string, fallback bool) bool {
	switch strings.ToLower(os.Getenv(key)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}

	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %q is not a valid duration: %w", key, raw, err)
	}

	return d, nil
}
