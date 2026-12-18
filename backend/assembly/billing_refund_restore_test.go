package assembly_test

// Real-database (SQLite + real store + real module) tests for the order
// read model, whole-order refund with a caller idempotency key, and the
// administrator-only Restore. Every assertion that matters is also read back
// from SQLite or the ledger, not only from the returned snapshot.

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"testing"

	billingapi "bashart/backend/capability/billing/api"
)

// allLedgerEntries reads the whole ledger page of the seeded user.
func allLedgerEntries(t *testing.T, g *adminSurfaceGraph) []billingapi.LedgerEntry {
	t.Helper()
	entries, total, err := g.graph.Billing.Ledger(context.Background(), g.user.UserID, "", 100, 0)
	if err != nil {
		t.Fatalf("ledger page: %v", err)
	}
	if int64(len(entries)) != total {
		t.Fatalf("ledger page = %d entries, total %d", len(entries), total)
	}
	return entries
}

// refundedRow reads the refund columns straight from SQLite.
func refundedRow(t *testing.T, g *adminSurfaceGraph, orderID string) (status string, refunded int64, key, refundedAt string) {
	t.Helper()
	if err := g.db.QueryRow(
		`SELECT status, refunded_microcredits, refund_idempotency_key, COALESCE(refunded_at, '') FROM billing_orders WHERE id = ?`, orderID,
	).Scan(&status, &refunded, &key, &refundedAt); err != nil {
		t.Fatalf("read refund columns of %s: %v", orderID, err)
	}
	return status, refunded, key, refundedAt
}

// TestOrderRead_ReturnsSnapshot reads the order back through Module.Order and
// checks the whole snapshot the task/view read model needs: status, money,
// charge limit, uncertain reason, usage availability and the price snapshot.
func TestOrderRead_ReturnsSnapshot(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "read-snapshot", 400, func(req *billingapi.ReserveRequest) {
		req.ChargeLimitSet = true
		req.ChargeLimitMicrocredits = *big.NewInt(300)
		req.BillingMode = "token"
		req.PriceTierID = "tier-7"
		req.PriceTierVersion = 7
		req.UserGroup = "pro"
		req.PriceCurrency = "USD"
		req.CurrencyRateMicrocredits = *big.NewInt(720_000)
		req.VideoFormulaTokens = 123
		req.ReferenceVideoDurationMillis = 5000
		req.ReferenceVideoPixels = 921600
		req.InputTokenPriceMicrocredits = *big.NewInt(10)
		req.OutputTokenPriceMicrocredits = *big.NewInt(30)
		req.CachedTokenPriceMicrocredits = *big.NewInt(3)
		req.CacheWriteTokenPriceMicrocredits = *big.NewInt(7)
		req.UnitPriceMicrocredits = *big.NewInt(9)
	})
	uncertain, err := g.graph.Billing.MarkUncertain(ctx, order.ID, "provider timeout")
	if err != nil {
		t.Fatalf("mark uncertain: %v", err)
	}
	read, err := g.graph.Billing.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order read: %v", err)
	}
	if read.ID != order.ID || read.UserID != g.user.UserID || read.Capability != "text" ||
		read.Status != "uncertain" || read.UncertainReason != "provider timeout" {
		t.Fatalf("order read identity/status = %+v", read)
	}
	if read.BillingMode != "token" || !read.UsageAvailable || read.MultiplierBPS != 10000 {
		t.Fatalf("order read mode/usage/bps = %q/%v/%d", read.BillingMode, read.UsageAvailable, read.MultiplierBPS)
	}
	if read.ReservedMicrocredits.Int64() != 400 || read.ActualMicrocredits.Sign() != 0 ||
		read.RefundedMicrocredits.Sign() != 0 || !read.ChargeLimitSet || read.ChargeLimitMicrocredits.Int64() != 300 {
		t.Fatalf("order read money/limit = reserved %s actual %s refunded %s limit %v/%s",
			read.ReservedMicrocredits.String(), read.ActualMicrocredits.String(), read.RefundedMicrocredits.String(),
			read.ChargeLimitSet, read.ChargeLimitMicrocredits.String())
	}
	if read.PriceTierID != "tier-7" || read.PriceTierVersion != 7 || read.UserGroup != "pro" || read.PriceCurrency != "USD" ||
		read.CurrencyRateMicrocredits.Int64() != 720_000 || read.VideoFormulaTokens != 123 ||
		read.ReferenceVideoDurationMillis != 5000 || read.ReferenceVideoPixels != 921600 {
		t.Fatalf("order read price metadata = %+v", read)
	}
	if read.InputTokenPriceMicrocredits.Int64() != 10 || read.OutputTokenPriceMicrocredits.Int64() != 30 ||
		read.CachedTokenPriceMicrocredits.Int64() != 3 || read.CacheWriteTokenPriceMicrocredits.Int64() != 7 ||
		read.UnitPriceMicrocredits.Int64() != 9 {
		t.Fatalf("order read token/unit prices = %d/%d/%d/%d/%d",
			read.InputTokenPriceMicrocredits.Int64(), read.OutputTokenPriceMicrocredits.Int64(),
			read.CachedTokenPriceMicrocredits.Int64(), read.CacheWriteTokenPriceMicrocredits.Int64(),
			read.UnitPriceMicrocredits.Int64())
	}
	if !read.RefundedAt.IsZero() || !read.SettledAt.IsZero() || !read.CreatedAt.Equal(order.CreatedAt) ||
		!read.UpdatedAt.Equal(uncertain.UpdatedAt) {
		t.Fatalf("order read timestamps = created %s updated %s settled %s refunded %s",
			read.CreatedAt, read.UpdatedAt, read.SettledAt, read.RefundedAt)
	}
}

