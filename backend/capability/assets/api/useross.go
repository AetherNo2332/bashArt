// axis: assets.api.user-oss | root: UserOSSConfig

package api

import (
	"time"
)

// The masked config, its revision history, the save body, the persisted revision
// row and the connectivity verdict are one invariant: one user's own OSS placement.

// User OSS provider vocabulary. local is a platform-side placement, never a
// user choice, and is absent from the user_oss_settings CHECK constraint.
const (
	UserOSSProviderAliyun     = "aliyun"
	UserOSSProviderTencent    = "tencent"
	UserOSSProviderQiniu      = "qiniu"
	UserOSSProviderVolcengine = "volcengine"
	UserOSSProviderS3         = "s3"
)

// UserOSSConfig is the masked read model of one user's own OSS setting. The
// secret access key never leaves the capability; only whether a credential is
// configured is reported.
type UserOSSConfig struct {
	Provider             string    `json:"provider"`
	Enabled              bool      `json:"enabled"`
	Bucket               string    `json:"bucket"`
	Endpoint             string    `json:"endpoint"`
	Region               string    `json:"region"`
	PathPrefix           string    `json:"path_prefix"`
	PublicBaseURL        string    `json:"public_base_url"`
	CDNBaseURL           string    `json:"cdn_base_url"`
	S3Preset             string    `json:"s3_preset"`
	PathStyle            bool      `json:"path_style"`
	CredentialConfigured bool      `json:"credential_configured"`
	LocationID           string    `json:"location_id"`
	Version              int32     `json:"version"`
	CreatedAt            time.Time `json:"created_at"`
	// TestedAt/TestedDigest carry the last successful connectivity test on the
	// bound snapshot; both stay zero/empty when the placement was never tested.
	TestedAt     time.Time `json:"tested_at"`
	TestedDigest string    `json:"tested_digest"`
}

// UserOSSVersionMeta is the non-secret history record of one saved revision.
type UserOSSVersionMeta struct {
	Version    int32     `json:"version"`
	Provider   string    `json:"provider"`
	Enabled    bool      `json:"enabled"`
	LocationID string    `json:"location_id"`
	CreatedAt  time.Time `json:"created_at"`
}

// UserOSSSettingsView is the current effective masked config plus the revision
// history. Config is nil when the user never saved a setting.
type UserOSSSettingsView struct {
	Config  *UserOSSConfig        `json:"config"`
	History []UserOSSVersionMeta `json:"history"`
	// AllowUserS3 reports whether the platform permits users to bind their own
	// S3-compatible placement. It is a read-only platform gate, not part of the
	// masked config: an absent or failing lookup projects closed (false) so the
	// S3 option is never released on an uncertain read. No credential or other
	// sensitive platform configuration travels with this boolean.
	AllowUserS3 bool `json:"allow_user_s3"`
}

// SaveUserOSSRequest is the user OSS save body. AccessKeyID/SecretAccessKey are
// the credentials to seal; leaving both empty preserves the sealed credential
// carried by the latest revision. SessionToken is an optional STS token.
type SaveUserOSSRequest struct {
	Provider        string `json:"provider"`
	Enabled         bool   `json:"enabled"`
	Bucket          string `json:"bucket"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	PathPrefix      string `json:"path_prefix"`
	PublicBaseURL   string `json:"public_base_url"`
	CDNBaseURL      string `json:"cdn_base_url"`
	S3Preset        string `json:"s3_preset"`
	PathStyle       bool   `json:"path_style"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	SessionToken    string `json:"session_token"`
}

// UserOSSTestResult is the connectivity self-check verdict of the saved config.
// Reason carries the stable machine-readable verdict (StorageProbeOK /
// StorageProbeCredentialsInvalid / ...); a backing-store failure surfaces as a
// classified error, not an OK=false result.
type UserOSSTestResult struct {
	OK       bool      `json:"ok"`
	Message  string    `json:"message"`
	Reason   string    `json:"reason"`
	TestedAt time.Time `json:"tested_at"`
	// Digest is the SHA-256 hex of the probe sample, aligned with the platform
	// StorageProbeResult.Digest semantics; empty when the probe could not run.
	Digest string `json:"digest"`
}

// UserOSSSetting is the persisted append-only version row. Each save inserts a
// new row; existing rows are never updated or deleted. A resource bound to an
// older revision keeps resolving against that revision's snapshot.
// seam: assets/user-oss / 仅追加版本行投影，不出 wire
type UserOSSSetting struct {
	ID             string
	UserID         string
	Version        int32
	Provider       string
	Enabled        bool
	LocationID     string
	CredentialsEnc string
	CreatedAt      time.Time
}
