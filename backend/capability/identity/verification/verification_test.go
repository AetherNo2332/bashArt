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
