package billing

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"bashart/backend/capability/billing/api"
)

// TestNotifyRetryableError_OnlyDefinitiveRefusalsAreFinal pins the callback
// failure classification: the six documented refusals are final, while a store
// outage and any unclassified upstream error stay retryable (fail-closed: an
// ambiguous payment callback is never dropped).
func TestNotifyRetryableError_OnlyDefinitiveRefusalsAreFinal(t *testing.T) {
	final := []error{
		api.ErrInvalidRequest, api.ErrSignatureInvalid, api.ErrNotFound,
		api.ErrIllegalTransition, api.ErrRefundExceeds, api.ErrLimitExceeded,
	}
	for _, err := range final {
		if notifyRetryableError(err) {
			t.Errorf("%v was classified retryable; want final", err)
		}
		if notifyRetryableError(fmt.Errorf("wrapped: %w", err)) {
			t.Errorf("wrapped %v was classified retryable; want final", err)
		}
	}
	retryable := []error{
		api.ErrStoreUnavailable,
		api.ErrInsufficientCredits,
		errors.New("upstream timeout"),
		fmt.Errorf("wrapped: %w", api.ErrStoreUnavailable),
	}
	for _, err := range retryable {
		if !notifyRetryableError(err) {
			t.Errorf("%v was classified final; want retryable", err)
		}
	}
}

// TestNotifyErrorText_TruncatesByRune proves the last_error cap holds for
// multibyte errors without leaving an invalid UTF-8 prefix.
func TestNotifyErrorText_TruncatesByRune(t *testing.T) {
	if got := notifyErrorText(nil); got != "" {
		t.Fatalf("notifyErrorText(nil) = %q, want empty", got)
	}
	short := errors.New("short error")
	if got := notifyErrorText(short); got != short.Error() {
		t.Fatalf("notifyErrorText(short) = %q, want %q", got, short.Error())
	}
	got := notifyErrorText(errors.New(strings.Repeat("错", notifyErrorLimit+76)))
	if count := utf8.RuneCountInString(got); count != notifyErrorLimit {
		t.Fatalf("truncated error has %d runes, want %d", count, notifyErrorLimit)
	}
	if !utf8.ValidString(got) {
		t.Fatal("truncated error is not valid UTF-8")
	}
}

// TestNotificationInboxKey_FallsBackToConfiguredProviderAndProviderOrderID pins
// the inbox key: a callback that names its provider wins, otherwise the
// configured provider is used; an empty event id falls back to the provider
// order id so the unique (provider, provider_event_id) index stays usable.
func TestNotificationInboxKey_FallsBackToConfiguredProviderAndProviderOrderID(t *testing.T) {
	module := &Module{provider: "testpay"}
	cases := []struct {
		name         string
		notification api.Notification
		wantProvider string
		wantEventID  string
	}{
		{"event id wins", api.Notification{EventID: "evt-1", ProviderOrderID: "po-1"}, "testpay", "evt-1"},
		{"provider order fallback", api.Notification{ProviderOrderID: "po-1"}, "testpay", "po-1"},
		{"callback provider wins", api.Notification{Provider: "otherpay", EventID: " evt-2 ", ProviderOrderID: "po-2"}, "otherpay", "evt-2"},
		{"no key", api.Notification{}, "testpay", ""},
	}
	for _, tc := range cases {
		provider, eventID := module.notificationInboxKey(tc.notification)
		if provider != tc.wantProvider || eventID != tc.wantEventID {
			t.Errorf("%s: key = %q/%q, want %q/%q", tc.name, provider, eventID, tc.wantProvider, tc.wantEventID)
		}
	}
}
