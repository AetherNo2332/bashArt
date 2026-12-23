package infra

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// BillingProvider is operational configuration, never a capability default: the
// server injects it into billing.New so the provider name comes from config.
// When BASHART_BILLING_PROVIDER is unset, billing is still wired but runs with
// the fail-closed gateway under the "disabled" provider name.
func TestLoadConfig_BillingProviderDefaultsToDisabled(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.BillingProvider != "disabled" {
		t.Fatalf("BillingProvider = %q, want %q", cfg.BillingProvider, "disabled")
	}
}

func TestLoadConfig_BillingProviderFromEnv(t *testing.T) {
	cfg, err := LoadConfig(func(key string) string {
		if key == "BASHART_BILLING_PROVIDER" {
			return "test-provider"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.BillingProvider != "test-provider" {
		t.Fatalf("BillingProvider = %q, want %q", cfg.BillingProvider, "test-provider")
	}
}

// A whitespace-only value is not a provider name; it falls back to the same
// fail-closed default as an unset variable instead of reaching payment.New.
func TestLoadConfig_BillingProviderWhitespaceFallsBackToDisabled(t *testing.T) {
	cfg, err := LoadConfig(func(key string) string {
		if key == "BASHART_BILLING_PROVIDER" {
			return "   "
		}
		return ""
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.BillingProvider != "disabled" {
		t.Fatalf("BillingProvider = %q, want %q", cfg.BillingProvider, "disabled")
	}
}

// A Config built by hand cannot skip the provider either: Validate rejects an
// empty BillingProvider before BuildSlice1 would fail later at payment.New.
func TestConfig_ValidateRequiresBillingProvider(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	cfg.BillingProvider = ""
	err = cfg.Validate()
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
	if !strings.Contains(err.Error(), "BillingProvider is required") {
		t.Fatalf("err = %v, want it to name BillingProvider", err)
	}
}

// lookupFrom reads a fixed map and returns "" for everything else, like an
// environment with only the named variables set.
func lookupFrom(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

// An entirely unset SMTP block is valid: mail is simply not configured, and
// identity keeps its fail-closed 503 path instead of guessing a server.
func TestLoadConfig_SMTPDefaultsToEmpty(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.SMTP != (SMTPConfig{}) {
		t.Fatalf("SMTP = %+v, want the zero value (mail disabled)", cfg.SMTP)
	}
	if mailer, err := NewSMTPMailer(cfg.SMTP); err != nil || mailer != nil {
		t.Fatalf("NewSMTPMailer(empty) = (%v, %v), want (nil, nil)", mailer, err)
	}
}

// Whitespace-only values are unset, not a server named "   ".
func TestLoadConfig_SMTPWhitespaceOnlyIsDisabled(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_SMTP_HOST":     "  ",
		"BASHART_SMTP_PORT":     " ",
		"BASHART_SMTP_USERNAME": "\t",
		"BASHART_SMTP_PASSWORD": " ",
		"BASHART_SMTP_FROM":     " ",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.SMTP != (SMTPConfig{}) {
		t.Fatalf("SMTP = %+v, want the zero value", cfg.SMTP)
	}
}

// All five variables are read into Config.SMTP and survive validation.
func TestLoadConfig_SMTPFromEnv(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_SMTP_HOST":     "smtp.example.com",
		"BASHART_SMTP_PORT":     "587",
		"BASHART_SMTP_USERNAME": "mailer",
		"BASHART_SMTP_PASSWORD": "s3cret-password",
		"BASHART_SMTP_FROM":     "bashart <noreply@example.com>",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := SMTPConfig{
		Host:     "smtp.example.com",
		Port:     587,
		Username: "mailer",
		Password: "s3cret-password",
		From:     "bashart <noreply@example.com>",
	}
	if cfg.SMTP != want {
		t.Fatalf("SMTP = %+v, want %+v", cfg.SMTP, want)
	}
	// The configured block builds a real adapter; nothing dials at construction.
	mailer, err := NewSMTPMailer(cfg.SMTP)
	if err != nil || mailer == nil {
		t.Fatalf("NewSMTPMailer(configured) = (%v, %v), want a mailer", mailer, err)
	}
}

// Host + Port + From is a complete unauthenticated relay block; Username and
// Password are an optional pair, so both empty is valid.
func TestLoadConfig_SMTPWithoutCredentialsIsComplete(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_SMTP_HOST": "smtp.example.com",
		"BASHART_SMTP_PORT": "25",
		"BASHART_SMTP_FROM": "noreply@example.com",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.SMTP.Host != "smtp.example.com" || cfg.SMTP.Port != 25 || cfg.SMTP.From != "noreply@example.com" {
		t.Fatalf("SMTP = %+v, want host/port/from from env", cfg.SMTP)
	}
	if cfg.SMTP.Username != "" || cfg.SMTP.Password != "" {
		t.Fatalf("SMTP credentials = %q/%q, want both empty", cfg.SMTP.Username, cfg.SMTP.Password)
	}
}

// A password can contain meaningful leading/trailing spaces; it is the one SMTP
// field that is read verbatim.
func TestLoadConfig_SMTPPasswordIsKeptVerbatim(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_SMTP_HOST":     "smtp.example.com",
		"BASHART_SMTP_PORT":     "587",
		"BASHART_SMTP_USERNAME": "mailer",
		"BASHART_SMTP_PASSWORD": "  spaced secret  ",
		"BASHART_SMTP_FROM":     "noreply@example.com",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.SMTP.Password != "  spaced secret  " {
		t.Fatalf("SMTP.Password = %q, want the value verbatim", cfg.SMTP.Password)
	}
}

// The port must parse as an integer in 1..65535.
func TestLoadConfig_SMTPPortMustBeInRange(t *testing.T) {
	for _, raw := range []string{"0", "-1", "65536", "not-a-number", "58 7"} {
		t.Run(raw, func(t *testing.T) {
			_, err := LoadConfig(lookupFrom(map[string]string{
				"BASHART_SMTP_HOST": "smtp.example.com",
				"BASHART_SMTP_PORT": raw,
				"BASHART_SMTP_FROM": "noreply@example.com",
			}))
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("BASHART_SMTP_PORT=%q: err = %v, want ErrInvalidConfig", raw, err)
			}
			if !strings.Contains(err.Error(), "BASHART_SMTP_PORT") {
				t.Fatalf("BASHART_SMTP_PORT=%q: err = %v, want it to name the variable", raw, err)
			}
		})
	}
	for _, raw := range []string{"1", "65535"} {
		t.Run("accepted/"+raw, func(t *testing.T) {
			cfg, err := LoadConfig(lookupFrom(map[string]string{
				"BASHART_SMTP_HOST": "smtp.example.com",
				"BASHART_SMTP_PORT": raw,
				"BASHART_SMTP_FROM": "noreply@example.com",
			}))
			if err != nil {
				t.Fatalf("BASHART_SMTP_PORT=%q rejected: %v", raw, err)
			}
			if cfg.SMTP.Port < 1 || cfg.SMTP.Port > 65535 {
				t.Fatalf("SMTP.Port = %d after BASHART_SMTP_PORT=%q", cfg.SMTP.Port, raw)
			}
		})
	}
}

// A partially populated SMTP block is a configuration error: the process must
// not start expecting mail and then fail only at the first verification code.
func TestLoadConfig_SMTPPartialConfigRejected(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"host only", map[string]string{"BASHART_SMTP_HOST": "smtp.example.com"}},
		{"host and port without from", map[string]string{
			"BASHART_SMTP_HOST": "smtp.example.com", "BASHART_SMTP_PORT": "587",
		}},
		{"from only", map[string]string{"BASHART_SMTP_FROM": "noreply@example.com"}},
		{"host and from without port", map[string]string{
			"BASHART_SMTP_HOST": "smtp.example.com", "BASHART_SMTP_FROM": "noreply@example.com",
		}},
		{"port only", map[string]string{"BASHART_SMTP_PORT": "587"}},
		{"username without password", map[string]string{
			"BASHART_SMTP_HOST": "smtp.example.com", "BASHART_SMTP_PORT": "587",
			"BASHART_SMTP_FROM": "noreply@example.com", "BASHART_SMTP_USERNAME": "mailer",
		}},
		{"password without username", map[string]string{
			"BASHART_SMTP_HOST": "smtp.example.com", "BASHART_SMTP_PORT": "587",
			"BASHART_SMTP_FROM": "noreply@example.com", "BASHART_SMTP_PASSWORD": "secret",
		}},
		{"from is not an address", map[string]string{
			"BASHART_SMTP_HOST": "smtp.example.com", "BASHART_SMTP_PORT": "587",
			"BASHART_SMTP_FROM": "not-an-address",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := LoadConfig(lookupFrom(tc.env))
			if err == nil {
				t.Fatalf("LoadConfig accepted a partial SMTP block: %+v", cfg.SMTP)
			}
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
			if !strings.Contains(err.Error(), "SMTP") {
				t.Fatalf("err = %v, want it to name the SMTP block", err)
			}
		})
	}
}

// A hand-built Config cannot skip the SMTP check either.
func TestConfig_ValidateRejectsPartialSMTP(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	cfg.SMTP = SMTPConfig{Host: "smtp.example.com"}
	err = cfg.Validate()
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
	cfg.SMTP = SMTPConfig{Host: "smtp.example.com", Port: 587, From: "noreply@example.com"}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("complete SMTP block rejected by Validate: %v", err)
	}
}

// TestThresholdsFromConfig: the two billing clocks default to 15m / 40m, accept
// positive Go durations from the environment and reject malformed, zero or
// negative values before anything is wired.
func TestThresholdsFromConfig(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if DefaultBillingReviewStaleAfter != 15*time.Minute {
		t.Fatalf("DefaultBillingReviewStaleAfter = %s, want 15m", DefaultBillingReviewStaleAfter)
	}
	if cfg.BillingReviewStaleAfter != 15*time.Minute {
		t.Fatalf("default BillingReviewStaleAfter = %s, want 15m", cfg.BillingReviewStaleAfter)
	}
	if DefaultBillingAutoRefundCutoff != 40*time.Minute {
		t.Fatalf("DefaultBillingAutoRefundCutoff = %s, want 40m", DefaultBillingAutoRefundCutoff)
	}
	if cfg.BillingAutoRefundCutoff != 40*time.Minute {
		t.Fatalf("default BillingAutoRefundCutoff = %s, want 40m", cfg.BillingAutoRefundCutoff)
	}

	overridden, err := LoadConfig(lookupFrom(map[string]string{
		"BASHART_BILLING_REVIEW_STALE_AFTER": "20m",
		"BASHART_BILLING_AUTO_REFUND_CUTOFF": "55m30s",
	}))
	if err != nil {
		t.Fatalf("load overrides: %v", err)
	}
	if overridden.BillingReviewStaleAfter != 20*time.Minute {
		t.Fatalf("BillingReviewStaleAfter = %s, want 20m", overridden.BillingReviewStaleAfter)
	}
	if overridden.BillingAutoRefundCutoff != 55*time.Minute+30*time.Second {
		t.Fatalf("BillingAutoRefundCutoff = %s, want 55m30s", overridden.BillingAutoRefundCutoff)
	}

	for _, name := range []string{"BASHART_BILLING_REVIEW_STALE_AFTER", "BASHART_BILLING_AUTO_REFUND_CUTOFF"} {
		for _, raw := range []string{"not-a-duration", "0s", "-5m"} {
			t.Run(name+"/"+raw, func(t *testing.T) {
				_, err := LoadConfig(lookupFrom(map[string]string{name: raw}))
				if err == nil {
					t.Fatalf("%s=%q accepted", name, raw)
				}
				if !errors.Is(err, ErrInvalidConfig) {
					t.Fatalf("%s=%q: err = %v, want ErrInvalidConfig", name, raw, err)
				}
				if !strings.Contains(err.Error(), name) {
					t.Fatalf("%s=%q: err = %v, want it to name the variable", name, raw, err)
				}
			})
		}
	}
}

// A hand-built Config cannot skip the clock checks either.
func TestConfig_ValidateRejectsNonPositiveBillingThresholds(t *testing.T) {
	base, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	cfg := base
	cfg.BillingReviewStaleAfter = 0
	if err := cfg.Validate(); !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), "BillingReviewStaleAfter") {
		t.Fatalf("zero ReviewStaleAfter: err = %v, want ErrInvalidConfig naming the clock", err)
	}
	cfg = base
	cfg.BillingAutoRefundCutoff = -time.Second
	if err := cfg.Validate(); !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), "BillingAutoRefundCutoff") {
		t.Fatalf("negative AutoRefundCutoff: err = %v, want ErrInvalidConfig naming the clock", err)
	}
}

