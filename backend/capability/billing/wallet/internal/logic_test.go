package internal

import (
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

// TestIncomeTypes_IsTheSevenTypeAggregate is the documented income definition.
func TestIncomeTypes_IsTheSevenTypeAggregate(t *testing.T) {
	want := []string{
		EntryTypeRedeem, EntryTypeAdminGrant, EntryTypeAdminAdjustment,
		EntryTypeSignupBonus, EntryTypeCheckinBonus, EntryTypePaymentTopup,
		EntryTypeReferralCommission,
	}
	got := IncomeTypes()
	if len(got) != len(want) {
		t.Fatalf("income types = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("income[%d] = %q, want %q", i, got[i], want[i])
		}
		if !IsIncome(want[i]) {
			t.Fatalf("%q is not income", want[i])
		}
	}
	for _, expense := range []string{EntryTypeOrderReserve, EntryTypeOrderSettle, EntryTypeOrderRefund, "mystery"} {
		if IsIncome(expense) {
			t.Fatalf("%q leaked into income", expense)
		}
	}
}

// TestResolveFilter_MapsTheThreeShapes is the filter口径 correction.
func TestResolveFilter_MapsTheThreeShapes(t *testing.T) {
	if got := ResolveFilter(""); got != nil {
		t.Fatalf("empty filter = %v, want nil (all types)", got)
	}
	if got := ResolveFilter("income"); len(got) != 7 {
		t.Fatalf("income filter = %v", got)
	}
	if got := ResolveFilter(" payment_topup "); len(got) != 1 || got[0] != "payment_topup" {
		t.Fatalf("exact filter = %v", got)
	}
	if got := ResolveFilter("order_settle"); len(got) != 1 || got[0] != "order_settle" {
		t.Fatalf("expense filter = %v", got)
	}
}

// TestDeltas_IsTheBalanceVocabulary walks every entry type.
func TestDeltas_IsTheBalanceVocabulary(t *testing.T) {
	cases := []struct {
		entryType           string
		available, reserved int64
	}{
		{EntryTypeRedeem, 100, 0},
		{EntryTypeAdminGrant, 100, 0},
		{EntryTypeAdminAdjustment, 100, 0},
		{EntryTypeSignupBonus, 100, 0},
		{EntryTypeCheckinBonus, 100, 0},
		{EntryTypePaymentTopup, 100, 0},
		{EntryTypeReferralCommission, 100, 0},
		{EntryTypeOrderReserve, -100, 100},
		{EntryTypeOrderSettle, 0, -100},
		{EntryTypeOrderRefund, 100, -100},
	}
	for _, tc := range cases {
		available, reserved, err := Deltas(tc.entryType, bigOf(100))
		if err != nil {
			t.Errorf("%s: %v", tc.entryType, err)
			continue
		}
		if available.Int64() != tc.available || reserved.Int64() != tc.reserved {
			t.Errorf("%s: deltas = %s/%s, want %d/%d", tc.entryType,
				available.String(), reserved.String(), tc.available, tc.reserved)
		}
	}
	if _, _, err := Deltas("mystery", bigOf(1)); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("unknown entry type accepted: %v", err)
	}
}

// TestVerifyChain_AcceptsAHealthyPage is the double-balance check.
func TestVerifyChain_AcceptsAHealthyPage(t *testing.T) {
	entries := []api.LedgerEntry{
		// newest first: reserve 300 -> available 700 / reserved 300
		{ID: "e2", EntryType: EntryTypeOrderReserve, AmountMicrocredits: bigOf(300),
			AvailableAfterMicrocredits: bigOf(700), ReservedAfterMicrocredits: bigOf(300)},
		// then a grant of 1000 -> available 1000 / reserved 0
		{ID: "e1", EntryType: EntryTypeAdminGrant, AmountMicrocredits: bigOf(1000),
			AvailableAfterMicrocredits: bigOf(1000), ReservedAfterMicrocredits: bigOf(0)},
	}
	account := api.Account{UserID: "u1"}
	account.AvailableMicrocredits = bigOf(700)
	account.ReservedMicrocredits = bigOf(300)
	if err := VerifyChain(account, entries); err != nil {
		t.Fatalf("healthy chain rejected: %v", err)
	}
}

