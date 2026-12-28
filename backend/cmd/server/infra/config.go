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
// endpoint settings. Driver is "local" (default), "s3", "aliyun", "tencent",
// "volcengine" or "qiniu".
type StorageConfig struct {
	Driver     string
	Local      LocalConfig
	S3         S3Config
	Aliyun     AliyunConfig
	Tencent    TencentConfig
	Volcengine VolcengineConfig
	Qiniu      QiniuConfig
	// Delivery carries the read-exit policy resolved for the active placement.
	// It is a neutral fact set shared across drivers; infra recomputes no rule.
	Delivery Delivery
	// Tuning carries the operator-tunable transfer ceilings. The composition
	// root projects it from assets.policy; every zero field keeps the historical
	// driver behaviour.
	Tuning StorageTuning
}

// StorageTuning carries the object-store transfer ceilings that used to be
// hard-coded in this package. The values are projected by the composition root
// from assets.policy (transfer_timeout_seconds / error_body_kb /
// non_seekable_buffer_mb); this package never imports a capability, never reads
// a policy and never reads the environment — it receives resolved values.
//
// Every zero value reproduces today's behaviour, so an un-wired composition
// root keeps the current drivers unchanged.
type StorageTuning struct {
	// TransferTimeout bounds one driver HTTP round-trip. 0 leaves the client
	// without a timeout (today's behaviour).
	TransferTimeout time.Duration
	// MaxErrorBodyBytes caps the bytes retained from a non-2xx driver error
	// body. 0 keeps the internal 64 KiB ceiling.
	MaxErrorBodyBytes int64
	// MaxBufferedUploadBytes caps the memory buffered for one non-seekable S3
	// upload. 0 keeps DefaultS3MaxBufferedUploadSize.
	MaxBufferedUploadBytes int64
}

// LocalConfig describes the local-volume driver: the staging disk and the
// public origin used when no remote OSS is enabled. PublicBaseURL is the
// public root URL the browser fetches local objects from; it is required for
// the local driver. It must be an http/https root without credentials, query
// or fragment, and without an /api suffix.
type LocalConfig struct {
	PublicBaseURL string
}

// S3Config describes the S3-compatible object-store driver. Region defaults
// to us-east-1 when empty; Secure defaults to true. PathStyle is resolved by
// the preset/endpoint rule unless PathStyleExplicit records an operator override.
type S3Config struct {
	Endpoint        string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	// SessionToken is the optional temporary STS session token. Empty means a
	// long-term AK/SK pair; it is passed as the third static-V4 credential.
	SessionToken string
	// Preset selects the S3-compatible service: aws, r2, b2, rustfs or custom.
	// The preset supplies default region/endpoint/bucket-lookup style; custom
	// applies no preset default.
	Preset string
	Secure bool
	// PathStyle is the resolved bucket-lookup style. PathStyleExplicit marks it
	// as an explicit operator override; when false the preset/endpoint rule
	// selects the style.
	PathStyle         bool
	PathStyleExplicit bool
	// AllowedPrivateHosts are exact-match hostnames permitted on plain http://
	// endpoints in addition to loopback/private addresses.
	AllowedPrivateHosts []string
	// CDNBaseURL is the optional public CDN origin/base URL that fronts the
	// bucket. It mirrors the persisted storage.system cdn_base_url setting.
	CDNBaseURL string
}

// AliyunConfig describes the Alibaba Cloud OSS native V1-signature driver. It
// carries no SDK: the driver builds and signs OSS requests by hand.
type AliyunConfig struct {
	Endpoint        string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	CDNBaseURL      string
}

// TencentConfig describes the Tencent Cloud COS v5-signature driver. It
// carries no SDK: the driver builds and signs COS requests by hand.
type TencentConfig struct {
	Endpoint        string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	CDNBaseURL      string
}

