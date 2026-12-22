package admin

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/foundation/errclass"
)

func TestAdminPromoterSummary_ProjectsAffiliateFacts(t *testing.T) {
	reader := &fakeReader{
		code: "promo",
		bps:  1500,
		stats: api.ReferralStats{
			ReferredCount:               3,
			PaidInviteeCount:            1,
			CommissionCount:             2,
			TotalCommissionMicrocredits: *big.NewInt(4200),
		},
	}
	policy := &fakePolicy{settings: api.Settings{Enabled: true, Mode: api.ModeAssigned, RateBPS: 1000}}
	got, err := newT(t, reader, policy).Summary(context.Background(), "promoter-1")
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if got.UserID != "promoter-1" || got.Code != "promo" || got.RateBPS != 1500 || !got.Enabled || got.Mode != api.ModeAssigned {
		t.Fatalf("projection = %+v", got)
	}
	if got.Stats.ReferredCount != 3 || got.Stats.PaidInviteeCount != 1 || got.Stats.TotalCommissionMicrocredits.Sign() != 1 {
		t.Fatalf("stats = %+v", got.Stats)
	}
}

func TestAdminPromoterSummary_UsesPolicyRateWhenOverrideIsZero(t *testing.T) {
	reader := &fakeReader{code: "promo", bps: 0}
	policy := &fakePolicy{settings: api.Settings{Enabled: true, Mode: api.ModeAll, RateBPS: 1000}}
	got, err := newT(t, reader, policy).Summary(context.Background(), "promoter-2")
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if got.RateBPS != 1000 {
		t.Fatalf("rate = %d, want policy default 1000", got.RateBPS)
	}
}

func TestAdminPromoterSummary_EmptyProfileIsNotAnError(t *testing.T) {
	reader := &fakeReader{}
	policy := &fakePolicy{settings: api.Settings{Enabled: false, Mode: api.ModeAll, RateBPS: 1000}}
	got, err := newT(t, reader, policy).Summary(context.Background(), "not-a-promoter")
	if err != nil {
		t.Fatalf("empty profile must not fail: %v", err)
	}
	if got.UserID != "not-a-promoter" || got.Code != "" || got.RateBPS != 1000 || got.Enabled || got.Mode != api.ModeAll {
		t.Fatalf("empty profile projection = %+v", got)
	}
}

func TestAdminPromoterSummary_ClassifiesStoreFailures(t *testing.T) {
	cause := errors.New("disk gone")
	for _, tc := range []struct {
		name   string
		reader *fakeReader
		policy *fakePolicy
	}{
		{"profile", &fakeReader{profileErr: cause}, &fakePolicy{}},
		{"stats", &fakeReader{statsErr: cause}, &fakePolicy{}},
		{"policy", &fakeReader{}, &fakePolicy{err: cause}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newT(t, tc.reader, tc.policy).Summary(context.Background(), "promoter-3")
			if err == nil {
				t.Fatal("expected an error")
			}
			if errclass.ClassOf(err) != errclass.ClassUnavailable {
				t.Fatalf("class = %s, want unavailable", errclass.ClassOf(err))
			}
			if errclass.Code(err) != "affiliate.store" {
				t.Fatalf("code = %q, want affiliate.store", errclass.Code(err))
			}
			if !errors.Is(err, cause) {
				t.Fatalf("cause was not wrapped: %v", err)
			}
		})
	}
}
