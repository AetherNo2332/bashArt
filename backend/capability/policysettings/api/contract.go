// Package api is the only public surface of capability/policysettings: the
// dynamic strategy and limit centre of the system. Every switch that used to be
// an os.Getenv probe or a hand-rolled feature_flags table is one row of
// system_settings, read through this contract.
//
// The contract is deliberately three operations wide: one key read, one key
// write, one multi-key read. There is no cache, no local file and no process
// environment in it, because none of those can be seen by a second instance —
// the table is the authority.
package api

import (
	"context"
	"encoding/json"
	"time"
)

// Store is the whole outward contract of the capability.
type Store interface {
	// Get returns one setting. ok=false means the key has no row yet: an absence
	// is data, not a failure.
	Get(ctx context.Context, key string) (Setting, bool, error)
	// Set validates one raw JSON value against the key's definition and stores
	// it only when the row is still at expectedRevision (0 means "create only").
	// It returns the stored row with its new revision; a stale or missing
	// revision is ErrRevisionConflict.
	Set(ctx context.Context, actorID, key string, rawJSON json.RawMessage, expectedRevision int64) (Setting, error)
	// Snapshot reads several keys in one round trip.
	Snapshot(ctx context.Context, keys []string) (Snapshot, error)
}

// Setting is one system_settings row with its JSON left undecoded. Decoding is
// the typed readers' job, so one malformed row cannot poison a whole snapshot.
type Setting struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedBy string          `json:"updated_by"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
	// Revision is the optimistic concurrency token. It starts at 1 and grows by
	// one on every successful Set; the caller sends back the revision it read.
	Revision int64 `json:"revision"`
}

// Snapshot is the frozen multi-key read. Values holds the raw JSON of every
// requested key that actually has a row; a requested key missing from Values is
// a configuration hole, and the typed readers fail closed on it instead of
// handing back a zero value (false / 0 / nil).
type Snapshot struct {
	Values map[string]json.RawMessage `json:"values"`
}

// MaxSnapshotKeys caps one multi-key read: an admin endpoint must not be able to
// turn a single request into an unbounded IN(...) list.
const MaxSnapshotKeys = 64

// KeySpec is one entry of the immutable key catalogue a Module is built with:
// the key shape, the value kind (and validator), and the optional seed default.
// The built-in catalogue belongs to the capability; any other key, including a
// product switch owned by a slice, is passed through Deps.Keys at construction
// time. There is no runtime registration.
type KeySpec struct {
	// Key is the exact setting key. When Prefix is true it is the namespace
	// prefix (for example "storage.setting.").
	Key string
	// Prefix marks a built-in namespaced family. Custom entries may not set it.
	Prefix bool
	// Kind selects the built-in value validator: "bool", "strings", "int",
	// "json" or "storage".
	Kind string
	// Owner names the capability or module the key belongs to. Optional: an
	// empty value means no owner was declared. It is read-only metadata for the
	// admin key catalogue and never affects validation.
	Owner string
	// Default, when non-nil, is seeded by SeedDefaults and must itself pass the
	// spec's validation. nil means "no default; do not seed".
	Default json.RawMessage
	// Validate is an optional additional value gate; the built-in Kind validator
	// still runs first.
	Validate func(json.RawMessage) error
}

// The dynamic switch keys consumers reference by name: a rename is a compile
// error rather than a silently missing row. A key marked as supplied through
// Deps.Keys is not in the built-in catalogue; the composition root must register
// its KeySpec at construction, and only that KeySpec's Default (if any) makes
// the key seedable. The capability itself promises no seed default for such a
// key.
const (
	// KeyAutoRefundEnabled gates automatic refunds on failed orders.
	KeyAutoRefundEnabled = "auto_refund_enabled"
	// KeyEmailDomainWhitelist is the JSON array of domains allowed to register.
	KeyEmailDomainWhitelist = "email_domain_whitelist"
	// KeyAllowUserS3 gates user-owned object storage.
	KeyAllowUserS3 = "allow_user_s3"
	// KeySMSEmailRegistration gates SMS/email self-registration.
	KeySMSEmailRegistration = "sms_email_registration"
	// KeyWorkbenchEnabled gates the S2 workbench surface.
	KeyWorkbenchEnabled = "workbench.enabled"
	// KeyWorkbenchImageEnabled gates image generation in the S2 workbench. It is
	// supplied through Deps.Keys by the composition root, not built into the
	// capability; a missing or malformed row fails closed in the consumer.
	KeyWorkbenchImageEnabled = "workbench.image.enabled"
	// KeyWorkbenchVideoEnabled gates video generation in the S2 workbench. It is
	// supplied through Deps.Keys by the composition root, not built into the
	// capability; a missing or malformed row fails closed in the consumer.
	KeyWorkbenchVideoEnabled = "workbench.video.enabled"
	// KeyTaskExecutionTimeoutSeconds bounds one task execution. It is supplied
	// through Deps.Keys by the composition root, not built into the capability;
	// the consumer owns its value and fails closed when the row is absent.
	KeyTaskExecutionTimeoutSeconds = "task.execution_timeout_seconds"
	// KeyTaskMaxConcurrency caps concurrent task execution. It is supplied
	// through Deps.Keys by the composition root, not built into the capability;
	// the consumer fails closed when the row is absent or malformed.
	KeyTaskMaxConcurrency = "task.max_concurrency"
	// KeyRuntimePolicy is the composite runtime budget policy (resource /
	// storage / task / request groups). It is a built-in catalogue key: the
	// row is seeded with the four empty groups so the admin form always reads
	// and saves a structurally valid value; consumers still fall back to their
	// own defaults for absent or corrupt rows.
	KeyRuntimePolicy = "runtime_policy"
	// KeyFeatureAvailability is the composite set of user-facing surface
	// switches. The public read axis projects only its availability booleans.
	KeyFeatureAvailability = "feature_availability"
	// KeyDrawingEngine selects the default canvas editor engine.
	KeyDrawingEngine = "drawing_engine"
	// KeyResponseInterception holds the response-text replacement rules.
	KeyResponseInterception = "response_interception"
	// KeyRequireEmailOnRegister gates whether self-registration requires an email
	// address on the account.
	KeyRequireEmailOnRegister = "require_email_on_register"
	// KeyVerificationCodeEnabled is the single authority for whether the
	// verification-code system is used on registration: false (the default)
	// means no verification code is required or issued for registration; true
	// requires a verify_email code. It projects to
	// RegistrationPolicy.RequireVerification.
	KeyVerificationCodeEnabled = "verification_code_enabled"
	// KeyLoginMode selects how the login entry opens: "modal" or "page".
	KeyLoginMode = "login_mode"
	// KeyAgreementTitle is the registration agreement title.
	KeyAgreementTitle = "agreement_title"
	// KeyAgreementContent is the registration agreement body.
	KeyAgreementContent = "agreement_content"
	// KeyLinuxDOEnabled gates the Linux.do federated login choice.
	KeyLinuxDOEnabled = "linuxdo_enabled"
	// KeyLinuxDOConfig holds the Linux.do connection and field-mapping config as one
	// JSON row. The client secret is stored here but never returned by the public
	// snapshot or the admin HTTP read: the admin read projects only
	// "has_client_secret", and a save that omits the secret keeps the stored one.
	KeyLinuxDOConfig = "linuxdo_oauth"
	// KeySiteAppearance holds the whole branded appearance package as one JSON
	// object (brand identity, login media, SEO, footer and ICP). The public read
	// axis projects only the safe public fields; no internal-only setting lives
	// in this key.
	KeySiteAppearance = "site_appearance"
	// KeyStorageQuotaPolicy holds the capacity policy document: base capacity,
	// grace window, daily/upload limits, plan tiers and per-user overrides. The
	// typed reader serves the built-in default when the row is absent; the
	// document is range/identifier/uniqueness validated before it is persisted.
	KeyStorageQuotaPolicy = "storage.quota_policy"
)

// LoginMode constants accepted by the KeyLoginMode key.
const (
	LoginModeModal = "modal"
	LoginModePage  = "page"
)

// RegistrationPolicy is the fail-closed projection of the access registration
// facts owned by this capability. Every field is a policy fact read from the
// KV; an unset or malformed row fails closed instead of projecting a zero value.
type RegistrationPolicy struct {
	RequireEmail        bool
	RequireVerification bool
	LoginMode           string
	AgreementTitle      string
	AgreementContent    string
	LinuxDOEnabled      bool
}

// LinuxDOConfig is the administrator-safe projection of the Linux.do connection.
// ClientSecret never leaves this capability: the snapshot reports only whether a
// secret is configured.
type LinuxDOConfig struct {
	ClientAuthMethod string
	ClientID         string
	HasClientSecret  bool
	AuthorizationURL string
	TokenURL         string
	UserInfoURL      string
	RedirectURL      string
	Scopes           string
	SubjectField     string
	UsernameField    string
	DisplayNameField string
	EmailField       string
	AvatarField      string
}

// LinuxDOConnection is the runtime view of the Linux.do connection: the same
// fields as LinuxDOConfig plus the stored client secret, which the identity
// capability needs to authenticate at the token endpoint. The secret is
// json:"-" so generic JSON encoding drops it. This value is only handed to the
// composition root for runtime wiring; the administrator read axis never
// returns it and uses LinuxDOConfig (has_client_secret) instead.
type LinuxDOConnection struct {
	LinuxDOConfig
	ClientSecret string `json:"-"`
}

// Platform storage drivers accepted by the storage.system configuration. The
// local driver serves the local volume; the other five map to the object-storage
// providers wired in the infrastructure layer.
const (
	DriverLocal      = "local"
	DriverAliyun     = "aliyun"
	DriverTencent    = "tencent"
	DriverQiniu      = "qiniu"
	DriverVolcengine = "volcengine"
	DriverS3         = "s3"
)

// CDN authentication modes accepted on a platform storage configuration.
const (
	CDNAuthPublic = "public"
	CDNAuthQiniu  = "qiniu"
)

// S3-compatible presets accepted on the s3 driver.
const (
	PresetAWS    = "aws"
	PresetR2     = "r2"
	PresetB2     = "b2"
	PresetRustFS = "rustfs"
	PresetCustom = "custom"
)

// Storage probe verdict reasons carried by the admin self-check response. The
// tokens mirror the assets capability's self-check vocabulary so the admin
// surface and the runtime probe report the same stable wire values.
const (
	StorageProbeOK               = "ok"
	StorageProbeReadBackMismatch = "read_back_mismatch"
	StorageProbeSkipped          = "skipped"
)

// ProviderCredentials is one archived provider's sealed credentials. AccessKeyID
// is non-sensitive; AccessKeySecret and SessionToken are enc:v1: sealed tokens
// at rest, never plaintext.
type ProviderCredentials struct {
	AccessKeyID     string `json:"access_key_id,omitempty"`
	AccessKeySecret string `json:"access_key_secret,omitempty"`
	SessionToken    string `json:"session_token,omitempty"`
}

// PlatformStorageConfig is the persisted at-rest shape of the storage.system
// row. Secrets are sealed tokens; a plaintext secret never reaches the table.
// The legacy {bucket, endpoint, cdn_base_url} shape decodes into this struct
// with Driver empty, so older rows keep reading.
type PlatformStorageConfig struct {
	Driver              string                         `json:"driver,omitempty"`
	Bucket              string                         `json:"bucket,omitempty"`
	Endpoint            string                         `json:"endpoint,omitempty"`
	Region              string                         `json:"region,omitempty"`
	PathPrefix          string                         `json:"path_prefix,omitempty"`
	PublicBaseURL       string                         `json:"public_base_url,omitempty"`
	CDNBaseURL          string                         `json:"cdn_base_url,omitempty"`
	CDNAuthMode         string                         `json:"cdn_auth_mode,omitempty"`
	RequireCDN          bool                           `json:"require_cdn,omitempty"`
	AllowPrivateProxy   bool                           `json:"allow_private_proxy,omitempty"`
	PathStyle           bool                           `json:"path_style,omitempty"`
	S3Preset            string                         `json:"s3_preset,omitempty"`
	AccessKeyID         string                         `json:"access_key_id,omitempty"`
	AccessKeySecret     string                         `json:"access_key_secret,omitempty"`
	SessionToken        string                         `json:"session_token,omitempty"`
	ArchivedCredentials map[string]ProviderCredentials `json:"archived_credentials,omitempty"`
	TestedDigest        string                         `json:"tested_digest,omitempty"`
	TestedAt            string                         `json:"tested_at,omitempty"`
	UpdatedAt           string                         `json:"updated_at,omitempty"`
	UpdatedBy           string                         `json:"updated_by,omitempty"`
}

// PlatformStorageConfigInput is the administrator submission. A blank secret
// keeps the stored sealed credential; a non-empty plaintext secret is sealed
// by the injected codec before persistence.
type PlatformStorageConfigInput struct {
	Driver            string `json:"driver,omitempty"`
	Bucket            string `json:"bucket,omitempty"`
	Endpoint          string `json:"endpoint,omitempty"`
	Region            string `json:"region,omitempty"`
	PathPrefix        string `json:"path_prefix,omitempty"`
	PublicBaseURL     string `json:"public_base_url,omitempty"`
	CDNBaseURL        string `json:"cdn_base_url,omitempty"`
	CDNAuthMode       string `json:"cdn_auth_mode,omitempty"`
	RequireCDN        bool   `json:"require_cdn,omitempty"`
	AllowPrivateProxy bool   `json:"allow_private_proxy,omitempty"`
	PathStyle         bool   `json:"path_style,omitempty"`
	S3Preset          string `json:"s3_preset,omitempty"`
	AccessKeyID       string `json:"access_key_id,omitempty"`
	AccessKeySecret   string `json:"access_key_secret,omitempty"`
	SessionToken      string `json:"session_token,omitempty"`
}

// MaskedPlatformStorageConfig is the admin-page projection: no secret material,
// only whether a credential is configured. It is the read axis the HTTP surface
// may echo back; the runtime view stays on the wiring side.
type MaskedPlatformStorageConfig struct {
	Driver             string `json:"driver,omitempty"`
	Bucket             string `json:"bucket,omitempty"`
	Endpoint           string `json:"endpoint,omitempty"`
	Region             string `json:"region,omitempty"`
	PathPrefix         string `json:"path_prefix,omitempty"`
	PublicBaseURL      string `json:"public_base_url,omitempty"`
	CDNBaseURL         string `json:"cdn_base_url,omitempty"`
	CDNAuthMode        string `json:"cdn_auth_mode,omitempty"`
	RequireCDN         bool   `json:"require_cdn,omitempty"`
	AllowPrivateProxy  bool   `json:"allow_private_proxy,omitempty"`
	PathStyle          bool   `json:"path_style,omitempty"`
	S3Preset           string `json:"s3_preset,omitempty"`
	HasAccessKeySecret bool   `json:"has_access_key_secret"`
	HasSessionToken    bool   `json:"has_session_token"`
	TestedDigest       string `json:"tested_digest,omitempty"`
	TestedAt           string `json:"tested_at,omitempty"`
	Revision           int64  `json:"revision"`
	UpdatedBy          string `json:"updated_by,omitempty"`
	UpdatedAt          string `json:"updated_at,omitempty"`
}

// PlatformStorageRuntime is the composition-root view: the decrypted active
// credentials, handed only to wiring. It never travels through generic JSON on
// the admin read axis; the plaintext fields carry json:"-".
type PlatformStorageRuntime struct {
	PlatformStorageConfig
	AccessKeySecretPlain string `json:"-"`
	SessionTokenPlain    string `json:"-"`
}

// PublicAppearance is the public-safe projection of the site_appearance value.
// It carries only fields an anonymous visitor may read: brand identity, login
// media references, SEO, footer and ICP. Administrative-only secrets and
// internal toggles are never projected onto this DTO.
type PublicAppearance struct {
	BrandName        string `json:"brand_name,omitempty"`
	LoginTitle       string `json:"login_title,omitempty"`
	LoginDescription string `json:"login_description,omitempty"`
	LogoLight        string `json:"logo_light,omitempty"`
	LogoDark         string `json:"logo_dark,omitempty"`
	LoginVideo       string `json:"login_video,omitempty"`
	LoginPoster      string `json:"login_poster,omitempty"`
	LoginAutoplay    bool   `json:"login_autoplay"`
	SeoTitle         string `json:"seo_title,omitempty"`
	SeoDescription   string `json:"seo_description,omitempty"`
	SeoKeywords      string `json:"seo_keywords,omitempty"`
	FooterCopyright  string `json:"footer_copyright,omitempty"`
	IcpEnabled       bool   `json:"icp_enabled"`
	IcpNumber        string `json:"icp_number,omitempty"`
	PurchaseLink     string `json:"purchase_link,omitempty"`
}

// QuotaPlanCapacity is one plan tier in the capacity policy: the plan code
// maps to a base capacity for accounts whose resolved plan matches.
type QuotaPlanCapacity struct {
	PlanCode  string `json:"plan_code"`
	BaseBytes int64  `json:"base_bytes"`
}

// QuotaUserOverride is a per-account capacity override. BaseBytes replaces the
// plan/default base when set; MaxBytes tightens the effective ceiling when set.
// Both are optional pointers so an unset field can be told apart from a
// deliberate zero.
type QuotaUserOverride struct {
	UserID    string `json:"user_id"`
	BaseBytes *int64 `json:"base_bytes,omitempty"`
	MaxBytes  *int64 `json:"max_bytes,omitempty"`
}

// StorageQuotaPolicy is the administrator-configurable capacity policy document.
// Resolution order for one account's base capacity is: per-user override →
// plan tier → DefaultBaseBytes. Effective capacity is min(MaxUserBytes, base +
// Σ active grants, per-user MaxBytes override). Zero/negative leaves are filled
// from the built-in defaults on read; the document is validated before it is
// persisted. This DTO mirrors the storagequota policy contract one field to
// one; assembly maps between the two (the capability does not import its peer).
type StorageQuotaPolicy struct {
	DefaultBaseBytes int64               `json:"default_base_bytes"`
	GracePeriodDays  int                 `json:"grace_period_days"`
	DailyUploadBytes int64               `json:"daily_upload_bytes"`
	MaxUploadBytes   int64               `json:"max_upload_bytes"`
	MaxUserBytes     int64               `json:"max_user_bytes"`
	Plans            []QuotaPlanCapacity `json:"plans,omitempty"`
	Overrides        []QuotaUserOverride `json:"overrides,omitempty"`
}
