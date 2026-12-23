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
	Provider             string
	Enabled              bool
	Bucket               string
	Endpoint             string
	Region               string
	PathPrefix           string
	PublicBaseURL        string
	CDNBaseURL           string
	S3Preset             string
	PathStyle            bool
	CredentialConfigured bool
	LocationID           string
	Version              int32
	CreatedAt            time.Time
}

// UserOSSVersionMeta is the non-secret history record of one saved revision.
type UserOSSVersionMeta struct {
	Version    int32
	Provider   string
	Enabled    bool
	LocationID string
	CreatedAt  time.Time
}

// UserOSSSettingsView is the current effective masked config plus the revision
// history. Config is nil when the user never saved a setting.
type UserOSSSettingsView struct {
	Config  *UserOSSConfig
	History []UserOSSVersionMeta
}

// SaveUserOSSRequest is the user OSS save body. AccessKeyID/SecretAccessKey are
// the credentials to seal; leaving both empty preserves the sealed credential
// carried by the latest revision. SessionToken is an optional STS token.
type SaveUserOSSRequest struct {
	Provider        string
	Enabled         bool
	Bucket          string
	Endpoint        string
	Region          string
	PathPrefix      string
	PublicBaseURL   string
	CDNBaseURL      string
	S3Preset        string
	PathStyle       bool
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
}

// UserOSSTestResult is the connectivity self-check verdict of the saved config.
// Reason carries the stable machine-readable verdict (StorageProbeOK /
// StorageProbeCredentialsInvalid / ...); a backing-store failure surfaces as a
// classified error, not an OK=false result.
type UserOSSTestResult struct {
	OK       bool
	Message  string
	Reason   string
	TestedAt time.Time
}

// UserOSSSetting is the persisted append-only version row. Each save inserts a
// new row; existing rows are never updated or deleted. A resource bound to an
// older revision keeps resolving against that revision's snapshot.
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
