package verification

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/verification/internal"
)

type fakeCodes struct {
	rows []api.Code
	now  func() time.Time
}

func (f *fakeCodes) Save(_ context.Context, code api.Code) error {
	f.rows = append(f.rows, code)
	return nil
}

func (f *fakeCodes) Latest(_ context.Context, target, purpose string) (api.Code, bool, error) {
	var found api.Code
	ok := false
	for _, row := range f.rows {
		if row.Target != target || row.Purpose != purpose {
			continue
		}
		if !ok || row.CreatedAt.After(found.CreatedAt) {
			found, ok = row, true
		}
	}
	return found, ok, nil
}

func (f *fakeCodes) Consume(_ context.Context, id string, matched bool, usedAt time.Time) (bool, error) {
	for i := range f.rows {
		row := &f.rows[i]
		if row.ID != id {
			continue
		}
		if !row.UsedAt.IsZero() || row.Attempts >= internal.MaxAttempts {
			return false, nil
		}
		row.Attempts++
		if matched {
			row.UsedAt = usedAt.UTC()
		}
		return true, nil
	}
	return false, nil
}

type fakeCounter struct {
	counts map[string]int64
	forced map[string]int64
}

func (f *fakeCounter) Increment(_ context.Context, key string, _ time.Duration) (int64, error) {
	if f.forced != nil {
		if value, ok := f.forced[key]; ok {
			return value, nil
		}
	}
	f.counts[key]++
	return f.counts[key], nil
}

type fakeSender struct{ delivered []api.Delivery }

func (f *fakeSender) Deliver(_ context.Context, delivery api.Delivery) error {
	f.delivered = append(f.delivered, delivery)
	return nil
}

type fakePolicy struct {
	allowed bool
	err     error
}

func (f fakePolicy) EmailAllowed(_ context.Context, _ string) (bool, error) {
	return f.allowed, f.err
}

// fakePorts is the one value that satisfies the single Ports interface: the four
// fakes are embedded, so the invariant test proves the merged port surface the
// same way assembly joins the api implementations.
type fakePorts struct {
	*fakeCodes
	*fakeCounter
	*fakeSender
	*fakePolicy
}

