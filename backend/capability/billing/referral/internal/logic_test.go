package internal

import (
	"errors"
	"math/big"
	"testing"

	"bashart/backend/capability/billing/api"
)

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

// TestCommission_TruncatesOnce is the basis-point arithmetic.
func TestCommission_TruncatesOnce(t *testing.T) {
	cases := []struct {
		base int64
		bps  int64
		want int64
	}{
		{10_000, 1500, 1500},
		{1, 1500, 0},
		{333, 3333, 110}, // 333*3333/10000 = 1,109,889/10,000 = 110
		{1_000_000_000_000, 500, 50_000_000_000},
		{100, 0, 0},
		{100, 10_000, 100},
	}
	for _, tc := range cases {
		got, err := Commission(bigOf(tc.base), tc.bps)
		if err != nil {
			t.Errorf("base %d bps %d: %v", tc.base, tc.bps, err)
			continue
		}
		if got.Int64() != tc.want {
			t.Errorf("base %d bps %d = %d, want %d", tc.base, tc.bps, got.Int64(), tc.want)
		}
	}
	if _, err := Commission(bigOf(-1), 100); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative base accepted: %v", err)
	}
	if _, err := Commission(bigOf(100), 10_001); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("bps above 100%% accepted: %v", err)
	}
}

// TestValidateCommission_RejectsSelfCommission keeps a user from paying
// themselves.
func TestValidateCommission_RejectsSelfCommission(t *testing.T) {
	if err := ValidateCommission("r", "f", "o", bigOf(100), 100); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	cases := []struct{ referrer, referred, order string }{
		{"", "f", "o"},
		{"r", "", "o"},
		{"r", "f", ""},
		{"r", "r", "o"},
	}
	for _, tc := range cases {
		if err := ValidateCommission(tc.referrer, tc.referred, tc.order, bigOf(100), 100); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("%v accepted: %v", tc, err)
		}
	}
}

// TestValidateBind_RequiresBothSides keeps a half binding out.
func TestValidateBind_RequiresBothSides(t *testing.T) {
	if err := ValidateBind("code", "user"); err != nil {
		t.Fatalf("valid bind rejected: %v", err)
	}
	if err := ValidateBind("", "user"); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("empty code accepted: %v", err)
	}
	if err := ValidateBind("code", " "); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("empty user accepted: %v", err)
	}
}

// TestReference_IsOnePerOrder is the commission idempotency key.
func TestReference_IsOnePerOrder(t *testing.T) {
	if got := Reference("o1"); got != "referral_commission:o1" {
		t.Fatalf("reference = %q", got)
	}
	if Reference("o1") == Reference("o2") {
		t.Fatal("reference keys collide")
	}
}

// TestStoreError_IsClassified keeps the sentinel stable.
func TestStoreError_IsClassified(t *testing.T) {
	if StoreError(nil) != nil {
		t.Fatal("nil must stay nil")
	}
	if !errors.Is(StoreError(errors.New("boom")), api.ErrStoreUnavailable) {
		t.Fatal("store error is unclassified")
	}
	if StoreError(api.ErrStoreUnavailable) != api.ErrStoreUnavailable {
		t.Fatal("already-classified error re-wrapped")
	}
}

// TestNormalizeCode_TrimsAndLowers keeps referral codes case-insensitive.
func TestNormalizeCode_TrimsAndLowers(t *testing.T) {
	if got := NormalizeCode("  ProMo  "); got != "promo" {
		t.Fatalf("normalized = %q", got)
	}
	if got := NormalizeCode(""); got != "" {
		t.Fatalf("empty code = %q", got)
	}
}
