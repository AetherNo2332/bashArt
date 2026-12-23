// axis: identity.api.session | root: Session

package api

import (
	"net/http"
	"time"
)

// Session is one server-side session. Token is only populated by Issue. User is
// populated by Resolve (the live account); on Issue it carries the credential
// snapshot the caller authenticated, so the store can refuse to mint a session
// for an account whose status, email or password hash changed concurrently.
type Session struct {
	ID                string    `json:"id"`
	UserID            string    `json:"user_id"`
	Token             string    `json:"token,omitempty"`
	TokenHash         string    `json:"-"`
	ReauthenticatedAt time.Time `json:"reauthenticated_at,omitempty"`
	ExpiresAt         time.Time `json:"expires_at"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
	User              User      `json:"user,omitempty"`
	Cookie            Cookie    `json:"cookie"`
}

// Cookie is the transport-neutral session cookie policy. The session
// subpackage fixes Secure/HttpOnly/SameSite=Lax; surface/http only projects it
// onto http.Cookie, so the policy cannot drift per handler.
type Cookie struct {
	Name     string        `json:"name"`
	Path     string        `json:"path"`
	Secure   bool          `json:"secure"`
	HttpOnly bool          `json:"http_only"`
	SameSite http.SameSite `json:"same_site"`
}
