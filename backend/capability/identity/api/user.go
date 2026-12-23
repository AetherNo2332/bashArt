// axis: identity.api.user | root: User

package api

import (
	"time"
)

// User is one account row.
type User struct {
	ID              string    `json:"id"`
	Username        string    `json:"username"`
	Email           string    `json:"email"`
	Phone           string    `json:"phone"`
	EmailVerifiedAt time.Time `json:"email_verified_at,omitempty"`
	PhoneVerifiedAt time.Time `json:"phone_verified_at,omitempty"`
	DisplayName     string    `json:"display_name"`
	AvatarMode      string    `json:"avatar_mode"`
	AvatarPreset    string    `json:"avatar_preset"`
	AvatarVersion   int64     `json:"avatar_version"`
	AvatarObjectKey string    `json:"avatar_object_key,omitempty"`
	Role            string    `json:"role"`
	Status          string    `json:"status"`
	IsPromoter      bool      `json:"is_promoter"`
	UserGroup       string    `json:"user_group"`
	PasswordHash    string    `json:"-"`
	LastLoginAt     time.Time `json:"last_login_at,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}
