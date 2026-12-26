package internal

import (
	"errors"
	"math"
		"slices"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

func bigOf(value int64) int64 { return value }

// TestIncomeTypes_IsTheIncomeAggregate is the documented income definition:
// the aggregate holds exactly the declared income entry types and never leaks
// an expense type. This pins the type set as a data fact; it does not fix a
// hard-coded count that would force a rename when the vocabulary grows.
func TestIncomeTypes_IsTheIncomeAggregate(t *testing.T) {
	want := map[string]bool{
		EntryTypeRedeem:             true,
		EntryTypeAdminGrant:         true,
		EntryTypeAdminAdjustment:    true,
		EntryTypeSignupBonus:        true,
		EntryTypeCheckinBonus:       true,
		EntryTypePaymentTopup:       true,
		EntryTypeReferralCommission: true,
	}
	got := IncomeTypes()
	seen := make(map[string]bool, len(got))
	for _, name := range got {
		if seen[name] {
			t.Fatalf("income type %q declared more than once", name)
		}
		seen[name] = true
		if !want[name] {
			t.Fatalf("unexpected income type %q", name)
		}
		if !IsIncome(name) {
			t.Fatalf("%q is not classified as income", name)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Fatalf("income type %q missing from the aggregate", name)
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
	if got := ResolveFilter("income"); !slices.Equal(got, IncomeTypes()) {
		t.Fatalf("income filter = %v, want the income aggregate %v", got, IncomeTypes())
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
		if available != tc.available || reserved != tc.reserved {
			t.Errorf("%s: deltas = %d/%d, want %d/%d", tc.entryType,
				available, reserved, tc.available, tc.reserved)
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
			AvailableAfterMicrocredits: bigOf(700), ReservedAfterMicrocredits: bigOf(300),
			AvailableDeltaMicrocredits: bigOf(-300), ReservedDeltaMicrocredits: bigOf(300)},
		// then a grant of 1000 -> available 1000 / reserved 0
		{ID: "e1", EntryType: EntryTypeAdminGrant, AmountMicrocredits: bigOf(1000),
			AvailableAfterMicrocredits: bigOf(1000), ReservedAfterMicrocredits: bigOf(0),
			AvailableDeltaMicrocredits: bigOf(1000)},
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
		name          string
		mutate        func(*api.Account, []api.LedgerEntry)
		wantSubstring string
	}{
		{"newest snapshot does not match the account", func(account *api.Account, entries []api.LedgerEntry) {
			account.AvailableMicrocredits = bigOf(999)
		}, ""},
		{"older snapshot does not chain", func(_ *api.Account, entries []api.LedgerEntry) {
			entries[1].AvailableAfterMicrocredits = bigOf(1234)
		}, ""},
		{"unknown entry type", func(_ *api.Account, entries []api.LedgerEntry) {
			entries[0].EntryType = "mystery"
		}, ""},
		{"stored delta does not match the entry type", func(_ *api.Account, entries []api.LedgerEntry) {
			entries[1].AvailableDeltaMicrocredits = bigOf(999)
		}, "stored delta"},
		// The snapshots still chain (700/300 -> 1000/1 -> 0/1 and the account
		// stays 700/300); only the stored reserve delta (-300/+299) disagrees
		// with Deltas for a 300 hold (-300/+300). A pure snapshot-chain check
		// would accept this page; checkStoredDelta must be what rejects it.
		{"stored reserve delta does not match its amount", func(_ *api.Account, entries []api.LedgerEntry) {
			entries[0].ReservedDeltaMicrocredits = bigOf(299)
			entries[1].ReservedAfterMicrocredits = bigOf(1)
		}, "stored delta"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entries := []api.LedgerEntry{
				{ID: "e2", EntryType: EntryTypeOrderReserve, AmountMicrocredits: bigOf(300),
					AvailableAfterMicrocredits: bigOf(700), ReservedAfterMicrocredits: bigOf(300),
					AvailableDeltaMicrocredits: bigOf(-300), ReservedDeltaMicrocredits: bigOf(300)},
				{ID: "e1", EntryType: EntryTypeAdminGrant, AmountMicrocredits: bigOf(1000),
					AvailableAfterMicrocredits: bigOf(1000), ReservedAfterMicrocredits: bigOf(0),
					AvailableDeltaMicrocredits: bigOf(1000)},
			}
			account := api.Account{UserID: "u1"}
			account.AvailableMicrocredits = bigOf(700)
			account.ReservedMicrocredits = bigOf(300)
			tc.mutate(&account, entries)
			err := VerifyChain(account, entries)
			if err == nil {
				t.Fatal("a tampered page passed the balance check")
			}
			if tc.wantSubstring != "" && !strings.Contains(err.Error(), tc.wantSubstring) {
				t.Fatalf("error = %v, want it to mention %q (the stored-delta rule)", err, tc.wantSubstring)
			}
		})
	}
	if err := VerifyChain(api.Account{}, nil); err != nil {
		t.Fatalf("an empty page must not fail: %v", err)
	}
}

// TestVerifyChain_AcceptsRestoreAndSupplementSettlements pins the two order_settle
// shapes beyond the plain below-the-hold convention: a supplement settlement
// (available -supplement, reserved -min(A,R), total fall = A) and a restore row
// (available -A, reserved 0) after a whole refund returned the hold to available.
// Both are checked against the stored deltas, including when the settlement is
// the oldest row on the page (no adjacent snapshot to infer a split from).
func TestVerifyChain_AcceptsRestoreAndSupplementSettlements(t *testing.T) {
	// Supplement settlement: grant 1000, hold 500, actual 600 -> available
	// -100 and reserved -500, leaving 400/0.
	supplement := []api.LedgerEntry{
		{ID: "s-settle", EntryType: EntryTypeOrderSettle, ReferenceKey: "order:o1:settle", AmountMicrocredits: bigOf(600),
			AvailableAfterMicrocredits: bigOf(400), ReservedAfterMicrocredits: bigOf(0),
			AvailableDeltaMicrocredits: bigOf(-100), ReservedDeltaMicrocredits: bigOf(-500)},
		{ID: "s-reserve", EntryType: EntryTypeOrderReserve, ReferenceKey: "order:o1:reserve", AmountMicrocredits: bigOf(500),
			AvailableAfterMicrocredits: bigOf(500), ReservedAfterMicrocredits: bigOf(500),
			AvailableDeltaMicrocredits: bigOf(-500), ReservedDeltaMicrocredits: bigOf(500)},
		{ID: "s-grant", EntryType: EntryTypeAdminGrant, ReferenceKey: "admin_grant:seed", AmountMicrocredits: bigOf(1000),
			AvailableAfterMicrocredits: bigOf(1000), ReservedAfterMicrocredits: bigOf(0),
			AvailableDeltaMicrocredits: bigOf(1000)},
	}
	account := api.Account{UserID: "u1", AvailableMicrocredits: bigOf(400), ReservedMicrocredits: bigOf(0)}
	if err := VerifyChain(account, supplement); err != nil {
		t.Fatalf("supplement settlement chain rejected: %v", err)
	}
	if err := VerifyChain(account, supplement[:1]); err != nil {
		t.Fatalf("supplement settlement on the page boundary rejected: %v", err)
	}

	// Restore: grant 1000, hold 500, whole refund 500 back to available, then a
	// restore charging 200 directly from available -> 800/0.
	restore := []api.LedgerEntry{
		{ID: "r-restore", EntryType: EntryTypeOrderSettle, ReferenceKey: "order:o2:restore", AmountMicrocredits: bigOf(200),
			AvailableAfterMicrocredits: bigOf(800), ReservedAfterMicrocredits: bigOf(0),
			AvailableDeltaMicrocredits: bigOf(-200)},
		{ID: "r-refund", EntryType: EntryTypeOrderRefund, ReferenceKey: "order:o2:refund:k1", AmountMicrocredits: bigOf(500),
			AvailableAfterMicrocredits: bigOf(1000), ReservedAfterMicrocredits: bigOf(0),
			AvailableDeltaMicrocredits: bigOf(500), ReservedDeltaMicrocredits: bigOf(-500)},
		{ID: "r-reserve", EntryType: EntryTypeOrderReserve, ReferenceKey: "order:o2:reserve", AmountMicrocredits: bigOf(500),
			AvailableAfterMicrocredits: bigOf(500), ReservedAfterMicrocredits: bigOf(500),
			AvailableDeltaMicrocredits: bigOf(-500), ReservedDeltaMicrocredits: bigOf(500)},
		{ID: "r-grant", EntryType: EntryTypeAdminGrant, ReferenceKey: "admin_grant:seed", AmountMicrocredits: bigOf(1000),
			AvailableAfterMicrocredits: bigOf(1000), ReservedAfterMicrocredits: bigOf(0),
			AvailableDeltaMicrocredits: bigOf(1000)},
	}
	account = api.Account{UserID: "u1", AvailableMicrocredits: bigOf(800), ReservedMicrocredits: bigOf(0)}
	if err := VerifyChain(account, restore); err != nil {
		t.Fatalf("restore chain rejected: %v", err)
	}
	if err := VerifyChain(account, restore[:1]); err != nil {
		t.Fatalf("restore on the page boundary rejected: %v", err)
	}

	// The reference suffix no longer selects a movement shape: the stored
	// delta does. This healthy supplement settlement is referenced as
	// "order:o3:restore"; the old ":restore" suffix special-case would have
	// demanded available -amount / reserved 0 and rejected it.
	suffix := []api.LedgerEntry{
		{ID: "x-settle", EntryType: EntryTypeOrderSettle, ReferenceKey: "order:o3:restore", AmountMicrocredits: bigOf(600),
			AvailableAfterMicrocredits: bigOf(400), ReservedAfterMicrocredits: bigOf(0),
			AvailableDeltaMicrocredits: bigOf(-100), ReservedDeltaMicrocredits: bigOf(-500)},
		{ID: "x-reserve", EntryType: EntryTypeOrderReserve, ReferenceKey: "order:o3:reserve", AmountMicrocredits: bigOf(500),
			AvailableAfterMicrocredits: bigOf(500), ReservedAfterMicrocredits: bigOf(500),
			AvailableDeltaMicrocredits: bigOf(-500), ReservedDeltaMicrocredits: bigOf(500)},
		{ID: "x-grant", EntryType: EntryTypeAdminGrant, ReferenceKey: "admin_grant:seed2", AmountMicrocredits: bigOf(1000),
			AvailableAfterMicrocredits: bigOf(1000), ReservedAfterMicrocredits: bigOf(0),
			AvailableDeltaMicrocredits: bigOf(1000)},
	}
	account = api.Account{UserID: "u1", AvailableMicrocredits: bigOf(400), ReservedMicrocredits: bigOf(0)}
	if err := VerifyChain(account, suffix); err != nil {
		t.Fatalf("a stored-delta supplement with a :restore reference was rejected: %v", err)
	}
}

// TestVerifyChain_RejectsTamperedSettlementShapes keeps the stored-delta model
// exact: a settlement movement whose total does not equal the charged amount,
// one that increases a balance, a split that disagrees with the stored
// snapshots (even when its total is right), a boundary row with a wrong delta,
// and a restore that does not chain into the older snapshot are all rejected.
func TestVerifyChain_RejectsTamperedSettlementShapes(t *testing.T) {
	base := func() []api.LedgerEntry {
		return []api.LedgerEntry{
			{ID: "s-settle", EntryType: EntryTypeOrderSettle, ReferenceKey: "order:o1:settle", AmountMicrocredits: bigOf(600),
				AvailableAfterMicrocredits: bigOf(400), ReservedAfterMicrocredits: bigOf(0),
				AvailableDeltaMicrocredits: bigOf(-100), ReservedDeltaMicrocredits: bigOf(-500)},
			{ID: "s-reserve", EntryType: EntryTypeOrderReserve, ReferenceKey: "order:o1:reserve", AmountMicrocredits: bigOf(500),
				AvailableAfterMicrocredits: bigOf(500), ReservedAfterMicrocredits: bigOf(500),
				AvailableDeltaMicrocredits: bigOf(-500), ReservedDeltaMicrocredits: bigOf(500)},
			{ID: "s-grant", EntryType: EntryTypeAdminGrant, ReferenceKey: "admin_grant:seed", AmountMicrocredits: bigOf(1000),
				AvailableAfterMicrocredits: bigOf(1000), ReservedAfterMicrocredits: bigOf(0),
				AvailableDeltaMicrocredits: bigOf(1000)},
		}
	}
	account := api.Account{UserID: "u1", AvailableMicrocredits: bigOf(400), ReservedMicrocredits: bigOf(0)}
	t.Run("settlement total does not equal the charged amount", func(t *testing.T) {
		entries := base()[:2]
		// Stored deltas sum to -550 while the charged amount is 600. The older
		// snapshot is moved along so the chain itself lines up: only the
		// settlement-shape rule can reject this page.
		entries[0].AvailableDeltaMicrocredits = bigOf(-50)
		entries[1].AvailableAfterMicrocredits = bigOf(450)
		if err := VerifyChain(account, entries); err == nil {
			t.Fatal("a tampered settlement split passed the chain check")
		}
	})
	t.Run("settlement increases a balance", func(t *testing.T) {
		entries := base()[:2]
		// A stored settlement delta with a positive available component, with
		// the older snapshot moved to keep the snapshot chain consistent.
		entries[0].AvailableDeltaMicrocredits = bigOf(100)
		entries[1].AvailableAfterMicrocredits = bigOf(300)
		if err := VerifyChain(account, entries); err == nil {
			t.Fatal("a settlement that increases available passed the chain check")
		}
	})
	t.Run("settlement split disagrees with the stored snapshots", func(t *testing.T) {
		entries := base()[:2]
		// Same total fall (-600) but a different split than the stored chain:
		// the snapshot of the newer row no longer chains into the older one.
		entries[0].AvailableDeltaMicrocredits = bigOf(-200)
		entries[0].ReservedDeltaMicrocredits = bigOf(-400)
		if err := VerifyChain(account, entries); err == nil {
			t.Fatal("a settlement split that disagrees with the stored snapshots passed the chain check")
		}
	})
	t.Run("settlement on the page boundary carries a wrong stored delta", func(t *testing.T) {
		entries := base()[:1]
		// With no older snapshot on the page the old chain check only required
		// non-negative balances; the stored delta is now verified directly.
		entries[0].AvailableDeltaMicrocredits = bigOf(-50)
		if err := VerifyChain(account, entries); err == nil {
			t.Fatal("a boundary settlement with a wrong stored delta passed the chain check")
		}
	})
	t.Run("restore does not chain into the older snapshot", func(t *testing.T) {
		entries := []api.LedgerEntry{
			{ID: "r-restore", EntryType: EntryTypeOrderSettle, ReferenceKey: "order:o2:restore", AmountMicrocredits: bigOf(300),
				AvailableAfterMicrocredits: bigOf(800), ReservedAfterMicrocredits: bigOf(0),
				AvailableDeltaMicrocredits: bigOf(-300)},
			{ID: "r-refund", EntryType: EntryTypeOrderRefund, ReferenceKey: "order:o2:refund:k1", AmountMicrocredits: bigOf(500),
				AvailableAfterMicrocredits: bigOf(1000), ReservedAfterMicrocredits: bigOf(0),
				AvailableDeltaMicrocredits: bigOf(500), ReservedDeltaMicrocredits: bigOf(-500)},
			{ID: "r-reserve", EntryType: EntryTypeOrderReserve, ReferenceKey: "order:o2:reserve", AmountMicrocredits: bigOf(500),
				AvailableAfterMicrocredits: bigOf(500), ReservedAfterMicrocredits: bigOf(500),
				AvailableDeltaMicrocredits: bigOf(-500), ReservedDeltaMicrocredits: bigOf(500)},
			{ID: "r-grant", EntryType: EntryTypeAdminGrant, ReferenceKey: "admin_grant:seed", AmountMicrocredits: bigOf(1000),
				AvailableAfterMicrocredits: bigOf(1000), ReservedAfterMicrocredits: bigOf(0),
				AvailableDeltaMicrocredits: bigOf(1000)},
		}
		account := api.Account{UserID: "u1", AvailableMicrocredits: bigOf(800), ReservedMicrocredits: bigOf(0)}
		if err := VerifyChain(account, entries); err == nil {
			t.Fatal("a restore that does not chain into the older snapshot passed the chain check")
		}
	})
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
	if MaskSuffix("abcdef") == "abcdef" || !strings.Contains(MaskSuffix("abcdef"), "abcdef") {
		t.Fatalf("mask suffix = %q, want a masked tail", MaskSuffix("abcdef"))
	}
}

// TestValidateExpiry_OptionalFutureOnly pins the batch expiry rule: zero means
// never expires; a non-zero instant must be strictly after now.
func TestValidateExpiry_OptionalFutureOnly(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if err := ValidateExpiry(time.Time{}, now); err != nil {
		t.Fatalf("zero expiry rejected: %v", err)
	}
	if err := ValidateExpiry(now.Add(time.Hour), now); err != nil {
		t.Fatalf("future expiry rejected: %v", err)
	}
	for name, at := range map[string]time.Time{
		"equal": now,
		"past":  now.Add(-time.Nanosecond),
	} {
		if err := ValidateExpiry(at, now); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("%s expiry: err = %v, want ErrInvalidRequest", name, err)
		}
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

// TestValidateNonNegativeMicrocredits_Bounds pins the non-negative boundary:
// zero, positive values and the MaxMicrocredits ceiling pass; negatives and
// MinInt64 fail closed with ErrInvalidRequest.
func TestValidateNonNegativeMicrocredits_Bounds(t *testing.T) {
	cases := []struct {
		name    string
		amount  int64
		wantErr bool
	}{
		{"zero is allowed", 0, false},
		{"positive amount is allowed", 1_000_000, false},
		{"ceiling is allowed", api.MaxMicrocredits, false},
		{"negative amount is refused", -1, true},
		{"minimum int64 is refused", math.MinInt64, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateNonNegativeMicrocredits(tc.amount)
			if tc.wantErr && err == nil {
				t.Fatalf("ValidateNonNegativeMicrocredits(%d) = nil, want ErrInvalidRequest", tc.amount)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("ValidateNonNegativeMicrocredits(%d) = %v, want nil", tc.amount, err)
			}
			if tc.wantErr && !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("ValidateNonNegativeMicrocredits(%d) err = %v, want ErrInvalidRequest", tc.amount, err)
			}
		})
	}
}

// TestValidateSignedMicrocredits_Bounds pins the symmetric signed boundary:
// values inside the range pass; MinInt64 fails closed because it has no
// symmetric positive counterpart.
func TestValidateSignedMicrocredits_Bounds(t *testing.T) {
	cases := []struct {
		name    string
		amount  int64
		wantErr bool
	}{
		{"zero is allowed", 0, false},
		{"positive grant is allowed", 1_000_000, false},
		{"negative dock is allowed", -1_000_000, false},
		{"positive ceiling is allowed", api.MaxMicrocredits, false},
		{"negative ceiling is allowed", -api.MaxMicrocredits, false},
		{"minimum int64 overflows the symmetric range", math.MinInt64, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateSignedMicrocredits(tc.amount)
			if tc.wantErr && err == nil {
				t.Fatalf("ValidateSignedMicrocredits(%d) = nil, want ErrInvalidRequest", tc.amount)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("ValidateSignedMicrocredits(%d) = %v, want nil", tc.amount, err)
			}
			if tc.wantErr && !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("ValidateSignedMicrocredits(%d) err = %v, want ErrInvalidRequest", tc.amount, err)
			}
		})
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

// TestBonusEntryType_MapsThePrefixes pins the two marketing grant entry types and
// rejects any other reference-key prefix: the bonus rows must never land as
// payment_topup or referral_commission.
func TestBonusEntryType_MapsThePrefixes(t *testing.T) {
	cases := map[string]string{
		"signup:u1":             EntryTypeSignupBonus,
		"checkin:u1:2026-12-24": EntryTypeCheckinBonus,
	}
	for ref, want := range cases {
		got, err := BonusEntryType(ref)
		if err != nil {
			t.Fatalf("BonusEntryType(%q): %v", ref, err)
		}
		if got != want {
			t.Fatalf("BonusEntryType(%q) = %q, want %q", ref, got, want)
		}
	}
	for _, bad := range []string{"referral:u1", "payment:u1", "signup-u1", ""} {
		if _, err := BonusEntryType(bad); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("prefix %q accepted: %v", bad, err)
		}
	}
}

// TestValidateBonusCredit_ChecksFacts pins the bonus grant validation: positive
// amount, owner, entry id and a bonus prefix reference key.
func TestValidateBonusCredit_ChecksFacts(t *testing.T) {
	base := api.BonusCreditRequest{
		EntryID:            "e1",
		UserID:             "u1",
		ReferenceKey:       "signup:u1",
		AmountMicrocredits: bigOf(100),
	}
	if err := ValidateBonusCredit(base); err != nil {
		t.Fatalf("valid bonus rejected: %v", err)
	}
	missing := base
	missing.EntryID = ""
	if err := ValidateBonusCredit(missing); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("missing entry id accepted: %v", err)
	}
	zero := base
	zero.AmountMicrocredits = 0
	if err := ValidateBonusCredit(zero); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("zero amount accepted: %v", err)
	}
	unknownPrefix := base
	unknownPrefix.ReferenceKey = "referral:u1"
	if err := ValidateBonusCredit(unknownPrefix); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("unknown prefix accepted: %v", err)
	}
}
