package billing

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/api/contracttest"
)

func adminAmount(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

// newAdminModule wires the real Module over the zero-IO contract ports and
// wraps NewID with a counter so a test can prove a refused admin call stops
// before the first id is minted (and therefore before any write).
func newAdminModule(t *testing.T) (*Module, *contracttest.AuditRecorder, *int) {
	t.Helper()
	deps, audit := contracttest.NewDeps()
	idCalls := 0
	nextID := deps.NewID
	deps.NewID = func() (string, error) {
		idCalls++
		return nextID()
	}
	module, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return module, audit, &idCalls
}

// TestAdminWrites_RejectBlankActorBeforeSideEffects pins the S7 gate for the
// three admin entries that previously had no actor check: AdminResolve,
// CreateRedeemBatch and AdminGrant refuse empty or whitespace-only actors with
// ErrInvalidRequest before minting an id, writing a ledger row, moving an order
// or appending an audit entry.
func TestAdminWrites_RejectBlankActorBeforeSideEffects(t *testing.T) {
	ctx := context.Background()
	module, audit, idCalls := newAdminModule(t)

	if _, err := module.AdminGrant(ctx, "admin-1", "user-1", adminAmount(1000), "seed"); err != nil {
		t.Fatalf("seed grant: %v", err)
	}
	order, err := module.AdminReserve(ctx, "admin-1", api.ReserveRequest{
		UserID:         "user-1",
		Capability:     "text",
		IdempotencyKey: "k-actor-gate",
		Microcredits:   adminAmount(100),
		BillingMode:    "token",
	})
	if err != nil {
		t.Fatalf("seed reserve: %v", err)
	}
	auditBefore := len(audit.Entries())
	accountBefore, err := module.Account(ctx, "user-1")
	if err != nil {
		t.Fatalf("account before: %v", err)
	}
	orderBefore, err := module.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order before: %v", err)
	}
	_, ledgerBefore, err := module.Ledger(ctx, "user-1", "", 100, 0)
	if err != nil {
		t.Fatalf("ledger before: %v", err)
	}
	*idCalls = 0

	blankActors := []string{"", " ", " \t\n "}
	for _, actor := range blankActors {
		if _, err := module.AdminResolve(ctx, actor, order.ID, "settle", adminAmount(50), "note"); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("AdminResolve(settle) with actor %q err = %v, want ErrInvalidRequest", actor, err)
		}
		if _, err := module.AdminResolve(ctx, actor, order.ID, "refund", adminAmount(100), "note"); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("AdminResolve(refund) with actor %q err = %v, want ErrInvalidRequest", actor, err)
		}
		if _, err := module.CreateRedeemBatch(ctx, actor, adminAmount(100), 2, "promo", time.Time{}); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("CreateRedeemBatch with actor %q err = %v, want ErrInvalidRequest", actor, err)
		}
		if _, err := module.AdminGrant(ctx, actor, "user-1", adminAmount(50), "memo"); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("AdminGrant with actor %q err = %v, want ErrInvalidRequest", actor, err)
		}
	}

	if *idCalls != 0 {
		t.Fatalf("blank-actor admin calls minted %d ids; the actor gate must run before any side effect", *idCalls)
	}
	if got := len(audit.Entries()); got != auditBefore {
		t.Fatalf("audit entries = %d, want %d (a refused admin write was audited)", got, auditBefore)
	}
	accountAfter, err := module.Account(ctx, "user-1")
	if err != nil {
		t.Fatalf("account after: %v", err)
	}
	if accountAfter.AvailableMicrocredits.Cmp(&accountBefore.AvailableMicrocredits) != 0 ||
		accountAfter.ReservedMicrocredits.Cmp(&accountBefore.ReservedMicrocredits) != 0 ||
		accountAfter.Version != accountBefore.Version {
		t.Fatalf("account moved: before=%+v after=%+v", accountBefore, accountAfter)
	}
	orderAfter, err := module.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order after: %v", err)
	}
	if orderAfter.Status != orderBefore.Status || orderAfter.ActualMicrocredits.Sign() != 0 ||
		orderAfter.RefundedMicrocredits.Sign() != 0 ||
		orderAfter.ReservedMicrocredits.Cmp(&orderBefore.ReservedMicrocredits) != 0 {
		t.Fatalf("order moved: before=%+v after=%+v", orderBefore, orderAfter)
	}
	_, ledgerAfter, err := module.Ledger(ctx, "user-1", "", 100, 0)
	if err != nil {
		t.Fatalf("ledger after: %v", err)
	}
	if ledgerAfter != ledgerBefore {
		t.Fatalf("ledger rows = %d, want %d (a refused admin write moved money)", ledgerAfter, ledgerBefore)
	}
}

