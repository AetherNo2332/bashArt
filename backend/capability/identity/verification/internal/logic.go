// Package internal holds the identity-side verification adapter rules. The
// shared pure rules (closed channel/purpose sets, request validation, machine
// code generation, hashing and message rendering) live once in
// foundation/verification; this package only re-expresses them with the
// identity error taxonomy and keeps the identity-specific throttle arithmetic
// and counter keys.
package internal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"bashart/backend/capability/identity/api"
	fv "bashart/backend/foundation/verification"
)

// Code lifetime and attempt bounds (aliases of the one foundation source).
const (
	CodeTTL     = fv.CodeTTL
	MaxCodeTTL  = fv.MaxCodeTTL
	MaxAttempts = fv.MaxAttempts
)

// Throttle windows: a resend cooldown, an hourly cap and a daily cap.
const (
	Cooldown   = 60 * time.Second
	HourWindow = time.Hour
	DayWindow  = 24 * time.Hour
	HourLimit  = 5
	DayLimit   = 20
)

// Channels and purposes. Both are closed sets defined once in
// foundation/verification; an unknown value is a request error.
const (
	ChannelEmail = fv.ChannelEmail
	ChannelSMS   = fv.ChannelSMS

	PurposeLogin         = fv.PurposeLogin
	PurposeChangeEmail   = fv.PurposeChangeEmail
	PurposeResetPassword = fv.PurposeResetPassword
	PurposeVerifyEmail   = fv.PurposeVerifyEmail
)

// Counter is the shared atomic counter this subpackage needs.
type Counter interface {
	Increment(ctx context.Context, key string, ttl time.Duration) (int64, error)
}

// ValidateRequest delegates to foundation/verification and expresses its
// failures as identity's api.ErrInvalid.
func ValidateRequest(target, channel, purpose, code string) error {
	if err := fv.ValidateRequest(target, channel, purpose, code); err != nil {
		return fmt.Errorf("%w: %v", api.ErrInvalid, err)
	}
	return nil
}

// ValidEmail delegates to foundation/verification.
func ValidEmail(email string) bool { return fv.ValidEmail(email) }

// ValidPhone delegates to foundation/verification.
func ValidPhone(phone string) bool { return fv.ValidPhone(phone) }

// ValidCode delegates to foundation/verification.
func ValidCode(s string) bool { return fv.ValidCode(s) }

// Digits draws one unbiased six-digit code from the injected entropy source via
// foundation/verification, preserving identity's error classification.
func Digits(rnd io.Reader) (string, error) {
	code, err := fv.GenerateCode(rnd)
	if err == nil {
		return code, nil
	}
	if errors.Is(err, fv.ErrUnavailable) {
		return "", fmt.Errorf("%w: %v", api.ErrUnavailable, err)
	}
	return "", fmt.Errorf("%w: %v", api.ErrInvalid, err)
}

// Hash delegates to foundation/verification.
func Hash(code, purpose, target string) string { return fv.Hash(code, purpose, target) }

// Equal delegates to foundation/verification.
func Equal(a, b string) bool { return fv.Equal(a, b) }

// Subject delegates to foundation/verification.
func Subject(purpose string) string { return fv.Subject(purpose) }

// Message renders the email body through foundation/verification so there is a
// single copy of the notification text.
func Message(purpose, code string, ttl time.Duration) string {
	message, err := fv.RenderMessage(fv.ChannelEmail, purpose, "", code, ttl)
	if err != nil {
		return ""
	}
	return message.Body
}

// CooldownKey is the resend cooldown key of one channel+target pair.
func CooldownKey(channel, target string) string {
	return "bashart:identity:auth:cooldown:" + channel + ":" + target
}

// HourKey is the hourly budget key of one target.
func HourKey(target string) string { return "bashart:identity:auth-hour:" + target }

// DayKey is the daily budget key of one target.
func DayKey(target string) string { return "bashart:identity:auth-day:" + target }

// Throttle applies the resend cooldown, the hourly cap and the daily cap. Any
// counter failure aborts the send (fail-closed).
func Throttle(ctx context.Context, counter Counter, channel, target string) error {
	cooldown, err := counter.Increment(ctx, CooldownKey(channel, target), Cooldown)
	if err != nil {
		return fmt.Errorf("%w: throttle unavailable", api.ErrUnavailable)
	}
	if cooldown > 1 {
		return fmt.Errorf("%w: resend cooldown active", api.ErrRateLimited)
	}
	hour, err := counter.Increment(ctx, HourKey(target), HourWindow)
	if err != nil {
		return fmt.Errorf("%w: throttle unavailable", api.ErrUnavailable)
	}
	if hour > HourLimit {
		return fmt.Errorf("%w: hourly limit reached", api.ErrRateLimited)
	}
	day, err := counter.Increment(ctx, DayKey(target), DayWindow)
	if err != nil {
		return fmt.Errorf("%w: throttle unavailable", api.ErrUnavailable)
	}
	if day > DayLimit {
		return fmt.Errorf("%w: daily limit reached", api.ErrRateLimited)
	}
	return nil
}

// StoreError wraps a persistence failure in the capability's sentinel.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrInvalid) || errors.Is(err, api.ErrUnauthenticated) ||
		errors.Is(err, api.ErrDenied) || errors.Is(err, api.ErrConflict) ||
		errors.Is(err, api.ErrRateLimited) || errors.Is(err, api.ErrUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrUnavailable, err)
}