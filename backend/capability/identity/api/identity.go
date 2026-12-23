// axis: identity.api.identity | root: Identity

package api

import (
	"time"
)

// Identity is one federated binding row.
type Identity struct {
	ID               string    `json:"id"`
	UserID           string    `json:"user_id"`
	Provider         string    `json:"provider"`
	Subject          string    `json:"subject"`
	ProviderUsername string    `json:"provider_username,omitempty"`
	AvatarURL        string    `json:"avatar_url,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}