// TestOrderRead_UnknownIsNotFound pins the two read failures: an unknown id is
// ErrNotFound and a blank id is ErrInvalidRequest (the store's zero order is
// never echoed as a real snapshot).
func TestOrderRead_UnknownIsNotFound(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	if _, err := g.graph.Billing.Order(ctx, "no-such-order"); !errors.Is(err, billingapi.ErrNotFound) {
		t.Fatalf("unknown order err = %v, want ErrNotFound", err)
	}
	if _, err := g.graph.Billing.Order(ctx, ""); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("blank order err = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.graph.Billing.Order(ctx, "   "); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("whitespace order err = %v, want ErrInvalidRequest", err)
	}
	order := reserveDeclaredOrder(t, g, "read-trim", 100, nil)
	trimmed, err := g.graph.Billing.Order(ctx, "  "+order.ID+"  ")
	if err != nil || trimmed.ID != order.ID {
		t.Fatalf("trimmed order read = %+v, %v", trimmed, err)
	}
}

// TestRefund_RejectsPartial pins the D6 choice: only a whole refund is
// accepted. A smaller amount is ErrInvalidRequest, a larger one ErrRefundExceeds,
// and neither moves the order, the balance or the ledger.
func TestRefund_RejectsPartial(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "refund-partial", 300, nil)
	before := allLedgerEntries(t, g)
	for _, amount := range []int64{1, 299} {
		if _, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(amount), g.admin.UserID, "partial", fmt.Sprintf("k-partial-%d", amount)); !errors.Is(err, billingapi.ErrInvalidRequest) {
			t.Fatalf("partial refund of %d err = %v, want ErrInvalidRequest", amount, err)
		}
	}
	if _, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(301), g.admin.UserID, "over", "k-over"); !errors.Is(err, billingapi.ErrRefundExceeds) {
		t.Fatalf("over refund err = %v, want ErrRefundExceeds", err)
	}
	if _, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(300), g.admin.UserID, "no key", "  "); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("blank refund key err = %v, want ErrInvalidRequest", err)
	}
	if got := len(allLedgerEntries(t, g)); got != len(before) {
		t.Fatalf("refused refunds wrote ledger rows: %d -> %d", len(before), got)
	}
	current, err := g.graph.Billing.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order read: %v", err)
	}
	if current.Status != "reserved" || current.RefundedMicrocredits.Sign() != 0 ||
		current.RefundIdempotencyKey != "" || !current.RefundedAt.IsZero() {
		t.Fatalf("refused refunds changed the order: %+v", current)
	}
	if status, refunded, key, refundedAt := refundedRow(t, g, order.ID); status != "reserved" || refunded != 0 || key != "" || refundedAt != "" {
		t.Fatalf("refused refund row = %s/%d/%q/%q", status, refunded, key, refundedAt)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 999_700 || account.ReservedMicrocredits.Int64() != 300 {
		t.Fatalf("refused refunds moved the balance: %s/%s, want 999700/300",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
	if refunds := orderLedgerEntries(t, g, "order_refund"); len(refunds) != 0 {
		t.Fatalf("refused refunds wrote order_refund rows: %+v", refunds)
	}
}

// TestRefund_SameKeyReplayIsIdempotent pins the replay: the whole refund
// stores the caller key, writes one order_refund row referenced
// "order:<id>:refund:<key>", and replaying the same key and amount returns the
// stored row with no new ledger row and no balance change.
func TestRefund_SameKeyReplayIsIdempotent(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "refund-replay", 300, nil)

	refunded, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(300), g.admin.UserID, "manual refund", "refund-key-1")
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	if refunded.Status != "refunded" || refunded.RefundedMicrocredits.Int64() != 300 ||
		refunded.RefundIdempotencyKey != "refund-key-1" || !refunded.RefundedAt.Equal(g.now) {
		t.Fatalf("refunded = %+v, want refunded at 300 with key refund-key-1 and refunded_at=%s", refunded, g.now)
	}
	if status, refundedAmount, key, refundedAt := refundedRow(t, g, order.ID); status != "refunded" || refundedAmount != 300 ||
		key != "refund-key-1" || refundedAt == "" {
		t.Fatalf("stored refund row = %s/%d/%q/%q", status, refundedAmount, key, refundedAt)
	}
	rows := allLedgerEntries(t, g)
	if len(rows) != 3 {
		t.Fatalf("ledger rows after whole refund = %d, want grant + reserve + refund", len(rows))
	}
	refunds := orderLedgerEntries(t, g, "order_refund")
	if len(refunds) != 1 || refunds[0].ReferenceKey != "order:"+order.ID+":refund:refund-key-1" ||
		refunds[0].AmountMicrocredits.Int64() != 300 || refunds[0].ActorUserID != g.admin.UserID ||
		refunds[0].OrderID != order.ID || refunds[0].Memo != "manual refund" {
		t.Fatalf("refund ledger = %+v, want one order:<id>:refund:refund-key-1 row at 300", refunds)
	}

	replay, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(300), g.admin.UserID, "manual refund retry", "refund-key-1")
	if err != nil {
		t.Fatalf("refund replay: %v", err)
	}
	if replay.Status != "refunded" || replay.RefundedMicrocredits.Int64() != 300 ||
		replay.RefundIdempotencyKey != "refund-key-1" || !replay.RefundedAt.Equal(refunded.RefundedAt) ||
		!replay.UpdatedAt.Equal(refunded.UpdatedAt) {
		t.Fatalf("refund replay = %+v, want the stored refunded row", replay)
	}
	if got := len(allLedgerEntries(t, g)); got != 3 {
		t.Fatalf("refund replay wrote ledger rows: %d, want 3", got)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 1_000_000 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after replay = %s/%s, want 1000000/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
}

