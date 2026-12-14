// Package verification owns one invariant: a verification code is single-use,
// expires, has a bounded number of attempts and cannot be requested faster than
// the shared throttle allows. Every piece of that state lives behind an injected
// port, so a second instance sees exactly the same limits.
package verification

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/verification/internal"
)

// Ports is the ONE port surface of verification, and the only exported interface
// of this subpackage. It joins the four ports the invariant needs:
//
//   - the verification-code table (Save/Latest/Consume; Consume is the atomic
//     attempt gate: it counts one attempt and marks the code used when matched,
//     but only while the row is unused and still has attempts left);
//   - the shared atomic throttle counter (Increment);
//   - the single outbound delivery axis (Deliver: email and SMS differ only by
//     Delivery.Channel, never by a second port);
//   - the email-domain allowlist source (EmailAllowed, answered by
//     policysettings; identity never reads configuration itself).
//
// Assembly passes one value satisfying all four (the api.KV, api.Mail and
// api.Codes implementations joined at the composition point), so every instance
// of the capability sees exactly the same limits and the same code rows.
type Ports interface {
	Save(ctx context.Context, code api.Code) error
	Latest(ctx context.Context, target, purpose string) (api.Code, bool, error)
	Consume(ctx context.Context, id string, matched bool, usedAt time.Time) (admitted bool, err error)
	Increment(ctx context.Context, key string, ttl time.Duration) (int64, error)
	Deliver(ctx context.Context, delivery api.Delivery) error
	EmailAllowed(ctx context.Context, email string) (bool, error)
}

// Request is the one request value of this subpackage. Issue reads UserID,
// Target, Channel and Purpose; Redeem reads Target, Channel, Purpose and Code.
// One value keeps the subpackage inside the G1 export budget without hiding
// which fields each method reads (the doc lines above say exactly that).
type Request struct {
	UserID  string
	Target  string
	Channel string
	Purpose string
	Code    string
}

// Deps is the verification's dependency statement: the one port surface, the
// clock, ids and entropy.
type Deps struct {
	Ports Ports
	Now   func() time.Time
	NewID func() (string, error)
	Rand  io.Reader
	TTL   time.Duration
}

// T is the verification facade. It holds no state beyond the immutable Deps.
type T struct {
	ports Ports
	now   func() time.Time
	newID func() (string, error)
	rnd   io.Reader
	ttl   time.Duration
}

// New validates the ports and freezes the TTL.
func New(deps Deps) (*T, error) {
	if deps.Ports == nil {
		return nil, fmt.Errorf("%w: verification.Deps.Ports is required", api.ErrInvalid)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: verification.Deps.Now and NewID are required", api.ErrInvalid)
	}
	rnd := deps.Rand
	if rnd == nil {
		return nil, fmt.Errorf("%w: verification needs an entropy source", api.ErrInvalid)
	}
	ttl := deps.TTL
	if ttl <= 0 {
		ttl = internal.CodeTTL
	}
	if ttl > internal.MaxCodeTTL {
		return nil, fmt.Errorf("%w: code TTL %s exceeds %s", api.ErrInvalid, ttl, internal.MaxCodeTTL)
	}
	return &T{ports: deps.Ports, now: deps.Now, newID: deps.NewID, rnd: rnd, ttl: ttl}, nil
}

// Issue validates the request, applies the shared throttle, stores the hashed
// code and hands the plaintext to the delivery port exactly once.
func (t *T) Issue(ctx context.Context, request Request) (api.Challenge, error) {
	target := strings.TrimSpace(request.Target)
	if err := internal.ValidateRequest(target, request.Channel, request.Purpose, ""); err != nil {
		return api.Challenge{}, err
	}
	if request.Channel == internal.ChannelEmail {
		allowed, err := t.ports.EmailAllowed(ctx, target)
		if err != nil {
			return api.Challenge{}, fmt.Errorf("%w: domain policy unavailable", api.ErrUnavailable)
		}
		if !allowed {
			return api.Challenge{}, fmt.Errorf("%w: email domain is not allowed", api.ErrDenied)
		}
	}
	if err := internal.Throttle(ctx, t.ports, request.Channel, target); err != nil {
		return api.Challenge{}, err
	}
	code, err := internal.Digits(t.rnd)
	if err != nil {
		return api.Challenge{}, err
	}
	id, err := t.newID()
	if err != nil {
		return api.Challenge{}, fmt.Errorf("%w: code id: %v", api.ErrUnavailable, err)
	}
	now := t.now().UTC()
	stored := api.Code{
		ID:        id,
		UserID:    request.UserID,
		Target:    target,
		Channel:   request.Channel,
		Purpose:   request.Purpose,
		CodeHash:  internal.Hash(code, request.Purpose, target),
		ExpiresAt: now.Add(t.ttl),
		CreatedAt: now,
	}
	if err := t.ports.Save(ctx, stored); err != nil {
		return api.Challenge{}, internal.StoreError(err)
	}
	delivery := api.Delivery{
		UserID:   request.UserID,
		Channel:  request.Channel,
		To:       target,
		Template: request.Purpose,
		Subject:  internal.Subject(request.Purpose),
		Body:     internal.Message(request.Purpose, code, t.ttl),
	}
	if err := t.ports.Deliver(ctx, delivery); err != nil {
		return api.Challenge{}, fmt.Errorf("%w: delivery failed", api.ErrUnavailable)
	}
	return api.Challenge{
		ID:        id,
		Target:    target,
		Channel:   request.Channel,
		Purpose:   request.Purpose,
		ExpiresAt: stored.ExpiresAt,
	}, nil
}

// Redeem checks the presented code against the newest row and spends one atomic
// attempt. A wrong, expired or already-spent code is one uniform failure.
func (t *T) Redeem(ctx context.Context, request Request) error {
	target := strings.TrimSpace(request.Target)
	if err := internal.ValidateRequest(target, request.Channel, request.Purpose, request.Code); err != nil {
		return err
	}
	code, found, err := t.ports.Latest(ctx, target, request.Purpose)
	if err != nil {
		return internal.StoreError(err)
	}
	if !found {
		return fmt.Errorf("%w: no pending code", api.ErrInvalid)
	}
	if code.Channel != request.Channel {
		return fmt.Errorf("%w: channel mismatch", api.ErrInvalid)
	}
	if !code.UsedAt.IsZero() {
		return fmt.Errorf("%w: code already used", api.ErrInvalid)
	}
	if !t.now().UTC().Before(code.ExpiresAt) {
		return fmt.Errorf("%w: code expired", api.ErrInvalid)
	}
	if code.Attempts >= internal.MaxAttempts {
		return fmt.Errorf("%w: too many attempts", api.ErrRateLimited)
	}
	matched := internal.Equal(code.CodeHash, internal.Hash(request.Code, request.Purpose, target))
	admitted, err := t.ports.Consume(ctx, code.ID, matched, t.now().UTC())
	if err != nil {
		return internal.StoreError(err)
	}
	if !matched {
		return fmt.Errorf("%w: code mismatch", api.ErrInvalid)
	}
	if !admitted {
		return fmt.Errorf("%w: code already spent", api.ErrInvalid)
	}
	return nil
}

// ValidateEmail checks a delivery target before anything is stored or sent. The
// module uses it for registration and email changes, so the capability has a
// single email shape rule.
func (t *T) ValidateEmail(email string) error {
	if !internal.ValidEmail(strings.TrimSpace(email)) {
		return fmt.Errorf("%w: malformed email address", api.ErrInvalid)
	}
	return nil
}
