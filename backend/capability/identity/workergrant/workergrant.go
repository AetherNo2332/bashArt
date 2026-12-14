// Package workergrant owns the worker credential: a short-lived HMAC-SHA256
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

// Replay is the shared nonce ledger (Redis). A nonce can be remembered exactly
// once; the port reports whether this call was the first.
type Replay interface {
	Remember(ctx context.Context, key string, ttl time.Duration) (bool, error)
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

// Issue mints one grant signed with the primary key.
func (t *T) Issue(ctx context.Context, request api.GrantRequest) (api.Grant, error) {
	if err := internal.ValidateRequest(request); err != nil {
		return api.Grant{}, err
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

// Verify authenticates a presented grant, binds it to body and spends its nonce.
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
