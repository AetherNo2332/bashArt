// axis: identity.api.oauth-state | root: OAuthState

package api

import (
	"time"
)

// OAuthState is one one-shot PKCE state row.
type OAuthState struct {
	ID           string `json:"id"`
	Provider     string `json:"provider"`
	StateHash    string `json:"-"`
	CodeVerifier string `json:"-"`
	// Nonce binds the authorization request to the id_token nonce claim. It is
	// generated with the PKCE verifier and never leaves the process except in
	// the provider redirect URL.
	Nonce           string    `json:"-"`
	ReauthUserID    string    `json:"reauth_user_id,omitempty"`
	ReauthSessionID string    `json:"reauth_session_id,omitempty"`
	NextPath        string    `json:"next_path,omitempty"`
	AcceptedTerms   bool      `json:"accepted_terms"`
	ExpiresAt       time.Time `json:"expires_at"`
	UsedAt          time.Time `json:"used_at,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}
