// axis: identity.session | root: T

// Package session runs the server-side session lifecycle: issuance (serialized
// by a row lock in the store adapter), token resolution and the batch revocation
// that every credential rotation must be atomic with.
package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/session/internal"
)

// Ports is the ONE port surface of session, and the only exported interface of
// this subpackage. It joins the two ports the invariant needs:
//
//   - the session table (Issue must take the account row lock before inserting,
//     so two concurrent issuances for one user serialize and a concurrent
//     revocation cannot interleave between them; ByTokenHash and RevokeForUser
//     complete the batch-revocation contract);
//   - the account reader (UserByID, the api.Directory implementation) that turns
//     a session into its user.
//
// Assembly joins the two api implementations into one value, so a session can
// never be resolved against a different account table than the one it was minted
// for.
type Ports interface {
	Issue(ctx context.Context, session api.Session) error
	ByTokenHash(ctx context.Context, tokenHash string) (api.Session, error)
	RevokeForUser(ctx context.Context, userID string) (int64, error)
	UserByID(ctx context.Context, userID string) (api.User, error)
}

// Cookie is the transport-neutral session cookie policy exported as a value.
type Cookie = api.Cookie

// The one cookie policy of the capability: Secure, HttpOnly, SameSite=Lax.
const (
	CookieName = "bashart_session"
	CookiePath = "/"
)

// IssueRequest asks for one session for one account.
type IssueRequest struct {
	UserID            string
	TTL               time.Duration
	ReauthenticatedAt time.Time
	SessionID         string
	// Snapshot is the account row the caller authenticated (its status, email
	// and password hash are the CAS guard of the session insert). A session for
	// a changed snapshot is refused by the store.
	Snapshot api.User
}

// Deps is the session's dependency statement: the one port surface, the clock,
// the id generator and entropy.
type Deps struct {
	Ports Ports
	Now   func() time.Time
	NewID func() (string, error)
	Rand  io.Reader
	TTL   time.Duration
}

// T is the session facade. It holds no state beyond the immutable Deps.
type T struct {
	ports  Ports
	now    func() time.Time
	newID  func() (string, error)
	rnd    io.Reader
	ttl    time.Duration
	cookie api.Cookie
}

// New validates the ports and freezes the lifetime.
func New(deps Deps) (*T, error) {
	if deps.Ports == nil {
		return nil, fmt.Errorf("%w: session.Deps.Ports is required", api.ErrInvalid)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: session.Deps.Now and Deps.NewID are required", api.ErrInvalid)
	}
	rnd := deps.Rand
	if rnd == nil {
		rnd = internal.Random()
	}
	ttl := deps.TTL
	if ttl <= 0 {
		ttl = internal.DefaultTTL
	}
	if ttl > internal.MaxTTL {
		return nil, fmt.Errorf("%w: session TTL %s exceeds %s", api.ErrInvalid, ttl, internal.MaxTTL)
	}
	cookie := api.Cookie{
		Name:     CookieName,
		Path:     CookiePath,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	return &T{ports: deps.Ports, now: deps.Now, newID: deps.NewID, rnd: rnd, ttl: ttl, cookie: cookie}, nil
}

// Issue mints a raw token, stores only its hash and returns the token once.
func (t *T) Issue(ctx context.Context, request IssueRequest) (api.Session, error) {
	if strings.TrimSpace(request.UserID) == "" {
		return api.Session{}, fmt.Errorf("%w: session needs a user", api.ErrInvalid)
	}
	ttl := request.TTL
	if ttl <= 0 {
		ttl = t.ttl
	}
	if ttl > internal.MaxTTL {
		return api.Session{}, fmt.Errorf("%w: requested TTL %s exceeds %s", api.ErrInvalid, ttl, internal.MaxTTL)
	}
	raw, err := internal.Token(t.rnd)
	if err != nil {
		return api.Session{}, err
	}
	id := request.SessionID
	if id == "" {
		id, err = t.newID()
		if err != nil {
			return api.Session{}, fmt.Errorf("%w: session id: %v", api.ErrUnavailable, err)
		}
	}
	now := t.now().UTC()
	session := api.Session{
		ID:                id,
		UserID:            request.UserID,
		Token:             raw,
		TokenHash:         internal.HashToken(raw),
		ReauthenticatedAt: request.ReauthenticatedAt.UTC(),
		ExpiresAt:         now.Add(ttl),
		CreatedAt:         now,
		UpdatedAt:         now,
		User:              request.Snapshot,
		Cookie:            t.cookie,
	}
	if err := t.ports.Issue(ctx, storedSession(session)); err != nil {
		return api.Session{}, internal.StoreError(err)
	}
	return session, nil
}

// storedSession is the persistence projection: the plaintext token never reaches
// the store, only its hash.
func storedSession(session api.Session) api.Session {
	session.Token = ""
	return session
}

// Resolve turns a raw token into the session and its account. It is the only
// place that hashes a presented token, so a store lookup never sees plaintext.
func (t *T) Resolve(ctx context.Context, rawToken string) (api.Session, error) {
	token := strings.TrimSpace(rawToken)
	if token == "" || len(token) > internal.MaxTokenLength {
		return api.Session{}, fmt.Errorf("%w: malformed session token", api.ErrUnauthenticated)
	}
	session, err := t.ports.ByTokenHash(ctx, internal.HashToken(token))
	if err != nil {
		if errors.Is(err, api.ErrUnauthenticated) {
			return api.Session{}, fmt.Errorf("%w: session lookup failed", api.ErrUnauthenticated)
		}
		return api.Session{}, fmt.Errorf("%w: session lookup failed", internal.StoreError(err))
	}
	now := t.now().UTC()
	if !session.ExpiresAt.IsZero() && !now.Before(session.ExpiresAt) {
		return api.Session{}, fmt.Errorf("%w: session expired", api.ErrUnauthenticated)
	}
	user, err := t.ports.UserByID(ctx, session.UserID)
	if err != nil {
		if errors.Is(err, api.ErrUnauthenticated) {
			return api.Session{}, fmt.Errorf("%w: session account missing", api.ErrUnauthenticated)
		}
		return api.Session{}, fmt.Errorf("%w: session account lookup failed", internal.StoreError(err))
	}
	if user.Status != internal.StatusActive {
		return api.Session{}, fmt.Errorf("%w: account status %q", api.ErrDenied, user.Status)
	}
	session.User = user
	session.Token = ""
	session.Cookie = t.cookie
	return session, nil
}

// RevokeAll deletes every session of the account in one port call. Every
// credential rotation calls exactly this, so the revocation and the credential
// write are one unit from the caller's point of view.
func (t *T) RevokeAll(ctx context.Context, userID, reason string) error {
	if strings.TrimSpace(userID) == "" {
		return fmt.Errorf("%w: revoke needs a user", api.ErrInvalid)
	}
	if _, err := t.ports.RevokeForUser(ctx, userID); err != nil {
		return internal.StoreError(err)
	}
	return nil
}