type harness struct {
	verification *T
	codes        *fakeCodes
	counter      *fakeCounter
	sender       *fakeSender
	policy       *fakePolicy
	now          time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	h := &harness{
		now:     now,
		codes:   &fakeCodes{},
		counter: &fakeCounter{counts: map[string]int64{}, forced: map[string]int64{}},
		sender:  &fakeSender{},
		policy:  &fakePolicy{allowed: true},
	}
	h.codes.now = func() time.Time { return h.now }
	probe, err := New(Deps{
		Ports: fakePorts{fakeCodes: h.codes, fakeCounter: h.counter, fakeSender: h.sender, fakePolicy: h.policy},
		Now:   func() time.Time { return h.now },
		NewID: func() (string, error) { return "code-1", nil },
		Rand:  bytes.NewReader(make([]byte, 64)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	h.verification = probe
	return h
}

func (h *harness) issue(t *testing.T, purpose string) api.Challenge {
	t.Helper()
	challenge, err := h.verification.Issue(context.Background(), Request{
		Target:  "alice@example.com",
		Channel: internal.ChannelEmail,
		Purpose: purpose,
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	return challenge
}

func (h *harness) redeem(code, purpose string) error {
	return h.verification.Redeem(context.Background(), Request{
		Target:  "alice@example.com",
		Channel: internal.ChannelEmail,
		Purpose: purpose,
		Code:    code,
	})
}

func TestIssue_StoresOnlyTheHashAndDeliversOnce(t *testing.T) {
	h := newHarness(t)
	h.issue(t, internal.PurposeLogin)
	if len(h.sender.delivered) != 1 {
		t.Fatalf("deliveries = %d", len(h.sender.delivered))
	}
	delivery := h.sender.delivered[0]
	if delivery.To != "alice@example.com" || delivery.Channel != internal.ChannelEmail {
		t.Fatalf("delivery = %+v", delivery)
	}
	if !strings.Contains(delivery.Body, "000000") {
		t.Fatalf("delivery body misses the code: %q", delivery.Body)
	}
	if len(h.codes.rows) != 1 {
		t.Fatalf("stored rows = %d", len(h.codes.rows))
	}
	stored := h.codes.rows[0]
	if stored.CodeHash == "" || strings.Contains(stored.CodeHash, "000000") {
		t.Fatalf("stored code hash is not a hash: %q", stored.CodeHash)
	}
	if stored.CodeHash != internal.Hash("000000", internal.PurposeLogin, "alice@example.com") {
		t.Fatal("stored hash is not bound to purpose+target")
	}
	if stored.Attempts != 0 || !stored.UsedAt.IsZero() {
		t.Fatalf("stored row = %+v", stored)
	}
}

func TestRedeem_AcceptsOnceThenRejectsReuse(t *testing.T) {
	h := newHarness(t)
	h.issue(t, internal.PurposeLogin)
	if err := h.redeem("000000", internal.PurposeLogin); err != nil {
		t.Fatalf("redeem: %v", err)
	}
	if err := h.redeem("000000", internal.PurposeLogin); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("second redeem = %v", err)
	}
}

func TestRedeem_StopsAfterFiveAttempts(t *testing.T) {
	h := newHarness(t)
	h.issue(t, internal.PurposeLogin)
	for i := 0; i < internal.MaxAttempts; i++ {
		if err := h.redeem("999999", internal.PurposeLogin); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("attempt %d = %v", i+1, err)
		}
	}
	if got := h.codes.rows[0].Attempts; got != internal.MaxAttempts {
		t.Fatalf("attempts = %d, want %d", got, internal.MaxAttempts)
	}
	if err := h.redeem("000000", internal.PurposeLogin); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("sixth attempt = %v", err)
	}
	if !h.codes.rows[0].UsedAt.IsZero() {
		t.Fatal("exhausted code was marked used")
	}
}

func TestIssue_ThrottleIsShared(t *testing.T) {
	cases := []struct {
		name   string
		forced func() map[string]int64
	}{
		{"cooldown", func() map[string]int64 {
			return map[string]int64{internal.CooldownKey(internal.ChannelEmail, "alice@example.com"): 2}
		}},
		{"hour_limit", func() map[string]int64 {
			return map[string]int64{internal.HourKey("alice@example.com"): internal.HourLimit + 1}
		}},
		{"day_limit", func() map[string]int64 {
			return map[string]int64{internal.DayKey("alice@example.com"): internal.DayLimit + 1}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.counter.forced = tc.forced()
			_, err := h.verification.Issue(context.Background(), Request{
				Target:  "alice@example.com",
				Channel: internal.ChannelEmail,
				Purpose: internal.PurposeLogin,
			})
			if !errors.Is(err, api.ErrRateLimited) {
				t.Fatalf("want ErrRateLimited, got %v", err)
			}
			if len(h.sender.delivered) != 0 || len(h.codes.rows) != 0 {
				t.Fatal("throttled request still stored or delivered a code")
			}
		})
	}
}

func TestIssue_RejectsDisallowedEmailDomain(t *testing.T) {
	h := newHarness(t)
	h.policy.allowed = false
	_, err := h.verification.Issue(context.Background(), Request{
		Target:  "alice@example.com",
		Channel: internal.ChannelEmail,
		Purpose: internal.PurposeLogin,
	})
	if !errors.Is(err, api.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	if len(h.codes.rows) != 0 {
		t.Fatal("disallowed domain stored a code")
	}
}

func TestRedeem_RejectsExpiredCode(t *testing.T) {
	h := newHarness(t)
	h.issue(t, internal.PurposeLogin)
	h.now = h.now.Add(internal.CodeTTL + time.Second)
	if err := h.redeem("000000", internal.PurposeLogin); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("expired code = %v", err)
	}
}

func TestNew_RequiresEveryPort(t *testing.T) {
	_, err := New(Deps{})
	if !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing ports accepted: %v", err)
	}
	_, err = New(Deps{
		Ports: fakePorts{fakeCodes: &fakeCodes{}, fakeCounter: &fakeCounter{}, fakeSender: &fakeSender{}, fakePolicy: &fakePolicy{}},
		Now:   time.Now, NewID: func() (string, error) { return "x", nil },
	})
	if !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing entropy accepted: %v", err)
	}
}

