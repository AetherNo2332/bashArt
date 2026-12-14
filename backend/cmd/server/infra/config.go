// Package infra holds the process-level wiring that business packages must
// never import: configuration loading, the SQL connection factory and the Redis
// command adapter. It is a leaf: it imports no capability, module or assembly.
package infra

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Config is the complete process configuration. Values arrive from the
// environment in main.go and are injected explicitly, so tests never mutate the
// process environment.
type Config struct {
	HTTPAddr        string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
	Timezone        string
	// BillingProvider is the active payment provider label. "disabled" keeps
	// the fail-closed no-gateway adapter wired until a real provider exists.
	BillingProvider string
	Database        DatabaseConfig
	Redis           RedisConfig
}

// DatabaseConfig describes the SQL pool.
type DatabaseConfig struct {
	Driver          string
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	PingTimeout     time.Duration
}

// RedisConfig describes the shared cache/lease backend.
type RedisConfig struct {
	Addr        string
	Username    string
	Password    string
	DB          int
	DialTimeout time.Duration
	KeyPrefix   string
}

// DefaultTimezone is the fallback zone; it is a default, not a hard-coded rule:
// the value is injected everywhere it matters (policysettings/config).
const DefaultTimezone = "Asia/Shanghai"

// ErrInvalidConfig is the configuration error family.
var ErrInvalidConfig = errors.New("infra: invalid configuration")

// LoadConfig reads the process environment through the injected lookup.
func LoadConfig(lookup func(string) string) (Config, error) {
	if lookup == nil {
		return Config{}, fmt.Errorf("%w: env lookup is nil", ErrInvalidConfig)
	}
	cfg := Config{
		HTTPAddr:        valueOr(lookup("BASHART_HTTP_ADDR"), ":8080"),
		ReadTimeout:     15 * time.Second,
		WriteTimeout:    30 * time.Second,
		IdleTimeout:     60 * time.Second,
		ShutdownTimeout: 20 * time.Second,
		Timezone:        valueOr(lookup("BASHART_TIMEZONE"), DefaultTimezone),
		BillingProvider: valueOr(lookup("BASHART_BILLING_PROVIDER"), "disabled"),
		Database: DatabaseConfig{
			Driver:          valueOr(lookup("BASHART_DB_DRIVER"), "postgres"),
			DSN:             lookup("BASHART_DB_DSN"),
			MaxOpenConns:    20,
			MaxIdleConns:    10,
			ConnMaxLifetime: 30 * time.Minute,
			PingTimeout:     5 * time.Second,
		},
		Redis: RedisConfig{
			Addr:        lookup("BASHART_REDIS_ADDR"),
			Password:    lookup("BASHART_REDIS_PASSWORD"),
			DialTimeout: 3 * time.Second,
			KeyPrefix:   valueOr(lookup("BASHART_REDIS_PREFIX"), "bashart:"),
		},
	}
	if raw := lookup("BASHART_REDIS_DB"); raw != "" {
		db, err := strconv.Atoi(raw)
		if err != nil {
			return Config{}, fmt.Errorf("%w: BASHART_REDIS_DB must be an integer", ErrInvalidConfig)
		}
		cfg.Redis.DB = db
	}
	if raw := lookup("BASHART_SHUTDOWN_TIMEOUT"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("%w: BASHART_SHUTDOWN_TIMEOUT must be a duration", ErrInvalidConfig)
		}
		cfg.ShutdownTimeout = d
	}
	if raw := lookup("BASHART_DB_MAX_OPEN"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("%w: BASHART_DB_MAX_OPEN must be a positive integer", ErrInvalidConfig)
		}
		cfg.Database.MaxOpenConns = n
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate reports the first invalid field.
func (c Config) Validate() error {
	switch {
	case c.HTTPAddr == "":
		return fmt.Errorf("%w: HTTPAddr is required", ErrInvalidConfig)
	case c.ShutdownTimeout <= 0:
		return fmt.Errorf("%w: ShutdownTimeout must be positive", ErrInvalidConfig)
	case c.Timezone == "":
		return fmt.Errorf("%w: Timezone is required", ErrInvalidConfig)
	case c.BillingProvider == "":
		return fmt.Errorf("%w: BillingProvider is required", ErrInvalidConfig)
	case c.Database.Driver == "":
		return fmt.Errorf("%w: Database.Driver is required", ErrInvalidConfig)
	case c.Database.MaxOpenConns <= 0:
		return fmt.Errorf("%w: Database.MaxOpenConns must be positive", ErrInvalidConfig)
	case c.Redis.DialTimeout <= 0:
		return fmt.Errorf("%w: Redis.DialTimeout must be positive", ErrInvalidConfig)
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		return fmt.Errorf("%w: unknown timezone %q", ErrInvalidConfig, c.Timezone)
	}
	return nil
}

func valueOr(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