// TestRefund_SameKeyDifferentAmountConflicts pins the fingerprint: on a
// refunded order the same key with a different amount conflicts
// (ErrInvalidRequest), and a different key is an illegal ordinary transition
// (ErrIllegalTransition); both leave the stored row and ledger untouched.
func TestRefund_SameKeyDifferentAmountConflicts(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "refund-conflict", 300, nil)
	refunded, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(300), g.admin.UserID, "manual refund", "refund-key-1")
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	before := allLedgerEntries(t, g)

	if _, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(200), g.admin.UserID, "same key, smaller amount", "refund-key-1"); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("same key different amount err = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(1), g.admin.UserID, "same key, tiny amount", "refund-key-1"); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("same key tiny amount err = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(300), g.admin.UserID, "different key", "refund-key-2"); !errors.Is(err, billingapi.ErrIllegalTransition) {
		t.Fatalf("different key after refunded err = %v, want ErrIllegalTransition", err)
	}

	current, err := g.graph.Billing.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order read: %v", err)
	}
	if current.Status != "refunded" || current.RefundedMicrocredits.Int64() != 300 ||
		current.RefundIdempotencyKey != "refund-key-1" || !current.RefundedAt.Equal(refunded.RefundedAt) {
		t.Fatalf("conflicting refunds changed the order: %+v", current)
	}
	if got := len(allLedgerEntries(t, g)); got != len(before) {
		t.Fatalf("conflicting refunds wrote ledger rows: %d -> %d", len(before), got)
	}
	if refunds := orderLedgerEntries(t, g, "order_refund"); len(refunds) != 1 || refunds[0].ReferenceKey != "order:"+order.ID+":refund:refund-key-1" {
		t.Fatalf("conflicting refunds changed the refund ledger: %+v", refunds)
	}
}