// TestIssue_PersistsBindingAndRedeemRequiresExactMatch is the code-binding
// invariant: user, session and credential snapshot are stored on the row and a
// redeem that carries a different binding (or none at all) is refused without
// spending an attempt of the real owner's code.
func TestIssue_PersistsBindingAndRedeemRequiresExactMatch(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	challenge, err := h.verification.Issue(ctx, Request{
		UserID: "u1", SessionID: "s1", CredentialHash: "cred-1",
		Target: "alice@example.com", Channel: internal.ChannelEmail, Purpose: internal.PurposeChangeEmail,
	})
	if err != nil {
		t.Fatalf("issue bound code: %v", err)
	}
	if challenge.ID != "code-1" || challenge.Purpose != internal.PurposeChangeEmail {
		t.Fatalf("challenge = %+v", challenge)
	}
	if len(h.codes.rows) != 1 {
		t.Fatalf("stored rows = %d", len(h.codes.rows))
	}
	stored := h.codes.rows[0]
	if stored.UserID != "u1" || stored.SessionID != "s1" || stored.CredentialHash != "cred-1" {
		t.Fatalf("stored binding = user %q session %q credential %q", stored.UserID, stored.SessionID, stored.CredentialHash)
	}

	base := Request{
		Target: "alice@example.com", Channel: internal.ChannelEmail,
		Purpose: internal.PurposeChangeEmail, Code: "000000",
	}
	// No binding at all: an anonymous request cannot redeem an account-bound code.
	if err := h.verification.Redeem(ctx, base); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unbound redeem of a bound code = %v, want ErrInvalid", err)
	}
	// Wrong user, wrong session and wrong credential each fail.
	wrongs := []struct {
		name string
		req  Request
	}{
		{"user", withBinding(base, "u2", "s1", "cred-1")},
		{"session", withBinding(base, "u1", "s2", "cred-1")},
		{"credential", withBinding(base, "u1", "s1", "cred-2")},
		{"empty_credential", withBinding(base, "u1", "s1", "")},
	}
	for _, tc := range wrongs {
		t.Run(tc.name, func(t *testing.T) {
			if err := h.verification.Redeem(ctx, tc.req); !errors.Is(err, api.ErrInvalid) {
				t.Fatalf("mismatched binding = %v, want ErrInvalid", err)
			}
		})
	}
	if h.codes.rows[0].Attempts != 0 || !h.codes.rows[0].UsedAt.IsZero() {
		t.Fatalf("mismatched bindings spent the owner's attempt: %+v", h.codes.rows[0])
	}

	right := withBinding(base, "u1", "s1", "cred-1")
	if err := h.verification.Redeem(ctx, right); err != nil {
		t.Fatalf("redeem with the exact binding: %v", err)
	}
	if err := h.verification.Redeem(ctx, right); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("replay with the exact binding = %v, want ErrInvalid", err)
	}

	// A reset-style binding has no session: the empty session must match the
	// row's empty session while the user and credential still have to match.
	h2 := newHarness(t)
	if _, err := h2.verification.Issue(ctx, Request{
		UserID: "u1", CredentialHash: "cred-r",
		Target: "alice@example.com", Channel: internal.ChannelEmail, Purpose: internal.PurposeResetPassword,
	}); err != nil {
		t.Fatalf("issue reset code: %v", err)
	}
	resetBase := Request{
		Target: "alice@example.com", Channel: internal.ChannelEmail,
		Purpose: internal.PurposeResetPassword, Code: "000000",
	}
	if err := h2.verification.Redeem(ctx, Request{
		UserID: "u1", CredentialHash: "cred-other",
		Target: resetBase.Target, Channel: resetBase.Channel, Purpose: resetBase.Purpose, Code: resetBase.Code,
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("reset code with a stale credential = %v, want ErrInvalid", err)
	}
	if err := h2.verification.Redeem(ctx, Request{
		UserID: "u1", CredentialHash: "cred-r",
		Target: resetBase.Target, Channel: resetBase.Channel, Purpose: resetBase.Purpose, Code: resetBase.Code,
	}); err != nil {
		t.Fatalf("reset code with its exact binding: %v", err)
	}
}

