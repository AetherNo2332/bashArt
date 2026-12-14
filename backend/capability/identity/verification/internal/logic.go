// Package internal holds the pure rules of verification: request validation, the
// code hash, the throttle arithmetic and the shared counter keys.
package internal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"time"

	"bashart/backend/capability/identity/api"
)

// Code lifetime and attempt bounds.
const (
	CodeTTL     = 10 * time.Minute
	MaxCodeTTL  = 30 * time.Minute
	MaxAttempts = 5
	codeDigits  = 6
)

// Throttle windows: a resend cooldown, an hourly cap and a daily cap.
const (
	Cooldown   = 60 * time.Second
	HourWindow = time.Hour
	DayWindow  = 24 * time.Hour
	HourLimit  = 5
	DayLimit   = 20
)

// Channels and purposes. Both are closed sets: an unknown value is a request
// error, never a stored row nobody can redeem.
const (
	ChannelEmail = "email"
	ChannelSMS   = "sms"

	PurposeLogin         = "login"
	PurposeChangeEmail   = "change_email"
	PurposeResetPassword = "reset_password"
	PurposeVerifyEmail   = "verify_email"
)

// Counter is the shared atomic counter this subpackage needs.
type Counter interface {
	Increment(ctx context.Context, key string, ttl time.Duration) (int64, error)
}

// ValidateRequest enforces the closed channel/purpose sets and the target shape.
// When code is non-empty it must be exactly six digits.
func ValidateRequest(target, channel, purpose, code string) error {
	if !knownChannel(channel) {
		return fmt.Errorf("%w: unsupported channel %q", api.ErrInvalid, channel)
	}
	if !knownPurpose(purpose) {
		return fmt.Errorf("%w: unsupported purpose %q", api.ErrInvalid, purpose)
	}
	if channel == ChannelEmail {
		if !ValidEmail(target) {
			return fmt.Errorf("%w: malformed email target", api.ErrInvalid)
		}
	} else if !ValidPhone(target) {
		return fmt.Errorf("%w: malformed phone target", api.ErrInvalid)
	}
	if code != "" && !ValidCode(code) {
		return fmt.Errorf("%w: code must be %d digits", api.ErrInvalid, codeDigits)
	}
	return nil
}

// ValidEmail is a conservative shape check: one @, non-empty local part, a dotted
// domain, no whitespace or control characters.
func ValidEmail(email string) bool {
	if len(email) < 5 || len(email) > 254 {
		return false
	}
	at := 0
	for i := 0; i < len(email); i++ {
		c := email[i]
		if c <= ' ' || c == 0x7f {
			return false
		}
		if c == '@' {
			at++
		}
	}
	if at != 1 {
		return false
	}
	local, domain := email[:indexAt(email)], email[indexAt(email)+1:]
	if local == "" || domain == "" || domain[0] == '.' || domain[len(domain)-1] == '.' {
		return false
	}
	for i := 0; i < len(domain); i++ {
		if domain[i] == '.' {
			continue
		}
		c := domain[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == ':' {
			continue
		}
		return false
	}
	return containsByte(domain, '.')
}

// ValidPhone accepts an international phone number shape: an optional + and 6 to
// 20 digits.
func ValidPhone(phone string) bool {
	if phone == "" {
		return false
	}
	digits := 0
	for i := 0; i < len(phone); i++ {
		c := phone[i]
		if c == '+' && i == 0 {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
		digits++
	}
	return digits >= 6 && digits <= 20
}

// ValidCode reports whether s is exactly six ASCII digits.
func ValidCode(s string) bool {
	if len(s) != codeDigits {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// Digits draws one unbiased six-digit code from the injected entropy source.
func Digits(rnd io.Reader) (string, error) {
	if rnd == nil {
		return "", fmt.Errorf("%w: no entropy source", api.ErrInvalid)
	}
	n, err := rand.Int(rnd, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("%w: entropy: %v", api.ErrUnavailable, err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// Hash binds the code to its purpose and target so a code for one target can
// never be redeemed for another.
func Hash(code, purpose, target string) string {
	sum := sha256.Sum256([]byte(code + "\x00" + purpose + "\x00" + target))
	return hex.EncodeToString(sum[:])
}

// Equal compares two hashes in constant time.
func Equal(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// Subject is the delivery subject for one purpose.
func Subject(purpose string) string {
	switch purpose {
	case PurposeChangeEmail:
		return "Confirm your new email address"
	case PurposeResetPassword:
		return "Reset your password"
	case PurposeVerifyEmail:
		return "Verify your email address"
	default:
		return "Your sign-in code"
	}
}

// Message is the rendered delivery body. The plaintext code is only ever present
// here, on its way to the delivery port.
func Message(purpose, code string, ttl time.Duration) string {
	return fmt.Sprintf("%s code: %s. It expires in %d minutes and can be entered at most %d times.",
		Subject(purpose), code, int(ttl.Minutes()), MaxAttempts)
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

func knownChannel(channel string) bool {
	return channel == ChannelEmail || channel == ChannelSMS
}

func knownPurpose(purpose string) bool {
	switch purpose {
	case PurposeLogin, PurposeChangeEmail, PurposeResetPassword, PurposeVerifyEmail:
		return true
	}
	return false
}

func indexAt(email string) int {
	for i := 0; i < len(email); i++ {
		if email[i] == '@' {
			return i
		}
	}
	return -1
}

func containsByte(s string, want byte) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == want {
			return true
		}
	}
	return false
}
