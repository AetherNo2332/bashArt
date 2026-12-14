package internal

import (
	"bytes"
	"testing"
	"time"
)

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
		{"phone_login", "+8613800138000", ChannelSMS, PurposeLogin, "", true},
		{"bad_channel", "alice@example.com", "push", PurposeLogin, "", false},
		{"bad_purpose", "alice@example.com", ChannelEmail, "passwordless", "", false},
		{"email_without_at", "alice.example.com", ChannelEmail, PurposeLogin, "", false},
		{"email_two_at", "a@b@c.com", ChannelEmail, PurposeLogin, "", false},
		{"email_no_dot_domain", "alice@localhost", ChannelEmail, PurposeLogin, "", false},
		{"email_space", "ali ce@example.com", ChannelEmail, PurposeLogin, "", false},
		{"phone_letters", "+861380013800a", ChannelSMS, PurposeLogin, "", false},
		{"phone_too_short", "12345", ChannelSMS, PurposeLogin, "", false},
		{"code_ok", "alice@example.com", ChannelEmail, PurposeLogin, "123456", true},
		{"code_too_short", "alice@example.com", ChannelEmail, PurposeLogin, "12345", false},
		{"code_not_digits", "alice@example.com", ChannelEmail, PurposeLogin, "12345a", false},
	}
	for _, tc := range cases {
		err := ValidateRequest(tc.target, tc.channel, tc.purpose, tc.code)
		if (err == nil) != tc.ok {
			t.Fatalf("%s: ValidateRequest(...) = %v, want ok=%v", tc.name, err, tc.ok)
		}
	}
}

func TestDigits_IsSixDigits(t *testing.T) {
	code, err := Digits(bytes.NewReader(make([]byte, 64)))
	if err != nil {
		t.Fatalf("digits: %v", err)
	}
	if !ValidCode(code) {
		t.Fatalf("code %q is not six digits", code)
	}
	if code != "000000" {
		t.Fatalf("zero entropy code = %q", code)
	}
	if _, err := Digits(nil); err == nil {
		t.Fatal("nil entropy accepted")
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

func TestMessage_CarriesTheCodeAndExpiry(t *testing.T) {
	message := Message(PurposeLogin, "654321", CodeTTL)
	if !bytes.Contains([]byte(message), []byte("654321")) {
		t.Fatalf("message does not contain the code: %q", message)
	}
	if !bytes.Contains([]byte(message), []byte("10 minutes")) {
		t.Fatalf("message does not name the expiry: %q", message)
	}
	if CodeTTL != 10*time.Minute || MaxAttempts != 5 {
		t.Fatalf("code policy changed: ttl=%s attempts=%d", CodeTTL, MaxAttempts)
	}
}