// TestRefund_AfterSettledIsRefused is M-4 restored at contract level: after a
// settlement the remaining R-A-F is zero and settled is terminal, so the
// difference, the whole hold and any small amount are refused with
// ErrIllegalTransition and move nothing.
func TestRefund_AfterSettledIsRefused(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "refund-after-settle", 300, func(req *billingapi.ReserveRequest) {
		req.OutputTokenPriceMicrocredits = *big.NewInt(1)
	})
	settled, err := g.graph.Billing.Settle(ctx, billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 200})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 100 {
		t.Fatalf("settled = %+v, want settled at 200 with 100 refunded", settled)
	}
	before := allLedgerEntries(t, g)
	for _, amount := range []int64{1, 100, 300} {
		if _, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(amount), g.admin.UserID, "late refund", fmt.Sprintf("k-late-%d", amount)); !errors.Is(err, billingapi.ErrIllegalTransition) {
			t.Fatalf("refund %d after settle err = %v, want ErrIllegalTransition", amount, err)
		}
	}
	current, err := g.graph.Billing.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order read: %v", err)
	}
	if current.Status != "settled" || current.ActualMicrocredits.Int64() != 200 ||
		current.RefundedMicrocredits.Int64() != 100 || current.RefundIdempotencyKey != "" || !current.RefundedAt.IsZero() {
		t.Fatalf("late refunds changed the settled order: %+v", current)
	}
	if got := len(allLedgerEntries(t, g)); got != len(before) || got != 4 {
		t.Fatalf("late refunds changed the ledger: %d -> %d, want 4", len(before), got)
	}
	refunds := orderLedgerEntries(t, g, "order_refund")
	if len(refunds) != 1 || refunds[0].ReferenceKey != "order:"+order.ID+":settle-refund" {
		t.Fatalf("order_refund rows = %+v, want only the settle-refund row", refunds)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 999_800 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after settle = %s/%s, want 999800/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
}

// TestRestore_RequiresAdminAndRecomputesWithinChargeLimit proves the actor gate
// and the recomputation: a blank actor is refused before any write, then the
// administrator restore recomputes the token actual from usage, truncates it at
// the charge limit, charges it from available with one order_settle row at
// "order:<id>:restore", rewrites Refunded=R-A and clears the refund fields.
func TestRestore_RequiresAdminAndRecomputesWithinChargeLimit(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "restore-limit", 500, func(req *billingapi.ReserveRequest) {
		req.ChargeLimitSet = true
		req.ChargeLimitMicrocredits = *big.NewInt(200)
		req.InputTokenPriceMicrocredits = *big.NewInt(1)
		req.OutputTokenPriceMicrocredits = *big.NewInt(1)
		req.CachedTokenPriceMicrocredits = *big.NewInt(1)
		req.CacheWriteTokenPriceMicrocredits = *big.NewInt(1)
	})
	if _, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(500), g.admin.UserID, "whole refund", "restore-key-1"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	before := allLedgerEntries(t, g)

	usage := billingapi.SettleRequest{OrderID: order.ID, InputTokens: 5, OutputTokens: 300, CachedTokens: 2, CacheWriteTokens: 1}
	if _, err := g.graph.Billing.Restore(ctx, "   ", usage); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("restore without an administrator actor err = %v, want ErrInvalidRequest", err)
	}
	if current, err := g.graph.Billing.Order(ctx, order.ID); err != nil || current.Status != "refunded" ||
		current.RefundedMicrocredits.Int64() != 500 || current.RefundIdempotencyKey != "restore-key-1" || current.RefundedAt.IsZero() {
		t.Fatalf("anonymous restore changed the order: %+v, %v", current, err)
	}
	if got := len(allLedgerEntries(t, g)); got != len(before) {
		t.Fatalf("anonymous restore wrote ledger rows: %d -> %d", len(before), got)
	}

	restored, err := g.graph.Billing.Restore(ctx, g.admin.UserID, usage)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	// 300 output tokens at 1 = 300, truncated to the 200 charge limit; the 300
	// difference to the 500 hold is the rewritten refunded amount.
	if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 200 ||
		restored.RefundedMicrocredits.Int64() != 300 || !restored.UsageAvailable ||
		restored.RefundIdempotencyKey != "" || !restored.RefundedAt.IsZero() ||
		restored.InputTokens != 5 || restored.OutputTokens != 300 || restored.CachedTokens != 2 ||
		restored.CacheWriteTokens != 1 || !restored.SettledAt.Equal(g.now) {
		t.Fatalf("restored = %+v, want settled 200 / refunded 300 / usage true / refund fields cleared / settled_at=%s", restored, g.now)
	}
	if status, actual, refunded, usageAvailable := declaredOrderRow(t, g, order.ID); status != "settled" || actual != 200 || refunded != 300 || usageAvailable != 1 {
		t.Fatalf("stored restored row = %s/%d/%d/%d, want settled/200/300/1", status, actual, refunded, usageAvailable)
	}
	if status, refunded, key, refundedAt := refundedRow(t, g, order.ID); status != "settled" || refunded != 300 || key != "" || refundedAt != "" {
		t.Fatalf("stored restored refund columns = %s/%d/%q/%q, want settled/300/empty/empty", status, refunded, key, refundedAt)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 999_800 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after restore = %s/%s, want 999800/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
	rows := allLedgerEntries(t, g)
	if len(rows) != 4 {
		t.Fatalf("ledger rows after restore = %d, want grant + reserve + refund + restore", len(rows))
	}
	settles := orderLedgerEntries(t, g, "order_settle")
	if len(settles) != 1 || settles[0].ReferenceKey != "order:"+order.ID+":restore" ||
		settles[0].AmountMicrocredits.Int64() != 200 || settles[0].ActorUserID != g.admin.UserID ||
		settles[0].OrderID != order.ID || settles[0].AvailableAfterMicrocredits.Int64() != 999_800 ||
		settles[0].ReservedAfterMicrocredits.Sign() != 0 {
		t.Fatalf("restore ledger = %+v, want one order_settle row at order:<id>:restore, amount 200, available-after 999800/reserved 0", settles)
	}
}