// BASHART_TIMEZONE is validated at load time: the default is the documented
// Asia/Shanghai zone and an unknown zone stops startup.
func TestLoadConfig_TimezoneIsValidated(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.Timezone != DefaultTimezone {
		t.Fatalf("default Timezone = %q, want %q", cfg.Timezone, DefaultTimezone)
	}
	cfg, err = LoadConfig(lookupFrom(map[string]string{"BASHART_TIMEZONE": "UTC"}))
	if err != nil {
		t.Fatalf("load UTC: %v", err)
	}
	if cfg.Timezone != "UTC" {
		t.Fatalf("Timezone = %q, want UTC", cfg.Timezone)
	}
	_, err = LoadConfig(lookupFrom(map[string]string{"BASHART_TIMEZONE": "Not/AZone"}))
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("unknown timezone err = %v, want ErrInvalidConfig", err)
	}
	if !strings.Contains(err.Error(), "unknown timezone") {
		t.Fatalf("unknown timezone err = %v, want it to name the timezone", err)
	}
}

// The Redis driver defaults to "redis": an entirely empty environment still
// loads successfully (Addr stays empty on purpose — the RESP factory owns the
// Addr requirement, not Validate).
func TestLoadConfig_RedisDriverDefaultsToRedis(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load with empty env: %v", err)
	}
	if cfg.Redis.Driver != "redis" {
		t.Fatalf("Redis.Driver = %q, want %q", cfg.Redis.Driver, "redis")
	}
}

