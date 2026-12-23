// axis: identity.workergrant | root: Key

// Package workergrant enforces the worker credential rules: a short-lived HMAC-SHA256
// bearer token bound to one run or task and to the body it presents. Verification
// is fail-closed — unknown key, tampered signature, expired claim, mismatched
// body or a replayed nonce are all refusals.
package workergrant

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/workergrant/internal"
)

// Key is one HMAC key with the identifier it is published under. Rotation is a
// matter of publishing a new primary key while the old one stays in AcceptedKeys.
type Key struct {
	ID     string
	Secret []byte
}

// Replay is the shared nonce and revocation ledger (Redis). A nonce can be
// remembered exactly once; the port reports whether this call was the first.
// Exists reads a control-grant revocation marker without consuming it — a read
// failure is returned, never treated as "not revoked".
type Replay interface {
	Remember(ctx context.Context, key string, ttl time.Duration) (bool, error)
	Exists(ctx context.Context, key string) (bool, error)
}

// Deps is the grant's dependency statement: the signing key set, the nonce
// ledger, the clock and entropy for nonces.
type Deps struct {
	Keys         []Key
	AcceptedKeys []Key
	Replay       Replay
	Now          func() time.Time
	Rand         io.Reader
	TTL          time.Duration
}

// T is the grant facade. It holds no state beyond the immutable Deps.
type T struct {
	keys     []internal.Key
	accepted []internal.Key
	replay   Replay
	now      func() time.Time
	rnd      io.Reader
	ttl      time.Duration
}

// New validates the key material and freezes the lifetime.
func New(deps Deps) (*T, error) {
	if deps.Replay == nil || deps.Now == nil {
		return nil, fmt.Errorf("%w: workergrant.Deps.Replay and Deps.Now are required", api.ErrInvalid)
	}
	keys := convert(deps.Keys)
	accepted := convert(deps.AcceptedKeys)
	if err := internal.ValidateKeys(keys, accepted); err != nil {
		return nil, err
	}
	rnd := deps.Rand
	if rnd == nil {
		rnd = rand.Reader
	}
	ttl := deps.TTL
	if ttl <= 0 {
		ttl = internal.TTL
	}
	if ttl > internal.TTL {
		return nil, fmt.Errorf("%w: grant TTL %s exceeds %s", api.ErrInvalid, ttl, internal.TTL)
	}
	return &T{keys: keys, accepted: accepted, replay: deps.Replay, now: deps.Now, rnd: rnd, ttl: ttl}, nil
}

// Issue mints one grant signed with the primary key. A worker grant lives for
// the configured worker TTL (at most five minutes). A control grant carries the
// full target/owner/epoch binding and lives for the fixed 24-hour control TTL;
// it has no nonce and is verified with VerifyControl.
func (t *T) Issue(ctx context.Context, request api.GrantRequest) (api.Grant, error) {
	if err := internal.ValidateRequest(request); err != nil {
		return api.Grant{}, err
	}
	if internal.IsControlGrantKind(request.Kind) {
		return t.issueControl(request)
	}
	nonce, err := internal.Nonce(t.rnd)
	if err != nil {
		return api.Grant{}, err
	}
	now := t.now().UTC()
	claims := api.Claims{
		Kind:      request.Kind,
		RunID:     request.RunID,
		TaskID:    request.TaskID,
		UserID:    request.UserID,
		Nonce:     nonce,
		BodyHash:  internal.BodyHash(request.Body),
		IssuedAt:  now,
		ExpiresAt: now.Add(t.ttl),
	}
	token, err := internal.Encode(t.keys[0], claims)
	if err != nil {
		return api.Grant{}, err
	}
	return api.Grant{Token: token, ExpiresAt: claims.ExpiresAt}, nil
}