// TestRestore_RequiresEnoughAvailable proves the restore never makes available
// negative: when another hold has drained the balance below the recomputed
// actual the call fails with ErrInsufficientCredits, the order stays refunded
// (same key and refunded_at) and neither the ledger nor the balance moves.
// Releasing the competing hold lets the same restore succeed.
func TestRestore_RequiresEnoughAvailable(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "restore-short", 300, func(req *billingapi.ReserveRequest) {
		req.OutputTokenPriceMicrocredits = *big.NewInt(1)
	})
	if _, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(300), g.admin.UserID, "whole refund", "restore-short-key"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	// 1,000,000 - 300 + 300 = 1,000,000 available; hold 999,900 for another
	// order so only 100 remains, below the 200 actual.
	other := reserveDeclaredOrder(t, g, "restore-drain", 999_900, nil)
	before := allLedgerEntries(t, g)
	refundedAtBefore := g.now

	if _, err := g.graph.Billing.Restore(ctx, g.admin.UserID, billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 200}); !errors.Is(err, billingapi.ErrInsufficientCredits) {
		t.Fatalf("restore with insufficient available err = %v, want ErrInsufficientCredits", err)
	}
	current, err := g.graph.Billing.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order read: %v", err)
	}
	if current.Status != "refunded" || current.ActualMicrocredits.Sign() != 0 ||
		current.RefundedMicrocredits.Int64() != 300 || current.RefundIdempotencyKey != "restore-short-key" ||
		!current.RefundedAt.Equal(refundedAtBefore) || !current.SettledAt.IsZero() {
		t.Fatalf("refused restore changed the order: %+v", current)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 100 || account.ReservedMicrocredits.Int64() != 999_900 {
		t.Fatalf("refused restore moved the balance: %s/%s, want 100/999900",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
	if got := len(allLedgerEntries(t, g)); got != len(before) {
		t.Fatalf("refused restore wrote ledger rows: %d -> %d", len(before), got)
	}

	// Releasing the competing hold brings available back to 1,000,000.
	if _, err := g.graph.Billing.Refund(ctx, other.ID, *big.NewInt(999_900), g.admin.UserID, "release drain", "restore-drain-key"); err != nil {
		t.Fatalf("release competing hold: %v", err)
	}
	restored, err := g.graph.Billing.Restore(ctx, g.admin.UserID, billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 200})
	if err != nil {
		t.Fatalf("restore after release: %v", err)
	}
	if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 200 || restored.RefundedMicrocredits.Int64() != 100 {
		t.Fatalf("restored = %+v, want settled 200 / refunded 100", restored)
	}
	account, err = g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 999_800 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after restore = %s/%s, want 999800/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
}

// TestRefund_SettledNeverBecomesRefunded pins the settled -> refunded edge as
// permanently closed: even when the order was settled at the full hold (so no
// difference refund exists and the hold was fully consumed), neither the
// direct Refund nor AdminResolve("refund") can turn it into refunded, and no
// order_refund row is written.
func TestRefund_SettledNeverBecomesRefunded(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "settled-terminal", 400, func(req *billingapi.ReserveRequest) {
		req.OutputTokenPriceMicrocredits = *big.NewInt(1)
	})
	settled, err := g.graph.Billing.Settle(ctx, billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 400})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 400 || settled.RefundedMicrocredits.Sign() != 0 {
		t.Fatalf("settled = %+v, want settled at the full 400 hold with nothing refunded", settled)
	}
	before := allLedgerEntries(t, g)
	if got := len(orderLedgerEntries(t, g, "order_refund")); got != 0 {
		t.Fatalf("order_refund rows after a full-hold settle = %d, want 0", got)
	}
	for _, amount := range []int64{1, 400} {
		if _, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(amount), g.admin.UserID, "late", fmt.Sprintf("k-full-late-%d", amount)); !errors.Is(err, billingapi.ErrIllegalTransition) {
			t.Fatalf("Refund(%d) on settled err = %v, want ErrIllegalTransition", amount, err)
		}
	}
	// The operator refund path goes through the same whole-refund application
	// and must refuse a settled order as well.
	if _, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "refund", *big.NewInt(400), "operator refund"); !errors.Is(err, billingapi.ErrIllegalTransition) {
		t.Fatalf("AdminResolve refund on settled err = %v, want ErrIllegalTransition", err)
	}
	current, err := g.graph.Billing.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order read: %v", err)
	}
	if current.Status != "settled" || current.ActualMicrocredits.Int64() != 400 ||
		current.RefundedMicrocredits.Sign() != 0 || current.RefundIdempotencyKey != "" || !current.RefundedAt.IsZero() {
		t.Fatalf("late refunds changed the settled order: %+v", current)
	}
	if status, refunded, key, refundedAt := refundedRow(t, g, order.ID); status != "settled" || refunded != 0 || key != "" || refundedAt != "" {
		t.Fatalf("settled row after late refunds = %s/%d/%q/%q", status, refunded, key, refundedAt)
	}
	if got := len(allLedgerEntries(t, g)); got != len(before) || got != 3 {
		t.Fatalf("late refunds changed the ledger: %d -> %d, want 3 (grant+reserve+settle)", len(before), got)
	}
	if refunds := orderLedgerEntries(t, g, "order_refund"); len(refunds) != 0 {
		t.Fatalf("late refunds wrote order_refund rows: %+v", refunds)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 999_600 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after full-hold settle = %s/%s, want 999600/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
}

