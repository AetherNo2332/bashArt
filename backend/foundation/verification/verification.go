// Package verification carries the pure verification-code service vocabulary
// and rules shared by capabilities: channels, purposes, machine-generated
// one-time codes, request validation, hashing and message rendering.
//
// 验证码系统默认不开启。DefaultConfig() returns Enabled=false and a zero Config
// is off as well; callers must explicitly enable the subsystem (and, for a
// channel, pass its own allowlist) before any code is issued or any Sender is
// invoked. This package never fabricates a delivery transport: it declares the
// single-axis Sender port and refuses disabled channels instead of re-routing
// them.
package verification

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
)

// Code lifetime and attempt bounds. These are the shared numeric-code policy
// facts; capabilities alias them instead of keeping a second copy.
const (
	CodeTTL     = 10 * time.Minute
	MaxCodeTTL  = 30 * time.Minute
	MaxAttempts = 5
	CodeDigits  = 6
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

// Sentinel classification for callers that map verification failures to their
// own error taxonomy. Comparisons are always via errors.Is.
var (
	ErrInvalid     = errors.New("verification: invalid input")
	ErrUnavailable = errors.New("verification: unavailable")
	ErrDisabled    = errors.New("verification: verification disabled")
)

// Config is the verification-code service switch. Enabled defaults to false:
// the verification system is off unless the caller explicitly turns it on.
// Channels is an optional allowlist; when empty every known channel is allowed
// (once Enabled is true).
type Config struct {
	Enabled  bool
	Channels []string
}

// DefaultConfig is the off switch: the verification system is disabled by
// default and callers must enable it explicitly.
func DefaultConfig() Config {
	return Config{Enabled: false}
}

// ChannelEnabled reports whether channel may be used under this config. A
// disabled config or an unknown/not-allowlisted channel is false.
func (c Config) ChannelEnabled(channel string) bool {
	if !c.Enabled || !ValidChannel(channel) {
		return false
	}
	if len(c.Channels) == 0 {
		return true
	}
	for _, allowed := range c.Channels {
		if allowed == channel {
			return true
		}
	}
	return false
}

// Sender is the single-axis outbound send port for rendered verification
// messages. Email and SMS differ only by Message.Channel, never by a second
// port. The module never fabricates a sender and is not wired to any
// capability's mail path; an implementation is injected (and enabled) by the
// caller.
type Sender interface {
	Send(ctx context.Context, message Message) error
}

// Message is one rendered verification message for a channel. The plaintext
// code only ever appears here (and in Body), on its way to the Sender.
type Message struct {
	Channel string
	To      string
	Purpose string
	Subject string
	Body    string
}

// Send enforces the default-off switch and the channel allowlist, then hands
// the rendered message to the injected sender. A disabled channel is refused,
// never silently re-routed to another transport.
func Send(ctx context.Context, cfg Config, sender Sender, message Message) error {
	if !cfg.ChannelEnabled(message.Channel) {
		return fmt.Errorf("%w: channel %q", ErrDisabled, message.Channel)
	}
	if sender == nil {
		return fmt.Errorf("%w: sender is required", ErrInvalid)
	}
	return sender.Send(ctx, message)
}

// ValidChannel reports whether channel is in the closed channel set.
func ValidChannel(channel string) bool {
	return channel == ChannelEmail || channel == ChannelSMS
}

// ValidPurpose reports whether purpose is in the closed purpose set.
func ValidPurpose(purpose string) bool {
	switch purpose {
	case PurposeLogin, PurposeChangeEmail, PurposeResetPassword, PurposeVerifyEmail:
		return true
	}
	return false
}

// ValidateRequest enforces the closed channel/purpose sets and the target shape.
// When code is non-empty it must be exactly six digits.
func ValidateRequest(target, channel, purpose, code string) error {
	if !ValidChannel(channel) {
		return fmt.Errorf("%w: unsupported channel %q", ErrInvalid, channel)
	}
	if !ValidPurpose(purpose) {
		return fmt.Errorf("%w: unsupported purpose %q", ErrInvalid, purpose)
	}
	if channel == ChannelEmail {
		if !ValidEmail(target) {
			return fmt.Errorf("%w: malformed email target", ErrInvalid)
		}
	} else if !ValidPhone(target) {
		return fmt.Errorf("%w: malformed phone target", ErrInvalid)
	}
	if code != "" && !ValidCode(code) {
		return fmt.Errorf("%w: code must be %d digits", ErrInvalid, CodeDigits)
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
	if len(s) != CodeDigits {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// GenerateCode draws one unbiased six-digit code from the injected entropy
// source (machine-generated, never fixed). A missing source is ErrInvalid; a
// failing read is ErrUnavailable.
func GenerateCode(rnd io.Reader) (string, error) {
	if rnd == nil {
		return "", fmt.Errorf("%w: no entropy source", ErrInvalid)
	}
	n, err := rand.Int(rnd, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("%w: entropy: %v", ErrUnavailable, err)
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

// RenderMessage renders the machine-generated code for one channel. The email
// subject and body are byte-identical to the existing notification copy
// ("<subject> code: <code>. It expires in N minutes and can be entered at most
// M times."); SMS carries a short code message with no subject. Callers
// validate the request (ValidateRequest) and the code (ValidCode) separately.
func RenderMessage(channel, purpose, target, code string, ttl time.Duration) (Message, error) {
	if !ValidChannel(channel) {
		return Message{}, fmt.Errorf("%w: unsupported channel %q", ErrInvalid, channel)
	}
	minutes := int(ttl.Minutes())
	if channel == ChannelSMS {
		return Message{
			Channel: channel,
			To:      target,
			Purpose: purpose,
			Body:    fmt.Sprintf("Verification code: %s. It expires in %d minutes.", code, minutes),
		}, nil
	}
	subject := Subject(purpose)
	return Message{
		Channel: channel,
		To:      target,
		Purpose: purpose,
		Subject: subject,
		Body: fmt.Sprintf("%s code: %s. It expires in %d minutes and can be entered at most %d times.",
			subject, code, minutes, MaxAttempts),
	}, nil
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