// issueControl signs a control grant. The caller has already been authorized
// and its bindings normalized by the identity module; this layer re-checks the
// structural shape and fixes the lifetime at 24 hours.
func (t *T) issueControl(request api.GrantRequest) (api.Grant, error) {
	id, err := internal.GrantID(t.rnd)
	if err != nil {
		return api.Grant{}, err
	}
	now := t.now().UTC()
	capabilities := append([]api.Capability(nil), request.Capabilities...)
	claims := api.Claims{
		Kind:         request.Kind,
		UserID:       request.UserID,
		GrantID:      id,
		OwnerUserID:  request.OwnerUserID,
		TargetKind:   request.TargetKind,
		TargetID:     request.TargetID,
		Epoch:        request.Epoch,
		Capabilities: capabilities,
		IssuedAt:     now,
		ExpiresAt:    now.Add(internal.ControlTTL),
	}
	token, err := internal.Encode(t.keys[0], claims)
	if err != nil {
		return api.Grant{}, err
	}
	return api.Grant{
		Token:        token,
		ExpiresAt:    claims.ExpiresAt,
		ID:           id,
		Subject:      claims.UserID,
		OwnerUserID:  claims.OwnerUserID,
		TargetKind:   claims.TargetKind,
		TargetID:     claims.TargetID,
		Epoch:        claims.Epoch,
		Capabilities: append([]api.Capability(nil), capabilities...),
		IssuedAt:     claims.IssuedAt,
	}, nil
}

// Verify authenticates a presented grant, binds it to body and spends its nonce.
// It accepts worker grants only: a control grant is refused before the nonce
// ledger is touched (control grants are verified by VerifyControl and carry no
// nonce to spend).
func (t *T) Verify(ctx context.Context, raw string, body []byte) (api.Claims, error) {
	header, claims, signature, err := internal.Decode(raw)
	if err != nil {
		return api.Claims{}, fmt.Errorf("%w: %v", api.ErrInvalid, err)
	}
	key, ok := internal.Lookup(t.keys, t.accepted, header.KeyID)
	if !ok {
		return api.Claims{}, fmt.Errorf("%w: unknown signing key", api.ErrDenied)
	}
	if !internal.SignatureValid(key, header, signature) {
		return api.Claims{}, fmt.Errorf("%w: signature mismatch", api.ErrDenied)
	}
	if internal.IsControlGrantKind(claims.Kind) {
		return api.Claims{}, fmt.Errorf("%w: control grants are not worker grants", api.ErrDenied)
	}
	now := t.now().UTC()
	if claims.Kind == "" || claims.Nonce == "" || claims.UserID == "" {
		return api.Claims{}, fmt.Errorf("%w: incomplete claims", api.ErrInvalid)
	}
	if claims.IssuedAt.IsZero() || claims.ExpiresAt.IsZero() {
		return api.Claims{}, fmt.Errorf("%w: claims carry no lifetime", api.ErrInvalid)
	}
	if !now.Before(claims.ExpiresAt) {
		return api.Claims{}, fmt.Errorf("%w: grant expired", api.ErrUnauthenticated)
	}
	if claims.IssuedAt.After(now.Add(internal.ClockSkew)) {
		return api.Claims{}, fmt.Errorf("%w: grant issued in the future", api.ErrDenied)
	}
	if claims.BodyHash != internal.BodyHash(body) {
		return api.Claims{}, fmt.Errorf("%w: body does not match the grant", api.ErrDenied)
	}
	first, err := t.replay.Remember(ctx, internal.NonceKey(claims.Nonce), claims.ExpiresAt.Sub(now))
	if err != nil {
		return api.Claims{}, fmt.Errorf("%w: nonce ledger unavailable", api.ErrUnavailable)
	}
	if !first {
		return api.Claims{}, fmt.Errorf("%w: grant replayed", api.ErrDenied)
	}
	return claims, nil
}

