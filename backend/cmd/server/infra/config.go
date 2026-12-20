// Package infra holds the process-level wiring that business packages must
// never import: configuration loading, the SQL connection factory and the Redis
// command adapter. It is a leaf: it imports no capability, module or assembly.
package infra

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bashart/backend/foundation/credential"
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
	// SMTP is the optional env bootstrap default for the admin-managed mail
	// transport. Entirely empty means no bootstrap row is seeded (runtime mail
	// still reads the persisted mail_config row and fails closed when absent or
	// disabled); a partial block is a configuration error.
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
	// Storage selects the object-store backend (local volume or S3-compatible
	// endpoint). The zero value is the local backend; a partial S3 block is a
	// configuration error, never a silently degraded object store.
	Storage StorageConfig
	// CredentialKey is the AES-256 key (hex, 64 characters in BASHART_CREDENTIAL_KEY)
	// that seals persisted secrets such as the mail_config SMTP password. It is
	// decoded here but required by the process startup (main.run), so hand-built
	// test configurations may leave it nil; any non-empty value must be exactly
	// 32 bytes or LoadConfig fails closed.
	CredentialKey []byte
}

// StorageConfig selects the object-store backend and carries the S3-compatible
// endpoint settings. Driver is "local" (default) or "s3".
type StorageConfig struct {
	Driver string
	S3     S3Config
}

// S3Config describes the S3-compatible object-store driver. Region defaults
// to us-east-1 when empty; Secure defaults to true, PathStyle defaults to true.
type S3Config struct {
	Endpoint        string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	Secure          bool
	PathStyle       bool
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

// RedisConfig describes the shared cache/lease backend. Driver is "redis"
// (default, RESP client) or "memory" (in-process, no dial); the empty value is
// normalised to "redis" by LoadConfig and by Validate.
type RedisConfig struct {
	Driver      string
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

// Object-storage environment variable names. They are read only by LoadConfig;
// everything below the composition root receives values.
const (
	envStorageDriver            = "BASHART_STORAGE_DRIVER"
	envStorageS3Endpoint        = "BASHART_STORAGE_S3_ENDPOINT"
	envStorageS3Bucket          = "BASHART_STORAGE_S3_BUCKET"
	envStorageS3AccessKeyID     = "BASHART_STORAGE_S3_ACCESS_KEY_ID"
	envStorageS3SecretAccessKey = "BASHART_STORAGE_S3_SECRET_ACCESS_KEY"
	envStorageS3Region          = "BASHART_STORAGE_S3_REGION"
	envStorageS3Secure          = "BASHART_STORAGE_S3_SECURE"
	envStorageS3PathStyle       = "BASHART_STORAGE_S3_PATH_STYLE"
	envCredentialKey            = "BASHART_CREDENTIAL_KEY"
)

// s3EnvNames is the full BASHART_STORAGE_S3_* roster. A local driver must not
// have any of them set: a stray S3 variable on a local deployment would be
// silently ignored otherwise.
var s3EnvNames = []string{
	envStorageS3Endpoint,
	envStorageS3Bucket,
	envStorageS3AccessKeyID,
	envStorageS3SecretAccessKey,
	envStorageS3Region,
	envStorageS3Secure,
	envStorageS3PathStyle,
}

// DefaultS3Region is the fallback region when BASHART_STORAGE_S3_REGION is
// unset.
const DefaultS3Region = "us-east-1"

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
			Driver:      valueOr(strings.TrimSpace(lookup("BASHART_REDIS_DRIVER")), "redis"),
			Addr:        lookup("BASHART_REDIS_ADDR"),
			Password:    lookup("BASHART_REDIS_PASSWORD"),
			DialTimeout: 3 * time.Second,
			KeyPrefix:   valueOr(lookup("BASHART_REDIS_PREFIX"), "bashart:"),
		},
		// Unset or blank means billing is wired with the fail-closed gateway,
		// never that the provider name is optional.
		BillingProvider: valueOr(strings.TrimSpace(lookup("BASHART_BILLING_PROVIDER")), "disabled"),
	}
	credentialKey, err := loadCredentialKey(lookup)
	if err != nil {
		return Config{}, err
	}
	cfg.CredentialKey = credentialKey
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
	storage, err := loadStorageConfig(lookup)
	if err != nil {
		return Config{}, err
	}
	cfg.Storage = storage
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

// loadSMTPConfig reads the BASHART_SMTP_* bootstrap block. All five variables
// empty yields the zero config (no bootstrap row seeded). Anything else must be
// a complete transport: Host, Port (1..65535) and From are required; Username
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
	case c.Redis.Driver != "" && c.Redis.Driver != "redis" && c.Redis.Driver != "memory":
		// Fail closed on an unknown driver. The empty value is the default
		// (redis), matching LoadConfig and validateStorageConfig's convention.
		// Addr is deliberately not checked here: the RESP factory owns that
		// requirement, and memory mode has no address at all.
		return fmt.Errorf("%w: Redis.Driver %q must be redis or memory", ErrInvalidConfig, c.Redis.Driver)
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		return fmt.Errorf("%w: unknown timezone %q", ErrInvalidConfig, c.Timezone)
	}
	if err := validateSMTPConfig(c.SMTP); err != nil {
		return err
	}
	if err := validateStorageConfig(c.Storage); err != nil {
		return err
	}
	if len(c.CredentialKey) != 0 && len(c.CredentialKey) != credential.KeySize {
		return fmt.Errorf("%w: CredentialKey must be %d bytes", ErrInvalidConfig, credential.KeySize)
	}
	return nil
}

