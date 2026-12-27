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
//
// Session is an internal store-model seam: it never rides the HTTP JSON wire
// (the session reply is projected onto a response envelope at the surface), so
// it carries no json tags and is excluded from the generated TypeScript
// contract. The plaintext token and token hash are internal-only.
// seam: identity/session / 服务端会话内部存储模型（含明文 token/hash），严禁出 wire
type Session struct {
	ID                string
	UserID            string
	Token             string
	TokenHash         string
	ReauthenticatedAt time.Time
	ExpiresAt         time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
	User              User
	Cookie            Cookie
}

// Cookie is the transport-neutral session cookie policy. The session
// subpackage fixes Secure/HttpOnly/SameSite=Lax; surface/http only projects it
// onto http.Cookie, so the policy cannot drift per handler. It is an internal
// seam: it never rides the HTTP JSON wire and carries no json tag.
type Cookie struct {
	Name     string
	Path     string
	Secure   bool
	HttpOnly bool
	SameSite http.SameSite
}
