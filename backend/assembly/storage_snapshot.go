package assembly

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	policysettingsapi "bashart/backend/capability/policysettings/api"
)

// PlatformStorageSnapshot is the assembly-side projection of the persisted
// platform storage runtime (the storage.system row). It is the neutral fact
// set handed to the shell-supplied active-backend builder; assembly owns no
// driver rule. Plaintext secrets ride here only on the wiring side, never on
// an admin read axis.
type PlatformStorageSnapshot struct {
	Driver            string
	Bucket            string
	Endpoint          string
	Region            string
	PathPrefix        string
	PublicBaseURL     string
	CDNBaseURL        string
	CDNAuthMode       string
	AccessKeyID       string
	AccessKeySecret   string
	SessionToken      string
	S3Preset          string
	RequireCDN        bool
	AllowPrivateProxy bool
	PathStyle         bool
}

// PlacementDriverConfig is the decoded fact set the per-location backend
// builder turns into one driver. Credentials arrive already decrypted by the
// assembly factory; the shell builder must not open a sealed token itself.
type PlacementDriverConfig struct {
	Provider          string
	Bucket            string
	Endpoint          string
	Region            string
	PathPrefix        string
	PublicBaseURL     string
	CDNBaseURL        string
	CDNAuthMode       string
	RequireCDN        bool
	AllowPrivateProxy bool
	AccessKeyID       string
	AccessKeySecret   string
	SessionToken      string
	S3Preset          string
	PathStyle         bool
}

// projectPlatformRuntime projects the policysettings runtime onto the neutral
// snapshot. The secret fields stay plaintext for wiring only; the projection
// never travels through a generic JSON response.
func projectPlatformRuntime(rt policysettingsapi.PlatformStorageRuntime) PlatformStorageSnapshot {
	return PlatformStorageSnapshot{
		Driver:            rt.Driver,
		Bucket:            rt.Bucket,
		Endpoint:          rt.Endpoint,
		Region:            rt.Region,
		PathPrefix:        rt.PathPrefix,
		PublicBaseURL:     rt.PublicBaseURL,
		CDNBaseURL:        rt.CDNBaseURL,
		CDNAuthMode:       rt.CDNAuthMode,
		AccessKeyID:       rt.AccessKeyID,
		AccessKeySecret:   rt.AccessKeySecretPlain,
		SessionToken:      rt.SessionTokenPlain,
		S3Preset:          rt.S3Preset,
		RequireCDN:        rt.RequireCDN,
		AllowPrivateProxy: rt.AllowPrivateProxy,
		PathStyle:         rt.PathStyle,
	}
}

// platformLocationDigest fingerprints the non-secret placement facts plus the
// access-key id. Secrets are excluded: a re-seal of the same credential must
// not open a second snapshot row. The digest identifies one persisted
// configuration across restarts and rotations.
func platformLocationDigest(rt policysettingsapi.PlatformStorageRuntime) string {
	facts := map[string]any{
		"driver":              rt.Driver,
		"bucket":              rt.Bucket,
		"endpoint":            rt.Endpoint,
		"region":              rt.Region,
		"path_prefix":         rt.PathPrefix,
		"public_base_url":     rt.PublicBaseURL,
		"cdn_base_url":        rt.CDNBaseURL,
		"cdn_auth_mode":       rt.CDNAuthMode,
		"require_cdn":         rt.RequireCDN,
		"allow_private_proxy": rt.AllowPrivateProxy,
		"path_style":          rt.PathStyle,
		"s3_preset":           rt.S3Preset,
		"access_key_id":       rt.AccessKeyID,
	}
	body, _ := json.Marshal(facts)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// locationCredentialsDoc is the sealed credential copy carried in a placement
// snapshot's value_json. One seal wraps the access-key id, the long-lived
// secret and the optional session token; the snapshot row itself never stores
// plaintext. The access-key id rides inside the sealed copy because the assets
// snapshot DTO exposes only non-secret placement facts.
type locationCredentialsDoc struct {
	AccessKeyID     string `json:"access_key_id,omitempty"`
	AccessKeySecret string `json:"access_key_secret,omitempty"`
	SessionToken    string `json:"session_token,omitempty"`
}

// sealLocationCredentials seals the placement credential copy under the
// location-scoped association. An empty credential pair (local driver) stores
// an empty credentials field instead of a sealed empty document.
func sealLocationCredentials(codec *storageCodec, locationID, accessKeyID, secret, token string) (string, error) {
	if codec == nil {
		return "", fmt.Errorf("%w: credential codec is not configured", policysettingsapi.ErrStoreUnavailable)
	}
	if strings.TrimSpace(accessKeyID) == "" && strings.TrimSpace(secret) == "" && strings.TrimSpace(token) == "" {
		return "", nil
	}
	doc := locationCredentialsDoc{AccessKeyID: accessKeyID, AccessKeySecret: secret, SessionToken: token}
	body, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	return codec.Seal(associationLocation(locationID), string(body))
}

// openLocationCredentials opens and decodes the placement credential copy.
// A missing codec, an empty sealed token or an undecodable document fails
// closed: the resolver never falls back to another provider's credentials.
func openLocationCredentials(codec *storageCodec, locationID, sealed string) (locationCredentialsDoc, error) {
	if strings.TrimSpace(sealed) == "" {
		return locationCredentialsDoc{}, nil
	}
	if codec == nil {
		return locationCredentialsDoc{}, fmt.Errorf("%w: sealed location credential cannot be opened without codec", policysettingsapi.ErrStoreUnavailable)
	}
	plain, err := codec.Open(associationLocation(locationID), sealed)
	if err != nil {
		return locationCredentialsDoc{}, err
	}
	var doc locationCredentialsDoc
	if err := json.Unmarshal([]byte(plain), &doc); err != nil {
		return locationCredentialsDoc{}, fmt.Errorf("location credential copy is not a valid sealed document: %w", err)
	}
	return doc, nil
}
