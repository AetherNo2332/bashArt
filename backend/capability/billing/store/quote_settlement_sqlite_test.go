package store

// Real-SQLite proof that the quote snapshot and order settlement agree on the
// same money. A fixed image quote and a per-second video quote are reserved for
// the quoted total and then settled with the quoted image count / duration as
// the measured usage; PlanSettle must charge exactly the quoted amount. The
// quote itself is a pure function, so this is the end-to-end tie between the
// rounded Quote a consumer reserves and the order snapshot the store persists.

import (
	"context"
	"testing"

	billingapi "bashart/backend/capability/billing/api"
)

func TestQuote_ReservedAndSettledAmountsMatchOnRealSQLite(t *testing.T) {
	ctx := context.Background()
	const grant = int64(1_000_000)

	s, _ := seedAtomicGrant(t, "u1", grant)
	module := newBillingOverSQL(t, s, &billingAuditRecorder{})

	// Fixed image: 3 images * 250000 microcredits * 9000 bps / 10000 = 675000.
	fixedQuote, err := module.Quote(ctx, billingapi.QuoteRequest{
		Capability: "image", BillingMode: "fixed", ImageCount: 3,
		UnitPriceMicrocredits: bigOf(250_000), MultiplierBPS: 9000,
		PriceCurrency: "CNY", CurrencyRateMicrocredits: bigOf(140_000),
	})
	if err != nil {
		t.Fatalf("quote fixed image: %v", err)
	}
	if fixedQuote.BillingMode != "fixed" || fixedQuote.Quantity != 3 || fixedQuote.Microcredits.Int64() != 675_000 {
		t.Fatalf("fixed quote = %+v, want mode fixed, 3 images, 675000 microcredits", fixedQuote)
	}
	fixedOrder, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: fixedQuote.Capability, IdempotencyKey: "quote-fixed-image",
		Microcredits: fixedQuote.Microcredits, BillingMode: fixedQuote.BillingMode,
		MultiplierBPS: fixedQuote.MultiplierBPS, PriceCurrency: fixedQuote.PriceCurrency,
		CurrencyRateMicrocredits: fixedQuote.CurrencyRateMicrocredits,
		UnitPriceMicrocredits:    fixedQuote.UnitPriceMicrocredits,
	})
	if err != nil {
		t.Fatalf("reserve fixed image: %v", err)
	}
	if fixedOrder.Status != "reserved" || fixedOrder.ReservedMicrocredits.Cmp(&fixedQuote.Microcredits) != 0 {
		t.Fatalf("fixed order hold = %+v, want the quoted %s", fixedOrder, fixedQuote.Microcredits.String())
	}
	account, err := module.Account(ctx, "u1")
	if err != nil {
		t.Fatalf("account after fixed reserve: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != grant-675_000 || account.ReservedMicrocredits.Int64() != 675_000 {
		t.Fatalf("account after fixed reserve = %s/%s, want %d/675000",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String(), grant-675_000)
	}

	// Fixed settlement charges Actual = Reserved: the quote total needs no
	// difference refund and leaves nothing held.
	settledFixed, err := module.Settle(ctx, billingapi.SettleRequest{OrderID: fixedOrder.ID})
	if err != nil {
		t.Fatalf("settle fixed image: %v", err)
	}
	if settledFixed.Status != "settled" || settledFixed.ActualMicrocredits.Cmp(&fixedQuote.Microcredits) != 0 ||
		settledFixed.RefundedMicrocredits.Sign() != 0 {
		t.Fatalf("settled fixed order = %+v, want actual=%s and no refund", settledFixed, fixedQuote.Microcredits.String())
	}
	account, err = module.Account(ctx, "u1")
	if err != nil {
		t.Fatalf("account after fixed settle: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != grant-675_000 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after fixed settle = %s/%s, want %d/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String(), grant-675_000)
	}

	// Per-second video: ceil(2501ms/1000) = 3 seconds; 3 * 1000 * 9500 / 10000
	// = 2850. Settling the same 2501ms must charge exactly that quote.
	const durationMillis = int64(2501)
	perSecondQuote, err := module.Quote(ctx, billingapi.QuoteRequest{
		Capability: "video", BillingMode: "per_second", DurationMillis: durationMillis,
		UnitPriceMicrocredits: bigOf(1000), MultiplierBPS: 9500,
		PriceCurrency: "USD", CurrencyRateMicrocredits: bigOf(700_000),
	})
	if err != nil {
		t.Fatalf("quote per_second video: %v", err)
	}
	if perSecondQuote.BillingMode != "per_second" || perSecondQuote.Quantity != 3 || perSecondQuote.Microcredits.Int64() != 2850 {
		t.Fatalf("per_second quote = %+v, want mode per_second, 3 seconds, 2850 microcredits", perSecondQuote)
	}
	perSecondOrder, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: perSecondQuote.Capability, IdempotencyKey: "quote-per-second-video",
		Microcredits: perSecondQuote.Microcredits, BillingMode: perSecondQuote.BillingMode,
		MultiplierBPS: perSecondQuote.MultiplierBPS, PriceCurrency: perSecondQuote.PriceCurrency,
		CurrencyRateMicrocredits: perSecondQuote.CurrencyRateMicrocredits,
		UnitPriceMicrocredits:    perSecondQuote.UnitPriceMicrocredits,
	})
	if err != nil {
		t.Fatalf("reserve per_second video: %v", err)
	}
	if perSecondOrder.Status != "reserved" || perSecondOrder.ReservedMicrocredits.Cmp(&perSecondQuote.Microcredits) != 0 {
		t.Fatalf("per_second order hold = %+v, want the quoted %s", perSecondOrder, perSecondQuote.Microcredits.String())
	}
	settledPerSecond, err := module.Settle(ctx, billingapi.SettleRequest{
		OrderID: perSecondOrder.ID, ActualDurationMillis: durationMillis,
	})
	if err != nil {
		t.Fatalf("settle per_second video: %v", err)
	}
	if settledPerSecond.Status != "settled" || settledPerSecond.ActualMicrocredits.Cmp(&perSecondQuote.Microcredits) != 0 ||
		settledPerSecond.RefundedMicrocredits.Sign() != 0 {
		t.Fatalf("settled per_second order = %+v, want actual=%s and no refund", settledPerSecond, perSecondQuote.Microcredits.String())
	}
	account, err = module.Account(ctx, "u1")
	if err != nil {
		t.Fatalf("account after per_second settle: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != grant-675_000-2850 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("account after both settles = %s/%s, want %d/0",
			account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String(), grant-675_000-2850)
	}

	// The persisted order snapshot is the quote snapshot: canonical mode, fused
	// multiplier, unit price and currency metadata all survive the round trip.
	storedFixed, err := module.Order(ctx, fixedOrder.ID)
	if err != nil {
		t.Fatalf("read fixed order: %v", err)
	}
	if storedFixed.BillingMode != "fixed" || storedFixed.MultiplierBPS != 9000 ||
		storedFixed.UnitPriceMicrocredits.Int64() != 250_000 ||
		storedFixed.PriceCurrency != "CNY" || storedFixed.CurrencyRateMicrocredits.Int64() != 140_000 {
		t.Fatalf("stored fixed snapshot = %+v", storedFixed)
	}
	storedPerSecond, err := module.Order(ctx, perSecondOrder.ID)
	if err != nil {
		t.Fatalf("read per_second order: %v", err)
	}
	if storedPerSecond.BillingMode != "per_second" || storedPerSecond.MultiplierBPS != 9500 ||
		storedPerSecond.UnitPriceMicrocredits.Int64() != 1000 ||
		storedPerSecond.PriceCurrency != "USD" || storedPerSecond.CurrencyRateMicrocredits.Int64() != 700_000 {
		t.Fatalf("stored per_second snapshot = %+v", storedPerSecond)
	}
}