// TestRestore_ReplayIsIdempotent pins the settled replay: a second Restore
// (even with different usage) returns the stored settled snapshot without
// re-charging or re-reading usage; in-flight and unknown orders are refused.
func TestRestore_ReplayIsIdempotent(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "restore-replay", 500, func(req *billingapi.ReserveRequest) {
		req.ChargeLimitSet = true
		req.ChargeLimitMicrocredits = *big.NewInt(200)
		req.InputTokenPriceMicrocredits = *big.NewInt(1)
		req.OutputTokenPriceMicrocredits = *big.NewInt(1)
		req.CachedTokenPriceMicrocredits = *big.NewInt(1)
		req.CacheWriteTokenPriceMicrocredits = *big.NewInt(1)
	})
	if _, err := g.graph.Billing.Refund(ctx, order.ID, *big.NewInt(500), g.admin.UserID, "whole refund", "restore-replay-key"); err != nil {
		t.Fatalf("refund: %v", err)
	}
	restored, err := g.graph.Billing.Restore(ctx, g.admin.UserID, billingapi.SettleRequest{
		OrderID: order.ID, InputTokens: 7, OutputTokens: 300,
	})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 200 ||
		restored.RefundedMicrocredits.Int64() != 300 || restored.InputTokens != 7 || restored.OutputTokens != 300 ||
		!restored.UsageAvailable || restored.RefundIdempotencyKey != "" {
		t.Fatalf("restored = %+v, want settled 200 / refunded 300 / usage 7/300", restored)
	}
	before := allLedgerEntries(t, g)

	replay, err := g.graph.Billing.Restore(ctx, g.admin.UserID, billingapi.SettleRequest{
		OrderID: order.ID, InputTokens: 999, OutputTokens: 999, ActualDurationMillis: 12345,
	})
	if err != nil {
		t.Fatalf("restore replay: %v", err)
	}
	if replay.Status != "settled" || replay.ActualMicrocredits.Int64() != 200 ||
		replay.RefundedMicrocredits.Int64() != 300 || replay.InputTokens != 7 || replay.OutputTokens != 300 ||
		replay.ActualDurationMillis != 0 || !replay.SettledAt.Equal(restored.SettledAt) ||
		!replay.UpdatedAt.Equal(restored.UpdatedAt) {
		t.Fatalf("restore replay = %+v, want the stored restored row unchanged", replay)
	}
	if got := len(allLedgerEntries(t, g)); got != len(before) || got != 4 {
		t.Fatalf("restore replay wrote ledger rows: %d -> %d, want 4", len(before), got)
	}
	if settles := orderLedgerEntries(t, g, "order_settle"); len(settles) != 1 || settles[0].ReferenceKey != "order:"+order.ID+":restore" {
		t.Fatalf("order_settle rows after replay = %+v, want only the single restore row", settles)
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 999_800 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after replay = %s/%s, want 999800/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}

	// Restore is only the outgoing edge of refunded: an in-flight order is an
	// illegal transition, a missing one is ErrNotFound, a blank id is
	// ErrInvalidRequest.
	other := reserveDeclaredOrder(t, g, "restore-not-refunded", 100, nil)
	if _, err := g.graph.Billing.Restore(ctx, g.admin.UserID, billingapi.SettleRequest{OrderID: other.ID, OutputTokens: 10}); !errors.Is(err, billingapi.ErrIllegalTransition) {
		t.Fatalf("restore of a reserved order err = %v, want ErrIllegalTransition", err)
	}
	if _, err := g.graph.Billing.Restore(ctx, g.admin.UserID, billingapi.SettleRequest{OrderID: "missing-restore"}); !errors.Is(err, billingapi.ErrNotFound) {
		t.Fatalf("restore of an unknown order err = %v, want ErrNotFound", err)
	}
	if _, err := g.graph.Billing.Restore(ctx, g.admin.UserID, billingapi.SettleRequest{OrderID: "  "}); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("restore with a blank order id err = %v, want ErrInvalidRequest", err)
	}
	if after, err := g.graph.Billing.Order(ctx, other.ID); err != nil || after.Status != "reserved" || after.RefundedMicrocredits.Sign() != 0 {
		t.Fatalf("refused restores changed the in-flight order: %+v, %v", after, err)
	}
}

