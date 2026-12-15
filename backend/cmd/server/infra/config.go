// Package infra holds the process-level wiring that business packages must
// never import: configuration loading, the SQL connection factory and the Redis
// command adapter. It is a leaf: it imports no capability, module or assembly.
package infra

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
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
	Database        DatabaseConfig
	Redis           RedisConfig
	// SMTP is the outbound mail transport. Entirely empty means mail is not
	// configured (identity's mail port keeps answering 503); a partial block is
	// a configuration error, never a silently disabled mailer.
	SMTP SMTPConfig
	// BillingProvider is the active payment provider name. It arrives from
	// BASHART_BILLING_PROVIDER and is injected into billing.New; the capability
	// itself carries no provider default.
	BillingProvider string
	// BillingReviewStaleAfter and BillingAutoRefundCutoff are the two billing
	// clocks read from BASHART_BILLING_REVIEW_STALE_AFTER and
	// BASHART_BILLING_AUTO_REFUND_CUTOFF. Both must be positive; the defaults
	// mirror the billing contract clocks (15m and 40m).
	BillingReviewStaleAfter time.Duration
	BillingAutoRefundCutoff time.Duration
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

// Billing clock defaults. They mirror billing's contract defaults
// (ReviewStaleAfter 15m, AutoRefundRunningCutoff 40m); infra may not import a
// capability package, so the values live here as validated configuration
// defaults and are passed to billing through the assembly's threshold seam.
const (
	DefaultBillingReviewStaleAfter = 15 * time.Minute
	DefaultBillingAutoRefundCutoff = 40 * time.Minute
)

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
		// Unset or blank means billing is wired with the fail-closed gateway,
		// never that the provider name is optional.
		BillingProvider: valueOr(strings.TrimSpace(lookup("BASHART_BILLING_PROVIDER")), "disabled"),
	}
	reviewStaleAfter, err := positiveDurationEnv(lookup, "BASHART_BILLING_REVIEW_STALE_AFTER", DefaultBillingReviewStaleAfter)
	if err != nil {
		return Config{}, err
	}
	autoRefundCutoff, err := positiveDurationEnv(lookup, "BASHART_BILLING_AUTO_REFUND_CUTOFF", DefaultBillingAutoRefundCutoff)
	if err != nil {
		return Config{}, err
	}
	cfg.BillingReviewStaleAfter = reviewStaleAfter
	cfg.BillingAutoRefundCutoff = autoRefundCutoff
	smtp, err := loadSMTPConfig(lookup)
	if err != nil {
		return Config{}, err
	}
	cfg.SMTP = smtp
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

// loadSMTPConfig reads the BASHART_SMTP_* block. All five variables empty means
// mail is intentionally disabled and yields the zero config. Anything else must
// be a complete transport: Host, Port (1..65535) and From are required; Username
// and Password are either both set (PLAIN auth) or both empty.
func loadSMTPConfig(lookup func(string) string) (SMTPConfig, error) {
	cfg := SMTPConfig{
		Host:     strings.TrimSpace(lookup(envSMTPHost)),
		Username: strings.TrimSpace(lookup(envSMTPUsername)),
		Password: lookup(envSMTPPassword),
		From:     strings.TrimSpace(lookup(envSMTPFrom)),
	}
	rawPort := strings.TrimSpace(lookup(envSMTPPort))
	if rawPort != "" {
		port, err := strconv.Atoi(rawPort)
		if err != nil || port < 1 || port > 65535 {
			return SMTPConfig{}, fmt.Errorf("%w: %s must be an integer between 1 and 65535", ErrInvalidConfig, envSMTPPort)
		}
		cfg.Port = port
	}
	if cfg.empty() {
		return SMTPConfig{}, nil
	}
	if err := validateSMTPConfig(cfg); err != nil {
		return SMTPConfig{}, err
	}
	return normalizedSMTPConfig(cfg), nil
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
	case strings.TrimSpace(c.BillingProvider) == "":
		return fmt.Errorf("%w: BillingProvider is required", ErrInvalidConfig)
	case c.BillingReviewStaleAfter <= 0:
		return fmt.Errorf("%w: BillingReviewStaleAfter must be positive", ErrInvalidConfig)
	case c.BillingAutoRefundCutoff <= 0:
		return fmt.Errorf("%w: BillingAutoRefundCutoff must be positive", ErrInvalidConfig)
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
	if err := validateSMTPConfig(c.SMTP); err != nil {
		return err
	}
	return nil
}

func valueOr(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// positiveDurationEnv reads one duration variable: unset means the configured
// default, while a malformed or non-positive value is a startup error.
func positiveDurationEnv(lookup func(string) string, name string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(lookup(name))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%w: %s must be a duration", ErrInvalidConfig, name)
	}
	if d <= 0 {
		return 0, fmt.Errorf("%w: %s must be positive", ErrInvalidConfig, name)
	}
	return d, nil
}
