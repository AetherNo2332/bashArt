// axis: identity.api.profile | root: Profile

package api

import (
	"time"
)

// Profile is the self-service account projection. Avatar carries the normalized
// PNG only right after UpdateAvatar; storing the bytes is the surface adapter's job
// (identity owns validation, normalization and the versioned metadata).
type Profile struct {
	UserID        string `json:"user_id"`
	Username      string `json:"username"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	DisplayName   string `json:"display_name"`
	Role          string `json:"role"`
	Status        string `json:"status"`
	AvatarMode    string `json:"avatar_mode"`
	AvatarPreset  string `json:"avatar_preset"`
	AvatarVersion int64  `json:"avatar_version"`
	IsPromoter    bool   `json:"is_promoter"`
	// IdentityProvider names the bound federated provider when one exists; empty
	// means the account has no third-party binding.
	IdentityProvider string    `json:"identity_provider,omitempty"`
	Avatar           []byte    `json:"-"`
	CreatedAt        time.Time `json:"created_at"`
	LastLoginAt      time.Time `json:"last_login_at,omitempty"`
}
