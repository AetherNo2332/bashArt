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
	Snapshot(ctx context.Context, keys []string) (PolicysettingsSnapshot, error)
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

// PolicysettingsSnapshot is the frozen multi-key read. Values holds the raw JSON
// of every requested key that actually has a row; a requested key missing from
// Values is a configuration hole, and the typed readers fail closed on it instead
// of handing back a zero value (false / 0 / nil).
type PolicysettingsSnapshot struct {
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
// seam: policysettings / 装配期键目录声明（含 Validator 函数字段），不出 wire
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
	// KeyFeatureAvailability is the composite set of user-facing surface
	// switches. The public read axis projects only its availability booleans.
	KeyFeatureAvailability = "feature_availability"
	// KeyDrawingEngine selects the default canvas editor engine.
	KeyDrawingEngine = "drawing_engine"
	// KeyResponseInterception holds the response-text replacement rules.
	KeyResponseInterception = "response_interception"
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
)

// LinuxDOConfig is the administrator-safe projection of the Linux.do connection.
// ClientSecret never leaves this capability: the snapshot reports only whether a
// secret is configured.
// seam: policysettings / 管理员安全投影，管理面 wire 走独立视图族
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
// tsdeclgen:vocab: platformStorageDrivers
const (
	DriverLocal      = "local"
	DriverAliyun     = "aliyun"
	DriverTencent    = "tencent"
	DriverQiniu      = "qiniu"
	DriverVolcengine = "volcengine"
	DriverS3         = "s3"
)

// CDN authentication modes accepted on a platform storage configuration.
// tsdeclgen:vocab: cdnAuthModes
const (
	CDNAuthPublic = "public"
	CDNAuthQiniu  = "qiniu"
)

// S3-compatible presets accepted on the s3 driver.
// tsdeclgen:vocab: s3Presets
const (
	PresetAWS    = "aws"
	PresetR2     = "r2"
	PresetB2     = "b2"
	PresetRustFS = "rustfs"
	PresetCustom = "custom"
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
// seam: policysettings / 装配期探针运行时接线视图（含明文凭证），不出 wire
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
	BrandName        string                       `json:"brand_name,omitempty"`
	LoginTitle       string                       `json:"login_title,omitempty"`
	LoginDescription string                       `json:"login_description,omitempty"`
	LogoLight        string                       `json:"logo_light,omitempty"`
	LogoDark         string                       `json:"logo_dark,omitempty"`
	LoginVideo       string                       `json:"login_video,omitempty"`
	LoginPoster      string                       `json:"login_poster,omitempty"`
	LoginAutoplay    bool                         `json:"login_autoplay"`
	SeoTitle         string                       `json:"seo_title,omitempty"`
	SeoDescription   string                       `json:"seo_description,omitempty"`
	SeoKeywords      string                       `json:"seo_keywords,omitempty"`
	FooterCopyright  string                       `json:"footer_copyright,omitempty"`
	IcpEnabled       bool                         `json:"icp_enabled"`
	IcpNumber        string                       `json:"icp_number,omitempty"`
	PurchaseLink     string                       `json:"purchase_link,omitempty"`
	Updates          AppearanceUpdateAnnouncement `json:"updates,omitempty"`
}

// AppearanceUpdateAnnouncement is the versioned release-notes package an admin
// edits under the site appearance axis. It carries no read-mark, severity or
// pin state: the announcements capability owns the system-notification read
// lifecycle, and this structure never joins that axis.
type AppearanceUpdateAnnouncement struct {
	Enabled        bool                      `json:"enabled"`
	CurrentVersion string                    `json:"current_version,omitempty"`
	Releases       []AppearanceUpdateRelease `json:"releases,omitempty"`
}

// AppearanceUpdateRelease is one versioned entry in the release-notes package.
// The slice order is the display order; there is no separate sort key.
type AppearanceUpdateRelease struct {
	ID      string                  `json:"id,omitempty"`
	Version string                  `json:"version,omitempty"`
	Title   string                  `json:"title,omitempty"`
	Date    string                  `json:"date,omitempty"`
	Blocks  []AppearanceUpdateBlock `json:"blocks,omitempty"`
}

// AppearanceUpdateBlock is one text, image or video block of a release note.
// Image and video blocks reference a media URL; text blocks carry the body
// copy. The asset reference lifecycle belongs to the assets capability; this
// DTO keeps the appearance URL-string model used by the other media fields.
// The closed block type and layout vocabularies are enforced by the validator
// and are not re-exported as api/ constants.
type AppearanceUpdateBlock struct {
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Text     string `json:"text,omitempty"`
	MediaURL string `json:"media_url,omitempty"`
	Caption  string `json:"caption,omitempty"`
	Layout   string `json:"layout,omitempty"`
}