// VerifyControl authenticates a control grant and binds it to expected without
// spending a nonce, so a valid grant verifies any number of times. It checks
// the signature (including rotating-out keys), the control kind, the fixed
// lifetime, the complete target/owner/epoch/capability binding, expiry, the
// future-issue skew and the shared revocation marker. A marker read failure is
// a refusal, never "not revoked".
//
// The claims are returned with the error only in the two cases where the token
// is authentic and bound but no longer usable — expired (ErrUnauthenticated) or
// already revoked (ErrDenied). RevokeControlGrant uses that to be idempotent;
// the public VerifyControlGrant contract always returns zero claims on error.
func (t *T) VerifyControl(ctx context.Context, raw string, expected api.AccessRequest) (api.Claims, error) {
	header, claims, signature, err := internal.Decode(raw)
	if err != nil {
		return api.Claims{}, fmt.Errorf("%w: %v", api.ErrInvalid, err)
	}
	key, ok := internal.Lookup(t.keys, t.accepted, header.KeyID)
	if !ok {
		return api.Claims{}, fmt.Errorf("%w: unknown signing key", api.ErrDenied)
	}
	if !internal.SignatureValid(key, header, signature) {
		return api.Claims{}, fmt.Errorf("%w: signature mismatch", api.ErrDenied)
	}
	if err := internal.ValidateControlClaims(claims); err != nil {
		return api.Claims{}, err
	}
	if err := controlBinding(claims, expected); err != nil {
		return api.Claims{}, err
	}
	now := t.now().UTC()
	if claims.IssuedAt.After(now.Add(internal.ClockSkew)) {
		return api.Claims{}, fmt.Errorf("%w: control grant issued in the future", api.ErrDenied)
	}
	if !now.Before(claims.ExpiresAt) {
		return claims, fmt.Errorf("%w: control grant expired", api.ErrUnauthenticated)
	}
	revoked, err := t.replay.Exists(ctx, internal.RevokedKey(claims.GrantID))
	if err != nil {
		return api.Claims{}, fmt.Errorf("%w: revocation ledger unavailable", api.ErrUnavailable)
	}
	if revoked {
		return claims, fmt.Errorf("%w: control grant revoked", api.ErrDenied)
	}
	return claims, nil
}

// controlBinding compares every binding field the verifier supplies with the
// claims: subject and owner equal expected.OwnerUserID, target kind/id, epoch,
// any owner references named by expected, and every capability expected
// requires. expected must name the target identity and epoch explicitly.
func controlBinding(claims api.Claims, expected api.AccessRequest) error {
	if expected.Kind == "" || expected.TargetID == "" || expected.OwnerUserID == "" || expected.Epoch <= 0 {
		return fmt.Errorf("%w: expected control binding needs kind, target id, owner and epoch", api.ErrInvalid)
	}
	if claims.UserID != expected.OwnerUserID || claims.OwnerUserID != expected.OwnerUserID {
		return fmt.Errorf("%w: control grant owner does not match", api.ErrDenied)
	}
	if claims.TargetKind != expected.Kind {
		return fmt.Errorf("%w: control grant target kind %q does not match %q", api.ErrDenied, claims.TargetKind, expected.Kind)
	}
	if claims.TargetID != expected.TargetID {
		return fmt.Errorf("%w: control grant target id does not match", api.ErrDenied)
	}
	if claims.Epoch != expected.Epoch {
		return fmt.Errorf("%w: control grant epoch %d does not match %d", api.ErrDenied, claims.Epoch, expected.Epoch)
	}
	for _, owner := range expected.Owners {
		if owner != claims.OwnerUserID {
			return fmt.Errorf("%w: expected owner reference is not the bound owner", api.ErrDenied)
		}
	}
	if expected.Capability != "" && !carriesControlCapability(claims.Capabilities, expected.Capability) {
		return fmt.Errorf("%w: control grant does not carry capability %q", api.ErrDenied, expected.Capability)
	}
	for _, capability := range expected.Capabilities {
		if !carriesControlCapability(claims.Capabilities, capability) {
			return fmt.Errorf("%w: control grant does not carry capability %q", api.ErrDenied, capability)
		}
	}
	return nil
}

func carriesControlCapability(capabilities []api.Capability, want api.Capability) bool {
	for _, capability := range capabilities {
		if capability == want {
			return true
		}
	}
	return false
}

func convert(keys []Key) []internal.Key {
	if len(keys) == 0 {
		return nil
	}
	out := make([]internal.Key, 0, len(keys))
	for _, key := range keys {
		id := key.ID
		if id == "" {
			id = internal.KeyID(key.Secret)
		}
		out = append(out, internal.Key{ID: id, Secret: key.Secret})
	}
	return out
}