// VolcengineConfig describes the Volcengine TOS driver. TOS reuses the SigV4
// S3-compatible path (minio-go); no TOS SDK is imported. TOS keeps long-term
// AK/SK only: the persisted config carries no session token and no path-style
// toggle — the driver forces virtual-hosted access and drops the session token
// at construction.
type VolcengineConfig struct {
	Endpoint        string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	CDNBaseURL      string
}

// QiniuConfig describes the Qiniu Kodo driver. Uploads use the hand-signed
// Kodo FormUploader token (standard library, no SDK); private reads use the
// Kodo private-domain v2 signature or the reused S3-compatible SigV4 path.
// Region is one of the accepted Kodo zones; Endpoint is an optional upload-host
// override, falling back to the zone's default upload host.
type QiniuConfig struct {
	Endpoint        string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	CDNBaseURL      string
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
// (default, go-redis client) or "memory" (in-process, no dial); the empty value is
// normalised to "redis" by LoadConfig and by Validate.
type RedisConfig struct {
	Driver       string
	Addr         string
	Username     string
	Password     string
	DB           int
	DialTimeout  time.Duration
	PoolSize     int
	MinIdleConns int
	KeyPrefix    string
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
	envStorageS3SessionToken     = "BASHART_STORAGE_S3_SESSION_TOKEN"
	envStorageS3Preset          = "BASHART_STORAGE_S3_PRESET"
	envStorageS3AllowedHosts    = "BASHART_STORAGE_S3_ALLOWED_PRIVATE_HOSTS"
	envStorageS3CDNBaseURL     = "BASHART_STORAGE_CDN_BASE_URL"
	envStorageAliyunEndpoint   = "BASHART_STORAGE_ALIYUN_ENDPOINT"
	envStorageAliyunBucket     = "BASHART_STORAGE_ALIYUN_BUCKET"
	envStorageAliyunAccessKey  = "BASHART_STORAGE_ALIYUN_ACCESS_KEY_ID"
	envStorageAliyunSecretKey  = "BASHART_STORAGE_ALIYUN_SECRET_ACCESS_KEY"
	envStorageAliyunCDNBaseURL = "BASHART_STORAGE_ALIYUN_CDN_BASE_URL"
	envStorageTencentEndpoint  = "BASHART_STORAGE_TENCENT_ENDPOINT"
	envStorageTencentRegion     = "BASHART_STORAGE_TENCENT_REGION"
	envStorageTencentBucket     = "BASHART_STORAGE_TENCENT_BUCKET"
	envStorageTencentAccessKey  = "BASHART_STORAGE_TENCENT_ACCESS_KEY_ID"
	envStorageTencentSecretKey  = "BASHART_STORAGE_TENCENT_SECRET_ACCESS_KEY"
	envStorageTencentCDNBaseURL = "BASHART_STORAGE_TENCENT_CDN_BASE_URL"
	envStorageVolcengineEndpoint   = "BASHART_STORAGE_VOLCENGINE_ENDPOINT"
	envStorageVolcengineRegion      = "BASHART_STORAGE_VOLCENGINE_REGION"
	envStorageVolcengineBucket      = "BASHART_STORAGE_VOLCENGINE_BUCKET"
	envStorageVolcengineAccessKey   = "BASHART_STORAGE_VOLCENGINE_ACCESS_KEY_ID"
	envStorageVolcengineSecretKey   = "BASHART_STORAGE_VOLCENGINE_SECRET_ACCESS_KEY"
	envStorageVolcengineCDNBaseURL  = "BASHART_STORAGE_VOLCENGINE_CDN_BASE_URL"
	envStorageQiniuEndpoint         = "BASHART_STORAGE_QINIU_ENDPOINT"
	envStorageQiniuRegion           = "BASHART_STORAGE_QINIU_REGION"
	envStorageQiniuBucket           = "BASHART_STORAGE_QINIU_BUCKET"
	envStorageQiniuAccessKey        = "BASHART_STORAGE_QINIU_ACCESS_KEY_ID"
	envStorageQiniuSecretKey        = "BASHART_STORAGE_QINIU_SECRET_ACCESS_KEY"
	envStorageQiniuCDNBaseURL       = "BASHART_STORAGE_QINIU_CDN_BASE_URL"
	envStorageLocalPublicBaseURL    = "BASHART_STORAGE_LOCAL_PUBLIC_BASE_URL"
	envStorageCDNAuthMode           = "BASHART_STORAGE_CDN_AUTH_MODE"
	envStorageRequireCDN            = "BASHART_STORAGE_REQUIRE_CDN"
	envStorageAllowPrivateProxy     = "BASHART_STORAGE_ALLOW_PRIVATE_PROXY"
	envCredentialKey                = "BASHART_CREDENTIAL_KEY"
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
	envStorageS3SessionToken,
	envStorageS3Preset,
	envStorageS3AllowedHosts,
	envStorageS3CDNBaseURL,
}

// aliyunEnvNames is the full BASHART_STORAGE_ALIYUN_* roster. A local driver
// must not have any of them set: a stray Aliyun variable on a local deployment
// would be silently ignored otherwise.
var aliyunEnvNames = []string{
	envStorageAliyunEndpoint,
	envStorageAliyunBucket,
	envStorageAliyunAccessKey,
	envStorageAliyunSecretKey,
	envStorageAliyunCDNBaseURL,
}

// tencentEnvNames is the full BASHART_STORAGE_TENCENT_* roster. A local driver
// must not have any of them set: a stray Tencent variable on a local
// deployment would be silently ignored otherwise.
var tencentEnvNames = []string{
	envStorageTencentEndpoint,
	envStorageTencentRegion,
	envStorageTencentBucket,
	envStorageTencentAccessKey,
	envStorageTencentSecretKey,
	envStorageTencentCDNBaseURL,
}

// volcengineEnvNames is the full BASHART_STORAGE_VOLCENGINE_* roster. A local
// driver must not have any of them set: a stray Volcengine variable on a local
// deployment would be silently ignored otherwise.
var volcengineEnvNames = []string{
	envStorageVolcengineEndpoint,
	envStorageVolcengineRegion,
	envStorageVolcengineBucket,
	envStorageVolcengineAccessKey,
	envStorageVolcengineSecretKey,
	envStorageVolcengineCDNBaseURL,
}

// qiniuEnvNames is the full BASHART_STORAGE_QINIU_* roster. A local driver must
// not have any of them set: a stray Qiniu variable on a local deployment would
// be silently ignored otherwise.
var qiniuEnvNames = []string{
	envStorageQiniuEndpoint,
	envStorageQiniuRegion,
	envStorageQiniuBucket,
	envStorageQiniuAccessKey,
	envStorageQiniuSecretKey,
	envStorageQiniuCDNBaseURL,
}

// localEnvNames is the BASHART_STORAGE_LOCAL_* roster. These variables belong
// to the local driver; the remote-driver rosters above are rejected on local.
var localEnvNames = []string{
	envStorageLocalPublicBaseURL,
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
			Driver:       valueOr(strings.TrimSpace(lookup("BASHART_REDIS_DRIVER")), "redis"),
			Addr:         lookup("BASHART_REDIS_ADDR"),
			Username:     strings.TrimSpace(lookup("BASHART_REDIS_USERNAME")),
			Password:     lookup("BASHART_REDIS_PASSWORD"),
			DialTimeout:  3 * time.Second,
			PoolSize:     10,
			MinIdleConns: 1,
			KeyPrefix:    valueOr(lookup("BASHART_REDIS_PREFIX"), "bashart:"),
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
	if raw := lookup("BASHART_REDIS_POOL_SIZE"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("%w: BASHART_REDIS_POOL_SIZE must be a positive integer", ErrInvalidConfig)
		}
		cfg.Redis.PoolSize = n
	}
	if raw := lookup("BASHART_REDIS_MIN_IDLE"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return Config{}, fmt.Errorf("%w: BASHART_REDIS_MIN_IDLE must be a non-negative integer", ErrInvalidConfig)
		}
		cfg.Redis.MinIdleConns = n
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
	case c.Redis.PoolSize <= 0:
		return fmt.Errorf("%w: Redis.PoolSize must be positive", ErrInvalidConfig)
	case c.Redis.MinIdleConns < 0:
		return fmt.Errorf("%w: Redis.MinIdleConns must be non-negative", ErrInvalidConfig)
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
	case "local", "s3", "aliyun", "tencent", "volcengine", "qiniu":
	default:
		return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_DRIVER %q must be local, s3, aliyun, tencent, volcengine or qiniu", ErrInvalidConfig, driver)
	}

	delivery, err := loadDeliveryConfig(lookup)
	if err != nil {
		return StorageConfig{}, err
	}

	if driver == "local" {
		for _, name := range append(append(append(append(append([]string{}, s3EnvNames...), aliyunEnvNames...), tencentEnvNames...), volcengineEnvNames...), qiniuEnvNames...) {
			if lookup(name) != "" {
				return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_DRIVER=local must not set %s", ErrInvalidConfig, name)
			}
		}
		base := strings.TrimSpace(lookup(envStorageLocalPublicBaseURL))
		if base != "" {
			normalized, err := ValidatePublicResourceBaseURL(base)
			if err != nil {
				return StorageConfig{}, err
			}
			base = normalized
		}
		return StorageConfig{Driver: "local", Local: LocalConfig{PublicBaseURL: base}, Delivery: delivery}, nil
	}

	if driver == "tencent" {
		cos := TencentConfig{
			Endpoint:        strings.TrimSpace(lookup(envStorageTencentEndpoint)),
			Region:          strings.TrimSpace(lookup(envStorageTencentRegion)),
			Bucket:          strings.TrimSpace(lookup(envStorageTencentBucket)),
			AccessKeyID:     strings.TrimSpace(lookup(envStorageTencentAccessKey)),
			SecretAccessKey: lookup(envStorageTencentSecretKey),
			CDNBaseURL:      strings.TrimSpace(lookup(envStorageTencentCDNBaseURL)),
		}
		switch {
		case cos.Endpoint == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_TENCENT_ENDPOINT is required for driver=tencent", ErrInvalidConfig)
		case cos.Bucket == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_TENCENT_BUCKET is required for driver=tencent", ErrInvalidConfig)
		case cos.AccessKeyID == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_TENCENT_ACCESS_KEY_ID is required for driver=tencent", ErrInvalidConfig)
		case cos.SecretAccessKey == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_TENCENT_SECRET_ACCESS_KEY is required for driver=tencent", ErrInvalidConfig)
		}
		return StorageConfig{Driver: "tencent", Tencent: cos, Delivery: delivery}, nil
	}

	if driver == "aliyun" {
		ali := AliyunConfig{
			Endpoint:        strings.TrimSpace(lookup(envStorageAliyunEndpoint)),
			Bucket:          strings.TrimSpace(lookup(envStorageAliyunBucket)),
			AccessKeyID:     strings.TrimSpace(lookup(envStorageAliyunAccessKey)),
			SecretAccessKey: lookup(envStorageAliyunSecretKey),
			CDNBaseURL:      strings.TrimSpace(lookup(envStorageAliyunCDNBaseURL)),
		}
		switch {
		case ali.Endpoint == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_ALIYUN_ENDPOINT is required for driver=aliyun", ErrInvalidConfig)
		case ali.Bucket == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_ALIYUN_BUCKET is required for driver=aliyun", ErrInvalidConfig)
		case ali.AccessKeyID == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_ALIYUN_ACCESS_KEY_ID is required for driver=aliyun", ErrInvalidConfig)
		case ali.SecretAccessKey == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_ALIYUN_SECRET_ACCESS_KEY is required for driver=aliyun", ErrInvalidConfig)
		}
		return StorageConfig{Driver: "aliyun", Aliyun: ali, Delivery: delivery}, nil
	}

	if driver == "volcengine" {
		vol := VolcengineConfig{
			Endpoint:        strings.TrimSpace(lookup(envStorageVolcengineEndpoint)),
			Region:          strings.TrimSpace(lookup(envStorageVolcengineRegion)),
			Bucket:          strings.TrimSpace(lookup(envStorageVolcengineBucket)),
			AccessKeyID:     strings.TrimSpace(lookup(envStorageVolcengineAccessKey)),
			SecretAccessKey: lookup(envStorageVolcengineSecretKey),
			CDNBaseURL:      strings.TrimSpace(lookup(envStorageVolcengineCDNBaseURL)),
		}
		switch {
		case vol.Endpoint == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_VOLCENGINE_ENDPOINT is required for driver=volcengine", ErrInvalidConfig)
		case vol.Bucket == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_VOLCENGINE_BUCKET is required for driver=volcengine", ErrInvalidConfig)
		case vol.AccessKeyID == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_VOLCENGINE_ACCESS_KEY_ID is required for driver=volcengine", ErrInvalidConfig)
		case vol.SecretAccessKey == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_VOLCENGINE_SECRET_ACCESS_KEY is required for driver=volcengine", ErrInvalidConfig)
		}
		// Normalize the official TOS endpoint to its S3-compatible domain and
		// derive the region from the host when unset; the factory re-validates
		// official-domain and region-consistency rules.
		vol = normalizeVolcengineTOSLocation(vol)
		if err := ValidateVolcengineTOSLocation(vol); err != nil {
			return StorageConfig{}, err
		}
		return StorageConfig{Driver: "volcengine", Volcengine: vol, Delivery: delivery}, nil
	}

	if driver == "qiniu" {
		qn := QiniuConfig{
			Endpoint:        strings.TrimSpace(lookup(envStorageQiniuEndpoint)),
			Region:          strings.TrimSpace(lookup(envStorageQiniuRegion)),
			Bucket:          strings.TrimSpace(lookup(envStorageQiniuBucket)),
			AccessKeyID:     strings.TrimSpace(lookup(envStorageQiniuAccessKey)),
			SecretAccessKey: lookup(envStorageQiniuSecretKey),
			CDNBaseURL:      strings.TrimSpace(lookup(envStorageQiniuCDNBaseURL)),
		}
		switch {
		case qn.AccessKeyID == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_QINIU_ACCESS_KEY_ID is required for driver=qiniu", ErrInvalidConfig)
		case qn.SecretAccessKey == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_QINIU_SECRET_ACCESS_KEY is required for driver=qiniu", ErrInvalidConfig)
		case qn.Bucket == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_QINIU_BUCKET is required for driver=qiniu", ErrInvalidConfig)
		case qn.Region == "":
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_QINIU_REGION is required for driver=qiniu", ErrInvalidConfig)
		case !QiniuRegionValid(qn.Region):
			return StorageConfig{}, fmt.Errorf("%w: BASHART_STORAGE_QINIU_REGION %q is not a recognized Kodo zone", ErrInvalidConfig, qn.Region)
		}
		return StorageConfig{Driver: "qiniu", Qiniu: qn, Delivery: delivery}, nil
	}

	s3 := S3Config{
		Endpoint:        strings.TrimSpace(lookup(envStorageS3Endpoint)),
		Bucket:          strings.TrimSpace(lookup(envStorageS3Bucket)),
		AccessKeyID:     strings.TrimSpace(lookup(envStorageS3AccessKeyID)),
		SecretAccessKey: lookup(envStorageS3SecretAccessKey),
		Region:          strings.TrimSpace(lookup(envStorageS3Region)),
		SessionToken:    strings.TrimSpace(lookup(envStorageS3SessionToken)),
		Preset:          strings.TrimSpace(lookup(envStorageS3Preset)),
		CDNBaseURL:      strings.TrimSpace(lookup(envStorageS3CDNBaseURL)),
		AllowedPrivateHosts: splitCommaEnv(lookup(envStorageS3AllowedHosts)),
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

	if rawPathStyle := strings.TrimSpace(lookup(envStorageS3PathStyle)); rawPathStyle != "" {
		pathStyle, err := strconv.ParseBool(rawPathStyle)
		if err != nil {
			return StorageConfig{}, fmt.Errorf("%w: %s must be a boolean", ErrInvalidConfig, envStorageS3PathStyle)
		}
		s3.PathStyle = pathStyle
		s3.PathStyleExplicit = true
	}

	normalized, err := resolveS3Config(s3)
	if err != nil {
		return StorageConfig{}, err
	}
	s3 = normalized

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
	if err := validateS3EndpointLocation(s3); err != nil {
		return StorageConfig{}, err
	}
	return StorageConfig{Driver: "s3", S3: s3, Delivery: delivery}, nil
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
		if cfg.S3.Endpoint != "" || cfg.S3.Bucket != "" || cfg.S3.AccessKeyID != "" || cfg.S3.SecretAccessKey != "" || cfg.S3.CDNBaseURL != "" ||
			cfg.Aliyun.Endpoint != "" || cfg.Aliyun.Bucket != "" || cfg.Aliyun.AccessKeyID != "" || cfg.Aliyun.SecretAccessKey != "" || cfg.Aliyun.CDNBaseURL != "" ||
			cfg.Tencent.Endpoint != "" || cfg.Tencent.Bucket != "" || cfg.Tencent.AccessKeyID != "" || cfg.Tencent.SecretAccessKey != "" || cfg.Tencent.CDNBaseURL != "" ||
			cfg.Volcengine.Endpoint != "" || cfg.Volcengine.Bucket != "" || cfg.Volcengine.AccessKeyID != "" || cfg.Volcengine.SecretAccessKey != "" || cfg.Volcengine.CDNBaseURL != "" ||
			cfg.Qiniu.Endpoint != "" || cfg.Qiniu.Region != "" || cfg.Qiniu.Bucket != "" || cfg.Qiniu.AccessKeyID != "" || cfg.Qiniu.SecretAccessKey != "" || cfg.Qiniu.CDNBaseURL != "" {
			return fmt.Errorf("%w: local driver must not configure S3/Aliyun/Tencent/Volcengine/Qiniu endpoint/bucket/credentials/CDN base URL", ErrInvalidConfig)
		}
		if cfg.Local.PublicBaseURL != "" {
			if _, err := ValidatePublicResourceBaseURL(cfg.Local.PublicBaseURL); err != nil {
				return err
			}
		}
		return nil
	case "s3":
		normalized, err := resolveS3Config(cfg.S3)
		if err != nil {
			return err
		}
		switch {
		case normalized.Endpoint == "":
			return fmt.Errorf("%w: S3.Endpoint is required for driver=s3", ErrInvalidConfig)
		case normalized.Bucket == "":
			return fmt.Errorf("%w: S3.Bucket is required for driver=s3", ErrInvalidConfig)
		case normalized.AccessKeyID == "":
			return fmt.Errorf("%w: S3.AccessKeyID is required for driver=s3", ErrInvalidConfig)
		case normalized.SecretAccessKey == "":
			return fmt.Errorf("%w: S3.SecretAccessKey is required for driver=s3", ErrInvalidConfig)
		}
		return validateS3EndpointLocation(normalized)
	case "aliyun":
		switch {
		case cfg.Aliyun.Endpoint == "":
			return fmt.Errorf("%w: Aliyun.Endpoint is required for driver=aliyun", ErrInvalidConfig)
		case cfg.Aliyun.Bucket == "":
			return fmt.Errorf("%w: Aliyun.Bucket is required for driver=aliyun", ErrInvalidConfig)
		case cfg.Aliyun.AccessKeyID == "":
			return fmt.Errorf("%w: Aliyun.AccessKeyID is required for driver=aliyun", ErrInvalidConfig)
		case cfg.Aliyun.SecretAccessKey == "":
			return fmt.Errorf("%w: Aliyun.SecretAccessKey is required for driver=aliyun", ErrInvalidConfig)
		}
		return nil
	case "tencent":
		switch {
		case cfg.Tencent.Endpoint == "":
			return fmt.Errorf("%w: Tencent.Endpoint is required for driver=tencent", ErrInvalidConfig)
		case cfg.Tencent.Bucket == "":
			return fmt.Errorf("%w: Tencent.Bucket is required for driver=tencent", ErrInvalidConfig)
		case cfg.Tencent.AccessKeyID == "":
			return fmt.Errorf("%w: Tencent.AccessKeyID is required for driver=tencent", ErrInvalidConfig)
		case cfg.Tencent.SecretAccessKey == "":
			return fmt.Errorf("%w: Tencent.SecretAccessKey is required for driver=tencent", ErrInvalidConfig)
		}
		return nil
	case "volcengine":
		switch {
		case cfg.Volcengine.Endpoint == "":
			return fmt.Errorf("%w: Volcengine.Endpoint is required for driver=volcengine", ErrInvalidConfig)
		case cfg.Volcengine.Bucket == "":
			return fmt.Errorf("%w: Volcengine.Bucket is required for driver=volcengine", ErrInvalidConfig)
		case cfg.Volcengine.AccessKeyID == "":
			return fmt.Errorf("%w: Volcengine.AccessKeyID is required for driver=volcengine", ErrInvalidConfig)
		case cfg.Volcengine.SecretAccessKey == "":
			return fmt.Errorf("%w: Volcengine.SecretAccessKey is required for driver=volcengine", ErrInvalidConfig)
		}
		return ValidateVolcengineTOSLocation(cfg.Volcengine)
	case "qiniu":
		switch {
		case cfg.Qiniu.AccessKeyID == "":
			return fmt.Errorf("%w: Qiniu.AccessKeyID is required for driver=qiniu", ErrInvalidConfig)
		case cfg.Qiniu.SecretAccessKey == "":
			return fmt.Errorf("%w: Qiniu.SecretAccessKey is required for driver=qiniu", ErrInvalidConfig)
		case cfg.Qiniu.Bucket == "":
			return fmt.Errorf("%w: Qiniu.Bucket is required for driver=qiniu", ErrInvalidConfig)
		case cfg.Qiniu.Region == "":
			return fmt.Errorf("%w: Qiniu.Region is required for driver=qiniu", ErrInvalidConfig)
		case !QiniuRegionValid(cfg.Qiniu.Region):
			return fmt.Errorf("%w: Qiniu.Region %q is not a recognized Kodo zone", ErrInvalidConfig, cfg.Qiniu.Region)
		}
		return nil
	default:
		return fmt.Errorf("%w: Storage.Driver %q must be local, s3, aliyun, tencent, volcengine or qiniu", ErrInvalidConfig, cfg.Driver)
	}
}

// splitCommaEnv splits a comma-separated host list, trimming spaces and
// dropping empty entries.
// loadDeliveryConfig reads the generic read-exit delivery switches. The auth
// mode must be "", public or qiniu; the two booleans default to false. These
// switches are bootstrap facts only: the persisted placement snapshot overrides
// them through the builders in main.go.
func loadDeliveryConfig(lookup func(string) string) (Delivery, error) {
	mode := strings.TrimSpace(lookup(envStorageCDNAuthMode))
	requireCDN, err := boolEnv(lookup, envStorageRequireCDN, false)
	if err != nil {
		return Delivery{}, err
	}
	allowProxy, err := boolEnv(lookup, envStorageAllowPrivateProxy, false)
	if err != nil {
		return Delivery{}, err
	}
	delivery := Delivery{CDNAuthMode: mode, RequireCDN: requireCDN, AllowPrivateProxy: allowProxy}
	if err := delivery.Validate(); err != nil {
		return Delivery{}, err
	}
	return delivery, nil
}

func splitCommaEnv(raw string) []string {
	parts := strings.Split(raw, ",")
	var out []string
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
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
