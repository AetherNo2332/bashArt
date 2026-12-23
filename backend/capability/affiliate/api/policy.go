// axis: affiliate.api.policy | root: Settings

package api

import (
	"context"
)

// Policy keys owned by this capability. They are registered in the
// policysettings catalogue by assembly/ and read through the injected Policy
// port; affiliate never grows its own configuration table.
const (
	// SettingKeyEnabled gates commission earning. Missing or malformed fails
	// closed to disabled.
	SettingKeyEnabled = "affiliate.enabled"
	// SettingKeyMode selects eligibility: "all" (every account may promote) or
	// "assigned" (only identity's is_promoter accounts may earn commission).
	SettingKeyMode = "affiliate.mode"
	// SettingKeyRateBPS is the default commission basis points used when a
	// promoter profile carries no per-promoter override.
	SettingKeyRateBPS = "affiliate.rate_bps"
)

// Setting mode vocabulary.
const (
	ModeAll      = "all"
	ModeAssigned = "assigned"
)

// Settings is the affiliate policy snapshot read from policysettings.
type Settings struct {
	Enabled bool   `json:"enabled"`
	Mode    string `json:"mode"`
	RateBPS int64  `json:"rate_bps"`
}

// SettingsReader exposes the policy snapshot.
type SettingsReader interface {
	Settings(ctx context.Context) (Settings, error)
}
