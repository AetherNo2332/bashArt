package verification

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestDefaultConfigIsOff(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Enabled {
		t.Fatal("DefaultConfig().Enabled = true, want verification off by default")
	}
	for _, channel := range []string{ChannelEmail, ChannelSMS} {
		if cfg.ChannelEnabled(channel) {
			t.Fatalf("DefaultConfig() enables channel %q", channel)
		}
	}
	if (Config{}).Enabled || (Config{}).ChannelEnabled(ChannelEmail) || (Config{}).ChannelEnabled(ChannelSMS) {
		t.Fatal("zero Config enables verification, want off")
	}
}

func TestConfigChannelAllowlist(t *testing.T) {
	enabled := Config{Enabled: true}
	if !enabled.ChannelEnabled(ChannelEmail) || !enabled.ChannelEnabled(ChannelSMS) {
		t.Fatal("enabled config without allowlist should allow both known channels")
	}
	if enabled.ChannelEnabled("push") {
		t.Fatal("unknown channel allowed")
	}
	emailOnly := Config{Enabled: true, Channels: []string{ChannelEmail}}
	if !emailOnly.ChannelEnabled(ChannelEmail) {
		t.Fatal("allowlisted email channel refused")
	}
	if emailOnly.ChannelEnabled(ChannelSMS) {
		t.Fatal("sms channel allowed without allowlist entry")
	}
	withUnknown := Config{Enabled: true, Channels: []string{"push"}}
	if withUnknown.ChannelEnabled(ChannelEmail) || withUnknown.ChannelEnabled(ChannelSMS) {
		t.Fatal("allowlist naming only an unknown channel admitted a known channel")
	}
}