// TestAdminResolveRefundSynthesizesStableKey pins the operator-refund key
// derivation: AdminResolve keeps its signature and derives its key from actor,
// order, amount and note. The same request replays the stored refund, the
// ledger reference embeds the stored key, and a different note yields a
// different key that cannot refund twice.
func TestAdminResolveRefundSynthesizesStableKey(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	ctx := context.Background()
	order := reserveDeclaredOrder(t, g, "resolve-refund-key", 300, nil)
	if _, err := g.graph.Billing.MarkUncertain(ctx, order.ID, "provider ambiguous"); err != nil {
		t.Fatalf("uncertain: %v", err)
	}
	first, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "refund", *big.NewInt(300), "operator refund")
	if err != nil {
		t.Fatalf("admin resolve refund: %v", err)
	}
	key := first.RefundIdempotencyKey
	if first.Status != "refunded" || first.RefundedMicrocredits.Int64() != 300 || key == "" ||
		!strings.HasPrefix(key, "admin:") || !strings.Contains(key, order.ID) || !strings.Contains(key, g.admin.UserID) {
		t.Fatalf("admin resolved refund = %+v, want refunded at 300 with a derived admin key containing order and actor", first)
	}
	refunds := orderLedgerEntries(t, g, "order_refund")
	if len(refunds) != 1 || refunds[0].ReferenceKey != "order:"+order.ID+":refund:"+key ||
		refunds[0].AmountMicrocredits.Int64() != 300 || refunds[0].ActorUserID != g.admin.UserID {
		t.Fatalf("admin refund ledger = %+v, want order:<id>:refund:<derived key> at 300 by admin", refunds)
	}
	before := allLedgerEntries(t, g)

	replay, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "refund", *big.NewInt(300), "operator refund")
	if err != nil {
		t.Fatalf("admin resolve refund replay: %v", err)
	}
	if replay.Status != "refunded" || replay.RefundedMicrocredits.Int64() != 300 || replay.RefundIdempotencyKey != key ||
		!replay.RefundedAt.Equal(first.RefundedAt) {
		t.Fatalf("admin resolve replay = %+v, want the stored refunded row", replay)
	}
	if got := len(allLedgerEntries(t, g)); got != len(before) {
		t.Fatalf("admin resolve replay wrote ledger rows: %d -> %d", len(before), got)
	}
	// A different note is a different derived key, so it conflicts with the
	// existing refunded state instead of moving the ledger again.
	if _, err := g.graph.Billing.AdminResolve(ctx, g.admin.UserID, order.ID, "refund", *big.NewInt(300), "different note"); !errors.Is(err, billingapi.ErrIllegalTransition) {
		t.Fatalf("different-note admin refund err = %v, want ErrIllegalTransition", err)
	}
	if got := len(allLedgerEntries(t, g)); got != len(before) {
		t.Fatalf("conflicting admin refund wrote ledger rows: %d -> %d", len(before), got)
	}
}