// loadCredentialKey reads BASHART_CREDENTIAL_KEY. Unset is returned as nil so
// LoadConfig stays usable for tests and for callers that only inspect other
// sections; startup (main.run) requires the key. Any present value must be
// exactly 64 hex characters (32 bytes), otherwise LoadConfig fails closed
// naming the variable instead of silently running without encryption.
func loadCredentialKey(lookup func(string) string) ([]byte, error) {
	raw := strings.TrimSpace(lookup(envCredentialKey))
	if raw == "" {
		return nil, nil
	}
	key, err := hex.DecodeString(raw)
	if err != nil || len(key) != credential.KeySize {
		return nil, fmt.Errorf("%w: %s must be %d hex characters (%d bytes)", ErrInvalidConfig, envCredentialKey, credential.KeySize*2, credential.KeySize)
	}
	return key, nil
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

// loadStorageConfig reads the BASHART_STORAGE_DRIVER and BASHART_STORAGE_S3_*
// block. The empty driver defaults to local; any BASHART_STORAGE_S3_* variable
// on a local driver is a configuration error, and an S3 driver with a missing
// required field fails closed instead of falling back to the local volume.
func loadStorageConfig(lookup func(string) string) (StorageConfig, error) {
	driver := strings.TrimSpace(lookup(envStorageDriver))
	if driver == "" {
		driver = "local"
	}
	switch driver {
	case "local", "s3":
	default:
		return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_DRIVER %q must be local or s3", ErrInvalidConfig, driver)
	}

	if driver == "local" {
		for _, name := range s3EnvNames {
			if lookup(name) != "" {
				return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_DRIVER=local must not set %s", ErrInvalidConfig, name)
			}
		}
		return StorageConfig{Driver: "local"}, nil
	}

	s3 := S3Config{
		Endpoint:        strings.TrimSpace(lookup(envStorageS3Endpoint)),
		Bucket:          strings.TrimSpace(lookup(envStorageS3Bucket)),
		AccessKeyID:     strings.TrimSpace(lookup(envStorageS3AccessKeyID)),
		SecretAccessKey: lookup(envStorageS3SecretAccessKey),
		Region:          strings.TrimSpace(lookup(envStorageS3Region)),
	}
	if s3.Region == "" {
		s3.Region = DefaultS3Region
	}

	// The endpoint scheme derives Secure: http:// means plain HTTP, https://
	// means TLS. A scheme-less endpoint reads the BASHART_STORAGE_S3_SECURE
	// override, defaulting to TLS.
	switch {
	case strings.HasPrefix(s3.Endpoint, "http://"):
		s3.Secure = false
	case strings.HasPrefix(s3.Endpoint, "https://"):
		s3.Secure = true
	default:
		secure, err := boolEnv(lookup, envStorageS3Secure, true)
		if err != nil {
			return StorageConfig{}, err
		}
		s3.Secure = secure
	}

	pathStyle, err := boolEnv(lookup, envStorageS3PathStyle, true)
	if err != nil {
		return StorageConfig{}, err
	}
	s3.PathStyle = pathStyle

	switch {
	case s3.Endpoint == "":
		return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_S3_ENDPOINT is required for driver=s3", ErrInvalidConfig)
	case s3.Bucket == "":
		return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_S3_BUCKET is required for driver=s3", ErrInvalidConfig)
	case s3.AccessKeyID == "":
		return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_S3_ACCESS_KEY_ID is required for driver=s3", ErrInvalidConfig)
	case s3.SecretAccessKey == "":
		return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_S3_SECRET_ACCESS_KEY is required for driver=s3", ErrInvalidConfig)
	}
	return StorageConfig{Driver: "s3", S3: s3}, nil
}

// validateStorageConfig accepts the zero value (local backend) and rejects
// every half-configured shape. It mirrors what loadStorageConfig enforces from
// the environment so a hand-built Config cannot skip the check.
func validateStorageConfig(cfg StorageConfig) error {
	driver := cfg.Driver
	if driver == "" {
		driver = "local"
	}
	switch driver {
	case "local":
		if cfg.S3.Endpoint != "" || cfg.S3.Bucket != "" || cfg.S3.AccessKeyID != "" || cfg.S3.SecretAccessKey != "" {
			return fmt.Errorf("%w: local driver must not configure S3 endpoint/bucket/credentials", ErrInvalidConfig)
		}
		return nil
	case "s3":
		switch {
		case cfg.S3.Endpoint == "":
			return fmt.Errorf("%w: S3.Endpoint is required for driver=s3", ErrInvalidConfig)
		case cfg.S3.Bucket == "":
			return fmt.Errorf("%w: S3.Bucket is required for driver=s3", ErrInvalidConfig)
		case cfg.S3.AccessKeyID == "":
			return fmt.Errorf("%w: S3.AccessKeyID is required for driver=s3", ErrInvalidConfig)
		case cfg.S3.SecretAccessKey == "":
			return fmt.Errorf("%w: S3.SecretAccessKey is required for driver=s3", ErrInvalidConfig)
		}
		return nil
	default:
		return fmt.Errorf("%w: Storage.Driver %q must be local or s3", ErrInvalidConfig, cfg.Driver)
	}
}

// boolEnv reads an optional bool variable: unset means the fallback, a
// malformed value is a startup error naming the variable.
func boolEnv(lookup func(string) string, name string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(lookup(name))
	if raw == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%w: %s must be a boolean", ErrInvalidConfig, name)
	}
	return b, nil
}