func TestGenerateCode_IsSixDigits(t *testing.T) {
	zero, err := GenerateCode(bytes.NewReader(make([]byte, 64)))
	if err != nil {
		t.Fatalf("zero entropy: %v", err)
	}
	if zero != "000000" || !ValidCode(zero) {
		t.Fatalf("zero entropy code = %q", zero)
	}

	// 999999 = 0x0F423F; big.Int masks the top byte to four bits for max=1000000.
	nines, err := GenerateCode(bytes.NewReader([]byte{0x0f, 0x42, 0x3f, 0}))
	if err != nil {
		t.Fatalf("max entropy: %v", err)
	}
	if nines != "999999" || !ValidCode(nines) {
		t.Fatalf("max entropy code = %q", nines)
	}

	if _, err := GenerateCode(nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil reader = %v, want ErrInvalid", err)
	}
	if _, err := GenerateCode(errReader{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("failing reader = %v, want ErrUnavailable", err)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestValidCode(t *testing.T) {
	cases := []struct {
		code string
		ok   bool
	}{
		{"000000", true},
		{"123456", true},
		{"999999", true},
		{"12345", false},
		{"1234567", false},
		{"12345a", false},
		{" 12345", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := ValidCode(tc.code); got != tc.ok {
			t.Fatalf("ValidCode(%q) = %v, want %v", tc.code, got, tc.ok)
		}
	}
}

func TestValidateRequest_ClosedSets(t *testing.T) {
	cases := []struct {
		name    string
		target  string
		channel string
		purpose string
		code    string
		ok      bool
	}{
		{"email_login", "alice@example.com", ChannelEmail, PurposeLogin, "", true},
		{"email_verify", "alice@example.com", ChannelEmail, PurposeVerifyEmail, "123456", true},
		{"sms_login", "+8613800138000", ChannelSMS, PurposeLogin, "", true},
		{"bad_channel", "alice@example.com", "push", PurposeLogin, "", false},
		{"bad_purpose", "alice@example.com", ChannelEmail, "passwordless", "", false},
		{"email_without_at", "alice.example.com", ChannelEmail, PurposeLogin, "", false},
		{"email_two_at", "a@b@c.com", ChannelEmail, PurposeLogin, "", false},
		{"email_no_dot_domain", "alice@localhost", ChannelEmail, PurposeLogin, "", false},
		{"email_space", "ali ce@example.com", ChannelEmail, PurposeLogin, "", false},
		{"phone_letters", "+861380013800a", ChannelSMS, PurposeLogin, "", false},
		{"phone_too_short", "12345", ChannelSMS, PurposeLogin, "", false},
		{"code_too_short", "alice@example.com", ChannelEmail, PurposeLogin, "12345", false},
		{"code_not_digits", "alice@example.com", ChannelEmail, PurposeLogin, "12345a", false},
	}
	for _, tc := range cases {
		err := ValidateRequest(tc.target, tc.channel, tc.purpose, tc.code)
		if (err == nil) != tc.ok {
			t.Fatalf("%s: ValidateRequest(...) = %v, want ok=%v", tc.name, err, tc.ok)
		}
		if err != nil && !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: error %v is not ErrInvalid", tc.name, err)
		}
	}
}

func TestHash_BindsPurposeAndTarget(t *testing.T) {
	base := Hash("123456", PurposeLogin, "alice@example.com")
	if base == Hash("123456", PurposeResetPassword, "alice@example.com") {
		t.Fatal("purpose is not bound into the hash")
	}
	if base == Hash("123456", PurposeLogin, "bob@example.com") {
		t.Fatal("target is not bound into the hash")
	}
	if !Equal(base, Hash("123456", PurposeLogin, "alice@example.com")) {
		t.Fatal("Equal disagrees with Hash")
	}
	if Equal(base, "deadbeef") {
		t.Fatal("Equal matched a different hash")
	}
}

func TestRenderMessage_EmailKeepsExistingCopy(t *testing.T) {
	message, err := RenderMessage(ChannelEmail, PurposeLogin, "alice@example.com", "654321", CodeTTL)
	if err != nil {
		t.Fatalf("render email: %v", err)
	}
	if message.Channel != ChannelEmail || message.To != "alice@example.com" || message.Purpose != PurposeLogin {
		t.Fatalf("message envelope = %+v", message)
	}
	if message.Subject != "Your sign-in code" {
		t.Fatalf("subject = %q", message.Subject)
	}
	want := "Your sign-in code code: 654321. It expires in 10 minutes and can be entered at most 5 times."
	if message.Body != want {
		t.Fatalf("email body changed:\n got: %q\nwant: %q", message.Body, want)
	}

	verify, err := RenderMessage(ChannelEmail, PurposeVerifyEmail, "bob@example.com", "123456", 5*time.Minute)
	if err != nil {
		t.Fatalf("render verify_email: %v", err)
	}
	if verify.Subject != "Verify your email address" {
		t.Fatalf("verify subject = %q", verify.Subject)
	}
	wantVerify := "Verify your email address code: 123456. It expires in 5 minutes and can be entered at most 5 times."
	if verify.Body != wantVerify {
		t.Fatalf("verify body = %q, want %q", verify.Body, wantVerify)
	}
}

func TestRenderMessage_SMSIsConciseCodeContent(t *testing.T) {
	message, err := RenderMessage(ChannelSMS, PurposeLogin, "+8613800138000", "654321", CodeTTL)
	if err != nil {
		t.Fatalf("render sms: %v", err)
	}
	if message.Channel != ChannelSMS || message.To != "+8613800138000" || message.Purpose != PurposeLogin {
		t.Fatalf("sms envelope = %+v", message)
	}
	if message.Subject != "" {
		t.Fatalf("sms subject = %q, want empty", message.Subject)
	}
	if message.Body != "Verification code: 654321. It expires in 10 minutes." {
		t.Fatalf("sms body = %q", message.Body)
	}
	if !strings.Contains(message.Body, "654321") || !strings.Contains(message.Body, "10 minutes") {
		t.Fatalf("sms body misses code or expiry: %q", message.Body)
	}
	if _, err := RenderMessage("push", PurposeLogin, "+8613800138000", "654321", CodeTTL); !errors.Is(err, ErrInvalid) {
		t.Fatalf("render unknown channel = %v, want ErrInvalid", err)
	}
}

type fakeSender struct {
	sent []Message
	err  error
}

func (f *fakeSender) Send(_ context.Context, message Message) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, message)
	return nil
}

var _ Sender = (*fakeSender)(nil)

func TestSend_DefaultOffAndInjectedSender(t *testing.T) {
	ctx := context.Background()
	sms, err := RenderMessage(ChannelSMS, PurposeLogin, "+8613800138000", "654321", CodeTTL)
	if err != nil {
		t.Fatalf("render sms: %v", err)
	}

	// Default config is off: the injected sender is never called.
	sender := &fakeSender{}
	if err := Send(ctx, DefaultConfig(), sender, sms); !errors.Is(err, ErrDisabled) {
		t.Fatalf("send with default config = %v, want ErrDisabled", err)
	}
	if len(sender.sent) != 0 {
		t.Fatalf("default-off send still reached the sender: %+v", sender.sent)
	}

	// Enabled, but the channel is outside the allowlist: still refused.
	emailOnly := Config{Enabled: true, Channels: []string{ChannelEmail}}
	if err := Send(ctx, emailOnly, sender, sms); !errors.Is(err, ErrDisabled) {
		t.Fatalf("send with sms outside allowlist = %v, want ErrDisabled", err)
	}
	if len(sender.sent) != 0 {
		t.Fatalf("disallowed channel reached the sender: %+v", sender.sent)
	}

	// Enabled channel with no sender: refused, never a fabricated transport.
	if err := Send(ctx, Config{Enabled: true}, nil, sms); !errors.Is(err, ErrInvalid) {
		t.Fatalf("send with nil sender = %v, want ErrInvalid", err)
	}

	// Explicitly enabled + injected sender delivers the rendered message once.
	if err := Send(ctx, Config{Enabled: true}, sender, sms); err != nil {
		t.Fatalf("send enabled sms: %v", err)
	}
	if len(sender.sent) != 1 || sender.sent[0] != sms {
		t.Fatalf("sender received %+v, want %+v", sender.sent, sms)
	}

	// A sender failure is surfaced unchanged.
	boom := errors.New("sms gateway down")
	failing := &fakeSender{err: boom}
	if err := Send(ctx, Config{Enabled: true}, failing, sms); !errors.Is(err, boom) {
		t.Fatalf("send with failing sender = %v, want gateway error", err)
	}
}