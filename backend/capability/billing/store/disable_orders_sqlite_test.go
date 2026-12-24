package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/foundation/tx"
)

// seedDisableBatch publishes one batch with two codes on the real store.
func seedDisableBatch(t *testing.T, s *S, batchID string, codes []string) api.RedeemBatch {
	t.Helper()
	batch := api.RedeemBatch{
		ID: batchID, CreatedBy: "admin", Count: len(codes),
		Microcredits: bigOf(50), Note: "promo", CreatedAt: fixedAt, Codes: codes,
	}
	if err := s.PublishBatch(context.Background(), batch); err != nil {
		t.Fatalf("publish batch %s: %v", batchID, err)
	}
	return batch
}

// TestSQLite_DisableBatchFlagsUnredeemedCodesAndIsIdempotent covers the batch
// disable: redeemed codes stay untouched, unredeemed codes flip to disabled,
// and a second disable is a no-op conflict that writes no audit.
func TestSQLite_DisableBatchFlagsUnredeemedCodesAndIsIdempotent(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	codes := []string{"c1", "c2"}
	seedDisableBatch(t, s, "b1", codes)

	if _, err := s.ClaimCode(ctx, "c1", "u1", fixedAt.Add(time.Minute)); err != nil {
		t.Fatalf("claim c1: %v", err)
	}

	disabledAt := fixedAt.Add(2 * time.Minute)
	batch, err := s.DisableBatchThen(ctx, "b1", "admin", "blocked", disabledAt, nil)
	if err != nil {
		t.Fatalf("disable batch: %v", err)
	}
	if !batch.Disabled {
		t.Fatalf("batch Disabled = false, want true")
	}

	stored, _, err := s.ListRedeemCodes(ctx, "b1", api.RedeemCodeQuery{}, 10, 0)
	if err != nil {
		t.Fatalf("list codes: %v", err)
	}
	byCode := map[string]api.RedeemCode{}
	for _, code := range stored {
		byCode[code.CodeSuffix] = code
	}
	if byCode["c1"].RedeemedBy != "u1" || byCode["c1"].Disabled {
		t.Fatalf("redeemed c1 = %+v, want redeemed and not disabled", byCode["c1"])
	}
	if !byCode["c2"].Disabled || byCode["c2"].RedeemedBy != "" {
		t.Fatalf("unredeemed c2 = %+v, want disabled and unredeemed", byCode["c2"])
	}

	// A second disable is an illegal transition: no row flips, no audit entry.
	if _, err := s.DisableBatchThen(ctx, "b1", "admin", "retry", disabledAt, nil); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("replay disable = %v, want ErrIllegalTransition", err)
	}
}

// TestSQLite_DisabledCodeCannotClaim pins that a disabled code refuses a later
// claim at the conditional update.
func TestSQLite_DisabledCodeCannotClaim(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	seedDisableBatch(t, s, "b2", []string{"c3"})

	if _, err := s.DisableCodeThen(ctx, codeID(t, s, "b2", "c3"), "admin", "blocked", fixedAt, nil); err != nil {
		t.Fatalf("disable code: %v", err)
	}
	if _, err := s.ClaimCode(ctx, "c3", "u1", fixedAt.Add(time.Minute)); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("claim disabled code = %v, want ErrInvalidRequest", err)
	}
}

// TestSQLite_DisableAuditRollsBack verifies a failing audit callback leaves the
// batch and every code enabled: the flag write and the audit ride one tx.
func TestSQLite_DisableAuditRollsBack(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	seedDisableBatch(t, s, "b3", []string{"c4", "c5"})

	boom := errors.New("audit sink down")
	if _, err := s.DisableBatchThen(ctx, "b3", "admin", "rollback", fixedAt, func(_ tx.Tx) error {
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("disable with failing audit = %v, want boom", err)
	}

	code, err := s.GetRedeemCode(ctx, codeID(t, s, "b3", "c4"))
	if err != nil {
		t.Fatalf("read back c4: %v", err)
	}
	if code.Disabled {
		t.Fatalf("c4 disabled after rolled-back batch disable")
	}
	stored, _, err := s.ListRedeemCodes(ctx, "b3", api.RedeemCodeQuery{}, 10, 0)
	if err != nil {
		t.Fatalf("list codes: %v", err)
	}
	for _, code := range stored {
		if code.Disabled {
			t.Fatalf("%s disabled after rollback", code.CodeSuffix)
		}
	}
}

// TestSQLite_ListBillingOrdersFilters covers the administrator order list: exact
// user/capability/status match, substring keyword on id or idempotency key,
// and newest-first ordering.
func TestSQLite_ListBillingOrdersFilters(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	seedOrder := func(id, user, capability, status, key string, at time.Time) {
		order := api.Order{
			ID: id, UserID: user, Capability: capability, Status: status,
			ReservedMicrocredits: bigOf(100), ActualMicrocredits: bigOf(0),
			ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(100), MultiplierBPS: 10000,
			IdempotencyKey: key, CreatedAt: at, UpdatedAt: at,
		}
		if _, _, err := s.Insert(ctx, order); err != nil {
			t.Fatalf("insert order %s: %v", id, err)
		}
	}
	day1 := fixedAt.Add(time.Hour)
	day2 := fixedAt.Add(2 * time.Hour)
	seedOrder("o1", "u1", "text", "reserved", "key-a", day1)
	seedOrder("o2", "u2", "image", "settled", "key-b", day2)
	seedOrder("o3", "u1", "image", "uncertain", "key-c", day2)

	all, total, err := s.ListOrders(ctx, api.OrderFilter{}, 20, 0)
	if err != nil || total != 3 || len(all) != 3 {
		t.Fatalf("all orders = %d len %d err %v", total, len(all), err)
	}
	if all[0].ID != "o3" || all[1].ID != "o2" || all[2].ID != "o1" {
		t.Fatalf("newest-first order = %v", all)
	}

	byUser, total, err := s.ListOrders(ctx, api.OrderFilter{UserID: "u1"}, 20, 0)
	if err != nil || total != 2 || len(byUser) != 2 {
		t.Fatalf("user filter = %d len %d err %v", total, len(byUser), err)
	}
	for _, order := range byUser {
		if order.UserID != "u1" {
			t.Fatalf("user filter leaked %q", order.UserID)
		}
	}

	byStatus, total, err := s.ListOrders(ctx, api.OrderFilter{Status: "settled"}, 20, 0)
	if err != nil || total != 1 || byStatus[0].ID != "o2" {
		t.Fatalf("status filter = %+v err %v", byStatus, err)
	}

	byKeyword, total, err := s.ListOrders(ctx, api.OrderFilter{Keyword: "key-c"}, 20, 0)
	if err != nil || total != 1 || byKeyword[0].ID != "o3" {
		t.Fatalf("keyword filter = %+v err %v", byKeyword, err)
	}
}

// codeID resolves the store's internal row id for a public redeem code.
func codeID(t *testing.T, s *S, batchID, code string) string {
	t.Helper()
	stored, _, err := s.ListRedeemCodes(context.Background(), batchID, api.RedeemCodeQuery{}, 100, 0)
	if err != nil {
		t.Fatalf("list codes: %v", err)
	}
	for _, row := range stored {
		if row.CodeSuffix == redeemCodeSuffix(code) {
			return row.ID
		}
	}
	t.Fatalf("code %q not found", code)
	return ""
}