// TestVerifyChain_RejectsATamperedPage is the negative of the same invariant.
func TestVerifyChain_RejectsATamperedPage(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*api.Account, []api.LedgerEntry)
	}{
		{"newest snapshot does not match the account", func(account *api.Account, entries []api.LedgerEntry) {
			account.AvailableMicrocredits = bigOf(999)
		}},
		{"older snapshot does not chain", func(_ *api.Account, entries []api.LedgerEntry) {
			entries[1].AvailableAfterMicrocredits = bigOf(1234)
		}},
		{"unknown entry type", func(_ *api.Account, entries []api.LedgerEntry) {
			entries[0].EntryType = "mystery"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entries := []api.LedgerEntry{
				{ID: "e2", EntryType: EntryTypeOrderReserve, AmountMicrocredits: bigOf(300),
					AvailableAfterMicrocredits: bigOf(700), ReservedAfterMicrocredits: bigOf(300)},
				{ID: "e1", EntryType: EntryTypeAdminGrant, AmountMicrocredits: bigOf(1000),
					AvailableAfterMicrocredits: bigOf(1000), ReservedAfterMicrocredits: bigOf(0)},
			}
			account := api.Account{UserID: "u1"}
			account.AvailableMicrocredits = bigOf(700)
			account.ReservedMicrocredits = bigOf(300)
			tc.mutate(&account, entries)
			if err := VerifyChain(account, entries); err == nil {
				t.Fatal("a tampered page passed the balance check")
			}
		})
	}
	if err := VerifyChain(api.Account{}, nil); err != nil {
		t.Fatalf("an empty page must not fail: %v", err)
	}
}

// TestCode_IsThirtyTwoHexCharacters is the redeem code shape.
func TestCode_IsThirtyTwoHexCharacters(t *testing.T) {
	code, err := Code("0f8e7d6c-5b4a-3928-1706-f5e4d3c2b1a0")
	if err != nil {
		t.Fatalf("code: %v", err)
	}
	if len(code) != 32 {
		t.Fatalf("code %q has %d characters", code, len(code))
	}
	if _, err := Code("short"); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("short id accepted: %v", err)
	}
}

// TestNormalizeCode_IsCaseInsensitive keeps a typed code usable.
func TestNormalizeCode_IsCaseInsensitive(t *testing.T) {
	raw := strings.Repeat("AB", 16)
	code, err := NormalizeCode(" " + raw + " ")
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if code != strings.Repeat("ab", 16) {
		t.Fatalf("code = %q", code)
	}
	for _, bad := range []string{"", "abc", strings.Repeat("z", 32), strings.Repeat("a", 33)} {
		if _, err := NormalizeCode(bad); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
	if MaskCode(code) == code {
		t.Fatal("mask leaked the whole code")
	}
}

// TestNormalizePage_Caps is the pagination table.
func TestNormalizePage_Caps(t *testing.T) {
	cases := []struct {
		limit, offset int
		wantLimit     int
		wantErr       bool
	}{
		{0, 0, 50, false},
		{100, 0, 100, false},
		{101, 0, 0, true},
		{-1, 0, 0, true},
		{10, -1, 0, true},
	}
	for _, tc := range cases {
		limit, _, err := NormalizePage(tc.limit, tc.offset)
		if (err != nil) != tc.wantErr {
			t.Errorf("limit %d: err = %v", tc.limit, err)
		}
		if err == nil && limit != tc.wantLimit {
			t.Errorf("limit %d -> %d", tc.limit, limit)
		}
	}
}

// TestValidateBatch_Bounds keeps the 5000 cap and the positive value.
func TestValidateBatch_Bounds(t *testing.T) {
	cases := []struct {
		count   int
		amount  int64
		wantErr bool
	}{
		{1, 1, false},
		{5000, 1, false},
		{5001, 1, true},
		{0, 1, true},
		{1, 0, true},
		{1, -1, true},
	}
	for _, tc := range cases {
		err := ValidateBatch(tc.count, bigOf(tc.amount))
		if (err != nil) != tc.wantErr {
			t.Errorf("count %d amount %d: err = %v", tc.count, tc.amount, err)
		}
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
	already := api.ErrStoreUnavailable
	if StoreError(already) != already {
		t.Fatal("already-classified error re-wrapped")
	}
}

// TestReferencePrefixes_AreDistinct keeps the ledger keys collision free.
func TestReferencePrefixes_AreDistinct(t *testing.T) {
	if ReferenceRedeem == ReferenceAdminGrant || ReferenceRedeem+"" == "" {
		t.Fatal("reference prefixes collide")
	}
	if !strings.HasPrefix(ReferenceRedeem+"abc", "redeem:") {
		t.Fatal("redeem prefix drifted")
	}
	// The snapshot chain uses second-resolution timestamps in tests.
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if at.IsZero() {
		t.Fatal("clock fixture is zero")
	}
}
