package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

// seedLedgerEntry writes one ledger movement through the real Apply port so the
// administrator read tests exercise the exact row shape the writer lands.
func seedLedgerEntry(t *testing.T, s *S, id, userID, entryType, ref string, amount, availableDelta, reservedDelta int64, at time.Time) {
	t.Helper()
	entry := api.LedgerEntry{
		ID: id, UserID: userID, EntryType: entryType, ReferenceKey: ref,
		ActorUserID: "seed", Memo: entryType, CreatedAt: at,
	}
	entry.AmountMicrocredits = bigOf(amount)
	if _, _, err := s.Apply(context.Background(), entry, bigOf(availableDelta), bigOf(reservedDelta)); err != nil {
		t.Fatalf("seed ledger %s: %v", id, err)
	}
}

// TestSQLite_AdminLedgerQueries covers the cross-user ledger read on a real
// SQLite file: newest-first ordering, user/entry_type/day filters, pagination
// and invalid-parameter rejection.
func TestSQLite_AdminLedgerQueries(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	day1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	day3 := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

	seedLedgerEntry(t, s, "e1", "u1", "admin_grant", "r1", 100, 100, 0, day1)
	seedLedgerEntry(t, s, "e2", "u2", "redeem", "r2", 50, 50, 0, day2)
	seedLedgerEntry(t, s, "e3", "u1", "order_reserve", "r3", 30, -30, 30, day2)
	seedLedgerEntry(t, s, "e4", "u2", "admin_grant", "r4", 20, 20, 0, day3)
	seedLedgerEntry(t, s, "e5", "u1", "admin_grant", "r5", 10, 10, 0, day3)

	all, total, err := s.EntriesAll(ctx, api.LedgerFilter{}, 10, 0)
	if err != nil {
		t.Fatalf("all entries: %v", err)
	}
	if total != 5 || len(all) != 5 {
		t.Fatalf("all = %d entries, total %d; want 5", len(all), total)
	}
	wantOrder := []string{"e5", "e4", "e3", "e2", "e1"}
	for i, want := range wantOrder {
		if all[i].ID != want {
			t.Fatalf("order[%d] = %s, want %s (all=%v)", i, all[i].ID, want, ids(all))
		}
	}
	if all[0].UserID != "u1" || all[0].AmountMicrocredits.Int64() != 10 || !all[0].CreatedAt.Equal(day3) {
		t.Fatalf("newest entry = %+v", all[0])
	}

	byUser, total, err := s.EntriesAll(ctx, api.LedgerFilter{UserID: "u1"}, 10, 0)
	if err != nil || total != 3 || len(byUser) != 3 {
		t.Fatalf("user filter = %d entries, total %d, err %v; want 3", len(byUser), total, err)
	}
	for _, entry := range byUser {
		if entry.UserID != "u1" {
			t.Fatalf("user filter leaked %q", entry.UserID)
		}
	}

	income, total, err := s.EntriesAll(ctx, api.LedgerFilter{EntryTypes: []string{"redeem", "admin_grant"}}, 10, 0)
	if err != nil || total != 4 || len(income) != 4 {
		t.Fatalf("type filter = %d entries, total %d, err %v; want 4", len(income), total, err)
	}
	if income[0].ID != "e5" || income[3].ID != "e1" {
		t.Fatalf("type filter order = %v", ids(income))
	}

	rangeOnly, total, err := s.EntriesAll(ctx, api.LedgerFilter{FromDay: "2026-12-02", ToDay: "2026-12-02"}, 10, 0)
	if err != nil || total != 2 || len(rangeOnly) != 2 {
		t.Fatalf("day range = %d entries, total %d, err %v; want 2", len(rangeOnly), total, err)
	}
	if rangeOnly[0].ID != "e3" || rangeOnly[1].ID != "e2" {
		t.Fatalf("day range order = %v", ids(rangeOnly))
	}
	combined, total, err := s.EntriesAll(ctx, api.LedgerFilter{UserID: "u1", EntryTypes: []string{"admin_grant"}, FromDay: "2026-12-03", ToDay: "2026-12-03"}, 10, 0)
	if err != nil || total != 1 || len(combined) != 1 || combined[0].ID != "e5" {
		t.Fatalf("combined filter = %d entries, total %d, err %v; want e5", len(combined), total, err)
	}

	page, total, err := s.EntriesAll(ctx, api.LedgerFilter{}, 2, 1)
	if err != nil || total != 5 || len(page) != 2 || page[0].ID != "e4" || page[1].ID != "e3" {
		t.Fatalf("page = %v total %d err %v; want [e4 e3] of 5", ids(page), total, err)
	}
	beyond, total, err := s.EntriesAll(ctx, api.LedgerFilter{}, 2, 10)
	if err != nil || total != 5 || len(beyond) != 0 {
		t.Fatalf("beyond page = %v total %d err %v; want empty of 5", ids(beyond), total, err)
	}

	for _, tc := range []struct {
		name   string
		filter api.LedgerFilter
		limit  int
		offset int
	}{
		{"bad from", api.LedgerFilter{FromDay: "2026-13-01"}, 10, 0},
		{"bad to", api.LedgerFilter{ToDay: "yesterday"}, 10, 0},
		{"from after to", api.LedgerFilter{FromDay: "2026-12-03", ToDay: "2026-12-01"}, 10, 0},
		{"page size too big", api.LedgerFilter{}, api.MaxPageSize + 1, 0},
		{"negative limit", api.LedgerFilter{}, -1, 0},
		{"negative offset", api.LedgerFilter{}, 10, -1},
	} {
		if _, _, err := s.EntriesAll(ctx, tc.filter, tc.limit, tc.offset); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("%s: error = %v, want ErrInvalidRequest", tc.name, err)
		}
	}
	// A zero limit takes the default page size.
	defaulted, total, err := s.EntriesAll(ctx, api.LedgerFilter{}, 0, 0)
	if err != nil || total != 5 || len(defaulted) != 5 {
		t.Fatalf("zero limit = %d entries, total %d, err %v; want 5", len(defaulted), total, err)
	}
}

