// Package internal holds the pure evaluation of the user OSS settings axis:
// provider vocabulary, completeness, placement digest and the write routing
// decision. No IO, no state, no sibling import.
package internal

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"bashart/backend/capability/assets/api"
)

// ValidProvider reports whether p is a recognized user OSS provider. local is
// a platform-side placement, never a user choice.
func ValidProvider(p string) bool {
	switch strings.TrimSpace(p) {
	case api.UserOSSProviderAliyun, api.UserOSSProviderTencent,
		api.UserOSSProviderQiniu, api.UserOSSProviderVolcengine, api.UserOSSProviderS3:
		return true
	default:
		return false
	}
}

// Complete reports whether an enabled placement carries every required fact.
// Credentials are sealed at rest; presence is the sealed token being non-empty.
// A missing fact fails closed instead of degrading to the platform placement.
func Complete(provider, bucket, endpoint, credentialsEnc string) bool {
	return ValidProvider(provider) &&
		strings.TrimSpace(bucket) != "" &&
		strings.TrimSpace(endpoint) != "" &&
		strings.TrimSpace(credentialsEnc) != ""
}

// PlacementDigest hashes the non-secret placement facts so an unchanged config
// reuses one location row while any fact change opens a new snapshot. The
// sealed credential never enters the digest.
func PlacementDigest(req api.SaveUserOSSRequest) string {
	h := sha256.New()
	fields := []string{
		strings.TrimSpace(req.Provider),
		strings.TrimSpace(req.Bucket),
		strings.TrimSpace(req.Endpoint),
		strings.TrimSpace(req.Region),
		strings.TrimSpace(req.PathPrefix),
		strings.TrimSpace(req.PublicBaseURL),
		strings.TrimSpace(req.CDNBaseURL),
		strings.TrimSpace(req.S3Preset),
		fmt.Sprint(req.PathStyle),
	}
	for _, f := range fields {
		h.Write([]byte(f))
		h.Write([]byte("\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// RouteInput carries the resolved facts the routing decision evaluates. The
// caller has already performed every lookup; this axis only decides.
type RouteInput struct {
	Setting     api.UserOSSSetting
	HasSetting  bool
	UserSnapshot api.LocationSnapshot
	UserOK      bool
	Platform    api.LocationSnapshot
	HasPlatform bool
	AllowUserS3 bool
}

// Decide selects the write route in the fixed order user OSS → platform → local.
// An enabled-but-incomplete user placement fails closed (ErrUserOSSIncomplete,
// no platform fallback); a gated-off user S3 setting is treated as unavailable
// and falls through to the platform route. A platform snapshot that is enabled
// but incomplete surfaces ErrPlatformOSSIncomplete; no platform snapshot at all
// routes to local.
func Decide(in RouteInput) (api.RouteDecision, error) {
	if in.HasSetting && in.Setting.Enabled {
		allowed := in.Setting.Provider != api.UserOSSProviderS3 || in.AllowUserS3
		if allowed && in.UserOK {
			if Complete(in.Setting.Provider, in.UserSnapshot.Bucket, in.UserSnapshot.Endpoint, in.UserSnapshot.Credentials) {
				return api.RouteDecision{Target: api.RouteTargetUserOSS, Snapshot: in.UserSnapshot}, nil
			}
			return api.RouteDecision{}, api.ErrUserOSSIncomplete
		}
		if !allowed {
			// Gated off: the user S3 setting is unavailable for new writes and
			// falls through to the platform route; it is not an error.
		} else {
			return api.RouteDecision{}, api.ErrUserOSSIncomplete
		}
	}

	if in.HasPlatform {
		if Complete(in.Platform.Provider, in.Platform.Bucket, in.Platform.Endpoint, in.Platform.Credentials) {
			return api.RouteDecision{Target: api.RouteTargetPlatform, Snapshot: in.Platform}, nil
		}
		return api.RouteDecision{}, api.ErrPlatformOSSIncomplete
	}
	return api.RouteDecision{Target: api.RouteTargetLocal}, nil
}

// Association binds a sealed credential to the user it protects; the same
// association must be supplied when opening the token.
func Association(userID string) string {
	return "user_oss_settings.credentials:" + strings.TrimSpace(userID)
}

// ToConfig projects a persisted revision onto the masked read model. The secret
// never leaves; only whether a credential is configured is reported. Snapshot
// facts fill the non-secret placement fields; a stale row with no resolvable
// snapshot degrades to zero facts rather than fabricating them. loc carries the
// bound snapshot's recorded test facts; a missing or untested row degrades to
// zero TestedAt/TestedDigest rather than fabricating a verdict.
func ToConfig(s api.UserOSSSetting, snap api.LocationSnapshot, loc api.StorageLocation) api.UserOSSConfig {
	return api.UserOSSConfig{
		Provider:             s.Provider,
		Enabled:              s.Enabled,
		Bucket:               snap.Bucket,
		Endpoint:             snap.Endpoint,
		PublicBaseURL:        snap.PublicBaseURL,
		CredentialConfigured: strings.TrimSpace(s.CredentialsEnc) != "",
		LocationID:           s.LocationID,
		Version:              s.Version,
		CreatedAt:            s.CreatedAt,
		TestedAt:             loc.TestedAt,
		TestedDigest:         loc.TestedDigest,
	}
}

// ToMeta projects a revision onto the non-secret history record.
func ToMeta(s api.UserOSSSetting) api.UserOSSVersionMeta {
	return api.UserOSSVersionMeta{
		Version:    s.Version,
		Provider:   s.Provider,
		Enabled:    s.Enabled,
		LocationID: s.LocationID,
		CreatedAt:  s.CreatedAt,
	}
}