// TestBillingSurfaces_RefundCallerKeyOverHTTP exercises the HTTP refund action
// on the real stack: a caller idempotency_key is stored and becomes the ledger
// reference, replaying the same request is a 200 with no second movement, the
// same key with a different amount is a 400 conflict and a different key after
// refunded is a 409 state conflict.
func TestBillingSurfaces_RefundCallerKeyOverHTTP(t *testing.T) {
	g := newDeclaredSettleGraph(t)
	rec := serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", billingReserveBody(g.user.UserID, "http-refund-key", 300), &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("reserve: status = %d body=%s", rec.Code, rec.Body.String())
	}
	order := decodeBillingOrder(t, rec)
	body := fmt.Sprintf(`{"action":"refund","order_id":%q,"microcredits":300,"reason":"manual","idempotency_key":"http-key-1","actor_user_id":"forged-evil"}`, order.ID)
	for i := 0; i < 2; i++ {
		rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", body, &g.admin))
		if rec.Code != http.StatusOK {
			t.Fatalf("admin refund %d: status = %d body=%s", i, rec.Code, rec.Body.String())
		}
	}
	if status, refunded, key, _ := refundedRow(t, g, order.ID); status != "refunded" || refunded != 300 || key != "http-key-1" {
		t.Fatalf("stored HTTP refund row = %s/%d/%q, want refunded/300/http-key-1", status, refunded, key)
	}
	refunds := orderLedgerEntries(t, g, "order_refund")
	if len(refunds) != 1 || refunds[0].ReferenceKey != "order:"+order.ID+":refund:http-key-1" || refunds[0].ActorUserID != g.admin.UserID {
		t.Fatalf("HTTP refund ledger = %+v, want one order:<id>:refund:http-key-1 row by the admin", refunds)
	}
	// Same key, different amount: request conflict (400).
	conflict := fmt.Sprintf(`{"action":"refund","order_id":%q,"microcredits":200,"reason":"manual","idempotency_key":"http-key-1"}`, order.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", conflict, &g.admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("same-key different-amount HTTP refund: status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
	// Different key after refunded: illegal transition (409).
	otherKey := fmt.Sprintf(`{"action":"refund","order_id":%q,"microcredits":300,"reason":"manual","idempotency_key":"http-key-2"}`, order.ID)
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/billing/orders", otherKey, &g.admin))
	if rec.Code != http.StatusConflict {
		t.Fatalf("different-key HTTP refund: status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}
	refunds = orderLedgerEntries(t, g, "order_refund")
	if len(refunds) != 1 {
		t.Fatalf("conflicting HTTP refunds wrote refund rows: %+v", refunds)
	}
}