// TestRedeem_RejectsUnboundCodeForBoundRequest covers the legacy row shape: a
// code stored without an account binding can never be redeemed by a request
// that presents one.
func TestRedeem_RejectsUnboundCodeForBoundRequest(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.issue(t, internal.PurposeResetPassword) // unbound row
	err := h.verification.Redeem(ctx, Request{
		UserID: "u1", CredentialHash: "cred-1",
		Target: "alice@example.com", Channel: internal.ChannelEmail,
		Purpose: internal.PurposeResetPassword, Code: "000000",
	})
	if !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bound request on an unbound code = %v, want ErrInvalid", err)
	}
	if h.codes.rows[0].Attempts != 0 || !h.codes.rows[0].UsedAt.IsZero() {
		t.Fatalf("unbound code was spent by a bound request: %+v", h.codes.rows[0])
	}
}

// TestIssue_FakeRunsTheSharedThrottleWithoutStoringOrDelivering proves the fake
// ticket is not a shortcut: it validates and throttles like a real send, but
// stores no row, delivers nothing and cannot be redeemed.
func TestIssue_FakeRunsTheSharedThrottleWithoutStoringOrDelivering(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	request := Request{
		Target: "ghost@example.com", Channel: internal.ChannelEmail,
		Purpose: internal.PurposeResetPassword, Fake: true,
	}
	challenge, err := h.verification.Issue(ctx, request)
	if err != nil {
		t.Fatalf("fake issue: %v", err)
	}
	if challenge.ID == "" || challenge.Target != "ghost@example.com" ||
		challenge.Channel != internal.ChannelEmail || challenge.Purpose != internal.PurposeResetPassword ||
		challenge.ExpiresAt.IsZero() {
		t.Fatalf("fake challenge = %+v", challenge)
	}
	if len(h.codes.rows) != 0 {
		t.Fatalf("fake issue stored %d rows", len(h.codes.rows))
	}
	if len(h.sender.delivered) != 0 {
		t.Fatalf("fake issue delivered %d messages", len(h.sender.delivered))
	}
	if got := h.counter.counts[internal.CooldownKey(internal.ChannelEmail, "ghost@example.com")]; got != 1 {
		t.Fatalf("fake issue did not use the shared throttle: cooldown counter = %d", got)
	}
	if _, err := h.verification.Issue(ctx, request); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("second fake issue = %v, want ErrRateLimited", err)
	}
	if err := h.verification.Redeem(ctx, Request{
		Target: "ghost@example.com", Channel: internal.ChannelEmail,
		Purpose: internal.PurposeResetPassword, Code: "000000",
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("redeeming a fake ticket = %v, want ErrInvalid", err)
	}
	// The fake path still rejects a malformed target before minting anything.
	h2 := newHarness(t)
	if _, err := h2.verification.Issue(ctx, Request{
		Target: "not-an-email", Channel: internal.ChannelEmail,
		Purpose: internal.PurposeResetPassword, Fake: true,
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("fake issue with a malformed target = %v, want ErrInvalid", err)
	}
}

func withBinding(base Request, userID, sessionID, credentialHash string) Request {
	base.UserID = userID
	base.SessionID = sessionID
	base.CredentialHash = credentialHash
	return base
}