// TestSQLite_AdminRedeemBatchAndCodeQueries covers the derived batch status,
// code status filters, pagination and unknown batches.
func TestSQLite_AdminRedeemBatchAndCodeQueries(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	day1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	claimAt := day2.Add(time.Hour)
	expiry := day1.Add(72 * time.Hour)

	c1 := "00000000000000000000000000000001"
	c2 := "00000000000000000000000000000002"
	c3 := "00000000000000000000000000000003"
	if err := s.PublishBatch(ctx, api.RedeemBatch{
		ID: "b1", CreatedBy: "admin", Count: 2, Microcredits: bigOf(500),
		Note: "promo", CreatedAt: day1, ExpiresAt: expiry, Codes: []string{c1, c2},
	}); err != nil {
		t.Fatalf("publish b1: %v", err)
	}
	if err := s.PublishBatch(ctx, api.RedeemBatch{
		ID: "b2", CreatedBy: "admin", Count: 1, Microcredits: bigOf(900),
		Note: "single", CreatedAt: day2, Codes: []string{c3},
	}); err != nil {
		t.Fatalf("publish b2: %v", err)
	}
	if _, err := s.ClaimCode(ctx, c1, "u1", claimAt); err != nil {
		t.Fatalf("claim c1: %v", err)
	}
	if _, err := s.ClaimCode(ctx, c3, "u2", claimAt); err != nil {
		t.Fatalf("claim c3: %v", err)
	}

	batches, total, err := s.ListRedeemBatches(ctx, api.RedeemBatchQuery{}, 10, 0)
	if err != nil || total != 2 || len(batches) != 2 {
		t.Fatalf("batches = %d, total %d, err %v; want 2", len(batches), total, err)
	}
	if batches[0].ID != "b2" || batches[1].ID != "b1" {
		t.Fatalf("batch order = %s, %s; want b2, b1", batches[0].ID, batches[1].ID)
	}
	if batches[0].Status != api.RedeemBatchRedeemed || batches[0].RedeemedCount != 1 || batches[0].Count != 1 ||
		batches[0].Microcredits.Int64() != 900 || batches[0].CreatedBy != "admin" || batches[0].Note != "single" || !batches[0].CreatedAt.Equal(day2) ||
		!batches[0].ExpiresAt.IsZero() {
		t.Fatalf("b2 = %+v", batches[0])
	}
	if batches[1].Status != api.RedeemBatchExpired || batches[1].RedeemedCount != 1 || batches[1].ExpiredCount != 1 ||
		batches[1].AvailableCount != 0 || batches[1].Count != 2 || batches[1].Microcredits.Int64() != 500 ||
		!batches[1].ExpiresAt.Equal(expiry) {
		t.Fatalf("b1 = %+v", batches[1])
	}
	if batches[0].Codes != nil {
		t.Fatalf("list batch carried codes: %+v", batches[0].Codes)
	}

	active, total, err := s.ListRedeemBatches(ctx, api.RedeemBatchQuery{Status: api.RedeemBatchActive}, 10, 0)
	if err != nil || total != 0 || len(active) != 0 {
		t.Fatalf("active batches = %d total %d err %v", len(active), total, err)
	}
	expired, total, err := s.ListRedeemBatches(ctx, api.RedeemBatchQuery{Status: api.RedeemBatchExpired}, 10, 0)
	if err != nil || total != 1 || len(expired) != 1 || expired[0].ID != "b1" {
		t.Fatalf("expired batches = %d total %d err %v", len(expired), total, err)
	}
	redeemed, total, err := s.ListRedeemBatches(ctx, api.RedeemBatchQuery{Status: api.RedeemBatchRedeemed}, 10, 0)
	if err != nil || total != 1 || len(redeemed) != 1 || redeemed[0].ID != "b2" {
		t.Fatalf("redeemed batches = %d total %d err %v", len(redeemed), total, err)
	}
	page, total, err := s.ListRedeemBatches(ctx, api.RedeemBatchQuery{}, 1, 1)
	if err != nil || total != 2 || len(page) != 1 || page[0].ID != "b1" {
		t.Fatalf("batch page = %+v total %d err %v", page, total, err)
	}

	// Codes of b1: newest first by created_at then id; both share created_at.
	codes, total, err := s.ListRedeemCodes(ctx, "b1", api.RedeemCodeQuery{}, 10, 0)
	if err != nil || total != 2 || len(codes) != 2 {
		t.Fatalf("codes = %d total %d err %v; want 2", len(codes), total, err)
	}
	id1, id2 := "b1-"+redeemCodeHash(c1)[:16], "b1-"+redeemCodeHash(c2)[:16]
	bySuffix := map[string]api.RedeemCode{}
	for _, item := range codes {
		bySuffix[item.CodeSuffix] = item
	}
	c1Row, c2Row := bySuffix[redeemCodeSuffix(c1)], bySuffix[redeemCodeSuffix(c2)]
	if c2Row.ID != id2 || c2Row.Status != api.RedeemCodeUnredeemed || c2Row.RedeemedBy != "" || !c2Row.RedeemedAt.IsZero() ||
		c2Row.AmountMicrocredits.Int64() != 500 || !c2Row.CreatedAt.Equal(day1) || !c2Row.ExpiresAt.Equal(expiry) {
		t.Fatalf("unredeemed code = %+v", c2Row)
	}
	if c1Row.ID != id1 || c1Row.Status != api.RedeemCodeRedeemed || c1Row.RedeemedBy != "u1" ||
		!c1Row.RedeemedAt.Equal(claimAt) || !c1Row.ExpiresAt.Equal(expiry) {
		t.Fatalf("claimed code = %+v", c1Row)
	}
	claimed, total, err := s.ListRedeemCodes(ctx, "b1", api.RedeemCodeQuery{Status: api.RedeemCodeRedeemed}, 10, 0)
	if err != nil || total != 1 || len(claimed) != 1 || claimed[0].CodeSuffix != redeemCodeSuffix(c1) {
		t.Fatalf("redeemed codes = %+v total %d err %v", claimed, total, err)
	}
	unclaimed, total, err := s.ListRedeemCodes(ctx, "b1", api.RedeemCodeQuery{Status: api.RedeemCodeUnredeemed}, 10, 0)
	if err != nil || total != 1 || len(unclaimed) != 1 || unclaimed[0].CodeSuffix != redeemCodeSuffix(c2) {
		t.Fatalf("unredeemed codes = %+v total %d err %v", unclaimed, total, err)
	}
	codePage, total, err := s.ListRedeemCodes(ctx, "b1", api.RedeemCodeQuery{}, 1, 1)
	// Both codes share created_at, so the second row of the id DESC page is the
	// smaller hash-derived id (order does not depend on the plaintext).
	wantPageID := id1
	if id2 < id1 {
		wantPageID = id2
	}
	if err != nil || total != 2 || len(codePage) != 1 || codePage[0].ID != wantPageID {
		t.Fatalf("code page = %+v total %d err %v", codePage, total, err)
	}

	// Unknown batch: empty page, never fabricated rows.
	none, total, err := s.ListRedeemCodes(ctx, "missing", api.RedeemCodeQuery{}, 10, 0)
	if err != nil || total != 0 || len(none) != 0 {
		t.Fatalf("unknown batch codes = %d total %d err %v; want empty", len(none), total, err)
	}

	for _, tc := range []struct {
		name    string
		batchID string
		status  string
		limit   int
		offset  int
	}{
		{"bad batch status", "", "bogus", 10, 0},
		{"batch page too big", "", "", api.MaxPageSize + 1, 0},
		{"bad code status", "b1", "active", 10, 0},
		{"blank batch id", "  ", "", 10, 0},
		{"code page too big", "b1", "", api.MaxPageSize + 1, 0},
		{"negative code offset", "b1", "", 10, -1},
	} {
		if tc.batchID == "" {
			if _, _, err := s.ListRedeemBatches(ctx, api.RedeemBatchQuery{Status: tc.status}, tc.limit, tc.offset); !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("%s: error = %v, want ErrInvalidRequest", tc.name, err)
			}
			continue
		}
		if _, _, err := s.ListRedeemCodes(ctx, tc.batchID, api.RedeemCodeQuery{Status: tc.status}, tc.limit, tc.offset); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("%s: error = %v, want ErrInvalidRequest", tc.name, err)
		}
	}
}

func ids(entries []api.LedgerEntry) []string {
	out := make([]string, len(entries))
	for i, entry := range entries {
		out[i] = entry.ID
	}
	return out
}