// BASHART_REDIS_DRIVER=memory is a supported, in-process mode.
func TestLoadConfig_RedisDriverFromEnv(t *testing.T) {
	cfg, err := LoadConfig(lookupFrom(map[string]string{"BASHART_REDIS_DRIVER": "memory"}))
	if err != nil {
		t.Fatalf("load driver=memory: %v", err)
	}
	if cfg.Redis.Driver != "memory" {
		t.Fatalf("Redis.Driver = %q, want %q", cfg.Redis.Driver, "memory")
	}
}

// Any other driver name fails closed at configuration time, before the
// composition root can wire a backend nobody implemented.
func TestLoadConfig_RedisDriverRejectsUnknown(t *testing.T) {
	_, err := LoadConfig(lookupFrom(map[string]string{"BASHART_REDIS_DRIVER": "bogus"}))
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
	if !strings.Contains(err.Error(), "Redis.Driver") {
		t.Fatalf("err = %v, want it to name Redis.Driver", err)
	}
}

// BASHART_CREDENTIAL_KEY is optional to LoadConfig so config-only callers keep
// working, and startup (main.run) refuses to serve without it. When present it
// must decode to exactly 32 bytes; anything else fails closed naming the var.
func TestLoadConfig_CredentialKey(t *testing.T) {
	cfg, err := LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatalf("load without credential key: %v", err)
	}
	if cfg.CredentialKey != nil {
		t.Fatalf("CredentialKey = %v, want nil when unset", cfg.CredentialKey)
	}

	raw := strings.Repeat("ab", 32)
	cfg, err = LoadConfig(lookupFrom(map[string]string{"BASHART_CREDENTIAL_KEY": " " + raw + " "}))
	if err != nil {
		t.Fatalf("load with valid credential key: %v", err)
	}
	if len(cfg.CredentialKey) != 32 || cfg.CredentialKey[0] != 0xab || cfg.CredentialKey[31] != 0xab {
		t.Fatalf("CredentialKey = %x, want 32 bytes of 0xab", cfg.CredentialKey)
	}

	for _, bad := range []string{"abcd", strings.Repeat("zz", 32), strings.Repeat("ab", 31)} {
		_, err := LoadConfig(lookupFrom(map[string]string{"BASHART_CREDENTIAL_KEY": bad}))
		if !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("BASHART_CREDENTIAL_KEY=%q error = %v, want ErrInvalidConfig", bad, err)
		}
		if !strings.Contains(err.Error(), "BASHART_CREDENTIAL_KEY") {
			t.Fatalf("error = %v, want it to name BASHART_CREDENTIAL_KEY", err)
		}
	}
}