// TestAdminWrites_TrimActorAndRecordIt is the valid path: a padded actor is
// trimmed before the write, the same trimmed actor lands in the audit entry,
// and the three previously ungated entries still perform their normal work.
func TestAdminWrites_TrimActorAndRecordIt(t *testing.T) {
	ctx := context.Background()
	module, audit, _ := newAdminModule(t)

	if _, err := module.AdminGrant(ctx, "  admin-grant  ", "user-1", adminAmount(1000), "seed"); err != nil {
		t.Fatalf("AdminGrant: %v", err)
	}
	if _, err := module.CreateRedeemBatch(ctx, "\tadmin-batch\n", adminAmount(100), 2, "promo", time.Time{}); err != nil {
		t.Fatalf("CreateRedeemBatch: %v", err)
	}
	refundOrder, err := module.AdminReserve(ctx, " admin-reserve ", api.ReserveRequest{
		UserID:         "user-1",
		Capability:     "text",
		IdempotencyKey: "k-valid-refund",
		Microcredits:   adminAmount(100),
		BillingMode:    "token",
	})
	if err != nil {
		t.Fatalf("AdminReserve(refund): %v", err)
	}
	if _, err := module.AdminResolve(ctx, " admin-resolve ", refundOrder.ID, "refund", adminAmount(100), "operator refund"); err != nil {
		t.Fatalf("AdminResolve(refund): %v", err)
	}
	settleOrder, err := module.AdminReserve(ctx, " admin-reserve-2 ", api.ReserveRequest{
		UserID:         "user-1",
		Capability:     "text",
		IdempotencyKey: "k-valid-settle",
		Microcredits:   adminAmount(100),
		BillingMode:    "token",
	})
	if err != nil {
		t.Fatalf("AdminReserve(settle): %v", err)
	}
	if _, err := module.AdminResolve(ctx, " admin-settle ", settleOrder.ID, "settle", adminAmount(50), "operator settle"); err != nil {
		t.Fatalf("AdminResolve(settle): %v", err)
	}

	refunded, err := module.Order(ctx, refundOrder.ID)
	if err != nil {
		t.Fatalf("refunded order: %v", err)
	}
	if refunded.Status != "refunded" || refunded.RefundedMicrocredits.Cmp(big.NewInt(100)) != 0 {
		t.Fatalf("refunded order = %+v, want status refunded and 100 refunded", refunded)
	}
	settled, err := module.Order(ctx, settleOrder.ID)
	if err != nil {
		t.Fatalf("settled order: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Cmp(big.NewInt(50)) != 0 {
		t.Fatalf("settled order = %+v, want status settled and actual 50", settled)
	}

	want := []struct {
		action string
		actor  string
	}{
		{"billing.admin_grant", "admin-grant"},
		{"billing.redeem_batch_create", "admin-batch"},
		{"billing.admin_reserve", "admin-reserve"},
		{"billing.admin_resolve", "admin-resolve"},
		{"billing.admin_reserve", "admin-reserve-2"},
		{"billing.admin_resolve", "admin-settle"},
	}
	entries := audit.Entries()
	if len(entries) != len(want) {
		t.Fatalf("audit entries = %d, want %d: %+v", len(entries), len(want), entries)
	}
	for i, w := range want {
		if entries[i].Action != w.action || entries[i].ActorUserID != w.actor {
			t.Fatalf("audit entry %d = action %q actor %q, want action %q actor %q",
				i, entries[i].Action, entries[i].ActorUserID, w.action, w.actor)
		}
	}
}
