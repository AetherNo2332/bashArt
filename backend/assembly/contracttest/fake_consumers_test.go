// Package contracttest holds api-only fake consumers for the Slice 2 intake
// contracts. Nothing here imports a capability implementation: the fakes and
// the consumer code only use the exported api types, so a passing file proves
// that an S2-style consumer can express the behaviour through the contract.
//
// These tests are not persistence evidence. Real transaction, audit, quota and
// HTTP behaviour is proven by the capability tests and the assembly graph tests;
// this package only pins "the api is sufficient to write the consumer".
package contracttest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	auditapi "bashart/backend/capability/audit/api"
	billingapi "bashart/backend/capability/billing/api"
	identityapi "bashart/backend/capability/identity/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	"bashart/backend/foundation/tx"
)

// errRetryDenied is a consumer-side classification: ApplyRetryCap must fail
// closed (deny the retry) when the order snapshot is missing or has no cap.
var errRetryDenied = errors.New("consumer: retry cap cannot be established")

type taskBillingSnapshot struct {
	Status   string
	Amount   int64
	Charged  int64
	Refunded int64
}

type taskUsage struct {
	InputTokens          int64
	OutputTokens         int64
	CachedTokens         int64
	CacheWriteTokens     int64
	ActualDurationMillis int64
}

// orderManagerFake implements only the methods a consumer needs; the embedded
// interface keeps it compiling when unrelated methods are added to the port.
type orderManagerFake struct {
	billingapi.OrderManager

	order   billingapi.Order
	readErr error

	reserveResult billingapi.Order
	reserveReq    *billingapi.ReserveRequest
	settleReq     *billingapi.SettleRequest
	restoreActor  string
	restoreReq    *billingapi.SettleRequest
	refundCalls   int
}

func (f *orderManagerFake) Order(_ context.Context, orderID string) (billingapi.Order, error) {
	if f.readErr != nil {
		return billingapi.Order{}, f.readErr
	}
	if f.order.ID == "" || f.order.ID != orderID {
		return billingapi.Order{}, billingapi.ErrNotFound
	}
	return f.order, nil
}

func (f *orderManagerFake) Reserve(_ context.Context, req billingapi.ReserveRequest) (billingapi.Order, error) {
	f.reserveReq = &req
	if f.reserveResult.ID != "" {
		return f.reserveResult, nil
	}
	return billingapi.Order{
		ID:                   "ord-1",
		UserID:               req.UserID,
		Capability:           req.Capability,
		Status:               "reserved",
		BillingMode:          req.BillingMode,
		ReservedMicrocredits: req.Microcredits,
		IdempotencyKey:       req.IdempotencyKey,
	}, nil
}

func (f *orderManagerFake) Settle(_ context.Context, req billingapi.SettleRequest) (billingapi.Order, error) {
	f.settleReq = &req
	return f.order, nil
}

func (f *orderManagerFake) Restore(_ context.Context, actorUserID string, req billingapi.SettleRequest) (billingapi.Order, error) {
	f.restoreActor = actorUserID
	f.restoreReq = &req
	return f.order, nil
}

func (f *orderManagerFake) Refund(context.Context, string, big.Int, string, string, string) (billingapi.Order, error) {
	f.refundCalls++
	return billingapi.Order{}, errors.New("consumer must not call Refund for a settled order")
}

func credits(n int64) big.Int {
	var v big.Int
	v.SetInt64(n)
	return v
}

// snapshotBilling maps the billing read model to the task snapshot shape
// (TSK-04: Billing{Status, Amount, Charged, Refunded}). Amount is the hold,
// Charged is the settled actual, Refunded carries both difference refunds and
// whole-order refunds.
func snapshotBilling(ctx context.Context, orders billingapi.OrderManager, orderID string) (taskBillingSnapshot, error) {
	order, err := orders.Order(ctx, orderID)
	if err != nil {
		return taskBillingSnapshot{}, err
	}
	return taskBillingSnapshot{
		Status:   order.Status,
		Amount:   order.ReservedMicrocredits.Int64(),
		Charged:  order.ActualMicrocredits.Int64(),
		Refunded: order.RefundedMicrocredits.Int64(),
	}, nil
}

func TestFakeConsumer_TaskSnapshotBilling(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name  string
		order billingapi.Order
		want  taskBillingSnapshot
	}{
		{
			name: "reserved hold",
			order: billingapi.Order{
				ID: "ord-1", Status: "reserved",
				ReservedMicrocredits: credits(1000),
			},
			want: taskBillingSnapshot{Status: "reserved", Amount: 1000, Charged: 0, Refunded: 0},
		},
		{
			name: "settled with a difference refund",
			order: billingapi.Order{
				ID: "ord-1", Status: "settled",
				ReservedMicrocredits: credits(1000), ActualMicrocredits: credits(80),
				RefundedMicrocredits: credits(920),
			},
			want: taskBillingSnapshot{Status: "settled", Amount: 1000, Charged: 80, Refunded: 920},
		},
		{
			name: "settled capped at the charge limit",
			order: billingapi.Order{
				ID: "ord-1", Status: "settled", ChargeLimitSet: true,
				ChargeLimitMicrocredits: credits(500), ReservedMicrocredits: credits(1000),
				ActualMicrocredits: credits(500), RefundedMicrocredits: credits(500),
			},
			want: taskBillingSnapshot{Status: "settled", Amount: 1000, Charged: 500, Refunded: 500},
		},
		{
			name: "whole-order refunded",
			order: billingapi.Order{
				ID: "ord-1", Status: "refunded",
				ReservedMicrocredits: credits(1000), RefundedMicrocredits: credits(1000),
			},
			want: taskBillingSnapshot{Status: "refunded", Amount: 1000, Charged: 0, Refunded: 1000},
		},
		{
			name: "uncertain",
			order: billingapi.Order{
				ID: "ord-1", Status: "uncertain", UncertainReason: "provider result unknown",
				ReservedMicrocredits: credits(600),
			},
			want: taskBillingSnapshot{Status: "uncertain", Amount: 600, Charged: 0, Refunded: 0},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orders := &orderManagerFake{order: tc.order}
			got, err := snapshotBilling(ctx, orders, "ord-1")
			if err != nil {
				t.Fatalf("snapshotBilling: %v", err)
			}
			if got != tc.want {
				t.Fatalf("snapshot = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestFakeConsumer_TaskSettleSendsUsage: a consumer sends measured usage, not
// a computed amount. The compile-time absence of a money field on
// SettleRequest plus the captured request proves the consumer expresses the
// task-level equation without recomputing the price.
func TestFakeConsumer_TaskSettleSendsUsage(t *testing.T) {
	ctx := context.Background()
	orders := &orderManagerFake{order: billingapi.Order{
		ID: "ord-1", Status: "settled",
		ReservedMicrocredits: credits(1000), ActualMicrocredits: credits(80),
		RefundedMicrocredits: credits(920), UsageAvailable: true,
	}}
	usage := taskUsage{InputTokens: 1000, OutputTokens: 400, CachedTokens: 100, CacheWriteTokens: 50, ActualDurationMillis: 12000}
	req := billingapi.SettleRequest{
		OrderID:              "ord-1",
		InputTokens:          usage.InputTokens,
		OutputTokens:         usage.OutputTokens,
		CachedTokens:         usage.CachedTokens,
		CacheWriteTokens:     usage.CacheWriteTokens,
		ActualDurationMillis: usage.ActualDurationMillis,
	}
	settled, err := orders.Settle(ctx, req)
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if orders.settleReq == nil {
		t.Fatal("Settle was not called")
	}
	if *orders.settleReq != req {
		t.Fatalf("captured SettleRequest = %+v, want %+v", *orders.settleReq, req)
	}
	if settled.Status != "settled" {
		t.Fatalf("settled status = %q, want settled", settled.Status)
	}
}

// TestFakeConsumer_BillingChargeLimitAndDifference: the difference below the
// hold is already refunded by Settle and the order stays settled; a consumer
// reads one snapshot and must not issue a Refund for the difference.
func TestFakeConsumer_BillingChargeLimitAndDifference(t *testing.T) {
	ctx := context.Background()
	orders := &orderManagerFake{order: billingapi.Order{
		ID: "ord-1", Status: "settled", ChargeLimitSet: true,
		ChargeLimitMicrocredits: credits(500), ReservedMicrocredits: credits(1000),
		ActualMicrocredits: credits(500), RefundedMicrocredits: credits(500),
		UsageAvailable: true,
	}}
	snapshot, err := snapshotBilling(ctx, orders, "ord-1")
	if err != nil {
		t.Fatalf("snapshotBilling: %v", err)
	}
	if snapshot.Status != "settled" {
		t.Fatalf("status = %q, want settled (a capped settle is not a refund)", snapshot.Status)
	}
	if snapshot.Charged != 500 || snapshot.Refunded != 500 || snapshot.Amount != 1000 {
		t.Fatalf("snapshot = %+v, want Amount 1000, Charged 500, Refunded 500", snapshot)
	}
	if orders.refundCalls != 0 {
		t.Fatalf("consumer called Refund %d time(s); the difference is part of Settle", orders.refundCalls)
	}
}

// reserveSnapshotRequest returns the full frozen price snapshot a consumer
// would build from its trusted quote. Every field is non-zero so a dropped
// field is visible in the capture assertion below.
func reserveSnapshotRequest() billingapi.ReserveRequest {
	return billingapi.ReserveRequest{
		UserID: "u1", Capability: "video", IdempotencyKey: "task-1-reserve",
		Microcredits: credits(1000), ChargeLimitSet: true, ChargeLimitMicrocredits: credits(800),
		MultiplierBPS: 9500, BillingMode: "token", PriceTierID: "tier-video-1080", PriceTierVersion: 3,
		UserGroup: "default", PriceCurrency: "CNY", CurrencyRateMicrocredits: credits(140000),
		VideoFormulaTokens: 250, ReferenceVideoDurationMillis: 3000, ReferenceVideoPixels: 1920 * 1080,
		InputTokenPriceMicrocredits: credits(2), OutputTokenPriceMicrocredits: credits(20),
		CachedTokenPriceMicrocredits: credits(1), CacheWriteTokenPriceMicrocredits: credits(5),
		UnitPriceMicrocredits: credits(9),
	}
}

func TestFakeConsumer_OrderPriceSnapshotComplete(t *testing.T) {
	ctx := context.Background()
	want := reserveSnapshotRequest()
	orders := &orderManagerFake{}
	if _, err := orders.Reserve(ctx, want); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if orders.reserveReq == nil {
		t.Fatal("Reserve was not called")
	}
	got := *orders.reserveReq
	if got.UserID != want.UserID || got.Capability != want.Capability ||
		got.IdempotencyKey != want.IdempotencyKey || got.Microcredits.Cmp(&want.Microcredits) != 0 {
		t.Fatalf("reserve identity fields = %+v, want user/capability/key/hold from request", got)
	}
	if got.BillingMode != want.BillingMode || got.PriceTierID != want.PriceTierID ||
		got.PriceTierVersion != want.PriceTierVersion || got.UserGroup != want.UserGroup ||
		got.PriceCurrency != want.PriceCurrency || got.MultiplierBPS != want.MultiplierBPS ||
		got.VideoFormulaTokens != want.VideoFormulaTokens ||
		got.ReferenceVideoDurationMillis != want.ReferenceVideoDurationMillis ||
		got.ReferenceVideoPixels != want.ReferenceVideoPixels || !got.ChargeLimitSet ||
		got.ChargeLimitMicrocredits.Cmp(&want.ChargeLimitMicrocredits) != 0 {
		t.Fatalf("reserve snapshot scalar fields lost: %+v", got)
	}
	if got.CurrencyRateMicrocredits.Cmp(&want.CurrencyRateMicrocredits) != 0 ||
		got.InputTokenPriceMicrocredits.Cmp(&want.InputTokenPriceMicrocredits) != 0 ||
		got.OutputTokenPriceMicrocredits.Cmp(&want.OutputTokenPriceMicrocredits) != 0 ||
		got.CachedTokenPriceMicrocredits.Cmp(&want.CachedTokenPriceMicrocredits) != 0 ||
		got.CacheWriteTokenPriceMicrocredits.Cmp(&want.CacheWriteTokenPriceMicrocredits) != 0 ||
		got.UnitPriceMicrocredits.Cmp(&want.UnitPriceMicrocredits) != 0 {
		t.Fatalf("reserve snapshot price fields lost: %+v", got)
	}
}

// quoterFake implements the api.Quoter for a task consumer. The real formulas
// are proven by capability/billing's contract test over the wired Module; this
// api-only file proves the consumer can phrase fixed/per_second/currency
// requests and carry the returned snapshot into ReserveRequest without
// importing the implementation.
type quoterFake struct {
	billingapi.Quoter
	quote billingapi.Quote
	err   error
	req   *billingapi.QuoteRequest
}

func (f *quoterFake) Quote(_ context.Context, req billingapi.QuoteRequest) (billingapi.Quote, error) {
	f.req = &req
	if f.err != nil {
		return billingapi.Quote{}, f.err
	}
	return f.quote, nil
}

// taskQuoteInput is what the task side knows before asking billing: the
// capability, the trusted billing mode, the requested quantity or duration and
// the resolved price snapshot. It never carries a computed amount.
type taskQuoteInput struct {
	Capability               string
	BillingMode              string
	ImageCount               int
	Quantity                 int64
	DurationMillis           int64
	UnitPriceMicrocredits    int64
	MultiplierBPS            int64
	PriceCurrency            string
	CurrencyRateMicrocredits int64
}

func (in taskQuoteInput) request() billingapi.QuoteRequest {
	return billingapi.QuoteRequest{
		Capability:               in.Capability,
		BillingMode:              in.BillingMode,
		ImageCount:               in.ImageCount,
		Quantity:                 in.Quantity,
		DurationMillis:           in.DurationMillis,
		UnitPriceMicrocredits:    credits(in.UnitPriceMicrocredits),
		MultiplierBPS:            in.MultiplierBPS,
		PriceCurrency:            in.PriceCurrency,
		CurrencyRateMicrocredits: credits(in.CurrencyRateMicrocredits),
	}
}

// quoteTask asks the single billing quoter for the frozen price. A quoter
// error stops the consumer: it has no amount to reserve and must not compute
// one itself.
func quoteTask(ctx context.Context, quoter billingapi.Quoter, in taskQuoteInput) (billingapi.Quote, error) {
	return quoter.Quote(ctx, in.request())
}

// reserveRequestFromQuote projects a trusted Quote onto the reserve snapshot.
// The canonical Quote.BillingMode ("fixed"/"per_second") is assigned directly:
// there is no translation and no self-computed amount.
func reserveRequestFromQuote(userID, idempotencyKey string, quote billingapi.Quote) billingapi.ReserveRequest {
	return billingapi.ReserveRequest{
		UserID:                   userID,
		Capability:               quote.Capability,
		IdempotencyKey:           idempotencyKey,
		Microcredits:             quote.Microcredits,
		BillingMode:              quote.BillingMode,
		MultiplierBPS:            quote.MultiplierBPS,
		PriceCurrency:            quote.PriceCurrency,
		CurrencyRateMicrocredits: quote.CurrencyRateMicrocredits,
		UnitPriceMicrocredits:    quote.UnitPriceMicrocredits,
	}
}

// TestFakeConsumer_TaskQuoteImageFixedPerSecond proves the S2 task consumer can
// ask the Quoter for an image fixed or per_second quote, hand the currency
// snapshot through, and project the trusted Quote straight onto ReserveRequest.
// The fake returns canned snapshots: the formula itself is covered by the
// billing contract test (quote_image_fixed_* / quote_per_second_*), while this
// test pins that the api surface is sufficient for the consumer.
func TestFakeConsumer_TaskQuoteImageFixedPerSecond(t *testing.T) {
	ctx := context.Background()

	t.Run("image fixed carries count, unit price and currency into Reserve", func(t *testing.T) {
		in := taskQuoteInput{
			Capability: "image", BillingMode: "fixed", ImageCount: 3,
			UnitPriceMicrocredits: 250_000, MultiplierBPS: 9000,
			PriceCurrency: "CNY", CurrencyRateMicrocredits: 140_000,
		}
		quoter := &quoterFake{quote: billingapi.Quote{
			Capability: "image", BillingMode: "fixed", Quantity: 3,
			UnitPriceMicrocredits: credits(250_000), Microcredits: credits(675_000),
			MultiplierBPS: 9000, PriceCurrency: "CNY", CurrencyRateMicrocredits: credits(140_000),
		}}
		quote, err := quoteTask(ctx, quoter, in)
		if err != nil {
			t.Fatalf("quoteTask: %v", err)
		}
		if quoter.req == nil {
			t.Fatal("Quote was not called")
		}
		got := *quoter.req
		if got.Capability != "image" || got.BillingMode != "fixed" || got.ImageCount != 3 ||
			got.UnitPriceMicrocredits.Int64() != 250_000 || got.MultiplierBPS != 9000 ||
			got.PriceCurrency != "CNY" || got.CurrencyRateMicrocredits.Int64() != 140_000 {
			t.Fatalf("captured QuoteRequest = %+v, want the image fixed snapshot inputs", got)
		}
		if got.Quantity != 0 || got.DurationMillis != 0 {
			t.Fatalf("fixed consumer set per_second inputs: %+v", got)
		}
		if quote.BillingMode != "fixed" || quote.Quantity != 3 ||
			quote.UnitPriceMicrocredits.Int64() != 250_000 || quote.Microcredits.Int64() != 675_000 ||
			quote.PriceCurrency != "CNY" || quote.CurrencyRateMicrocredits.Int64() != 140_000 {
			t.Fatalf("quote snapshot = %+v", quote)
		}
		orders := &orderManagerFake{}
		if _, err := orders.Reserve(ctx, reserveRequestFromQuote("u1", "task-image-fixed", quote)); err != nil {
			t.Fatalf("Reserve: %v", err)
		}
		if orders.reserveReq == nil {
			t.Fatal("Reserve was not called")
		}
		reserve := *orders.reserveReq
		if reserve.Capability != "image" || reserve.BillingMode != "fixed" ||
			reserve.Microcredits.Int64() != 675_000 || reserve.MultiplierBPS != 9000 ||
			reserve.UnitPriceMicrocredits.Int64() != 250_000 || reserve.PriceCurrency != "CNY" ||
			reserve.CurrencyRateMicrocredits.Int64() != 140_000 {
			t.Fatalf("reserve projection = %+v, want the quote snapshot unchanged", reserve)
		}
	})

	t.Run("per_second video by duration and audio by quantity", func(t *testing.T) {
		cases := []struct {
			name string
			in   taskQuoteInput
			want billingapi.Quote
		}{
			{
				name: "video duration millis",
				in: taskQuoteInput{
					Capability: "video", BillingMode: "per_second", DurationMillis: 2500,
					UnitPriceMicrocredits: 1000, MultiplierBPS: 9500,
					PriceCurrency: "USD", CurrencyRateMicrocredits: 700_000,
				},
				want: billingapi.Quote{
					Capability: "video", BillingMode: "per_second", Quantity: 3,
					UnitPriceMicrocredits: credits(1000), Microcredits: credits(2850), MultiplierBPS: 9500,
					PriceCurrency: "USD", CurrencyRateMicrocredits: credits(700_000),
				},
			},
			{
				name: "audio quantity seconds",
				in: taskQuoteInput{
					Capability: "audio", BillingMode: "per_second", Quantity: 4,
					UnitPriceMicrocredits: 500, MultiplierBPS: 10_000,
					PriceCurrency: "CNY", CurrencyRateMicrocredits: 140_000,
				},
				want: billingapi.Quote{
					Capability: "audio", BillingMode: "per_second", Quantity: 4,
					UnitPriceMicrocredits: credits(500), Microcredits: credits(2000), MultiplierBPS: 10_000,
					PriceCurrency: "CNY", CurrencyRateMicrocredits: credits(140_000),
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				quoter := &quoterFake{quote: tc.want}
				quote, err := quoteTask(ctx, quoter, tc.in)
				if err != nil {
					t.Fatalf("quoteTask: %v", err)
				}
				if quoter.req == nil {
					t.Fatal("Quote was not called")
				}
				got := *quoter.req
				if got.Capability != tc.in.Capability || got.BillingMode != "per_second" ||
					got.Quantity != tc.in.Quantity || got.DurationMillis != tc.in.DurationMillis ||
					got.UnitPriceMicrocredits.Int64() != tc.in.UnitPriceMicrocredits ||
					got.MultiplierBPS != tc.in.MultiplierBPS ||
					got.PriceCurrency != tc.in.PriceCurrency ||
					got.CurrencyRateMicrocredits.Int64() != tc.in.CurrencyRateMicrocredits {
					t.Fatalf("captured QuoteRequest = %+v, want %+v", got, tc.in)
				}
				if quote.BillingMode != "per_second" || quote.Quantity != tc.want.Quantity ||
					quote.PriceCurrency != tc.want.PriceCurrency ||
					quote.CurrencyRateMicrocredits.Cmp(&tc.want.CurrencyRateMicrocredits) != 0 ||
					quote.UnitPriceMicrocredits.Cmp(&tc.want.UnitPriceMicrocredits) != 0 ||
					quote.Microcredits.Cmp(&tc.want.Microcredits) != 0 {
					t.Fatalf("quote snapshot = %+v, want %+v", quote, tc.want)
				}
				reserve := reserveRequestFromQuote("u1", "task-"+tc.name, quote)
				if reserve.BillingMode != "per_second" || reserve.Microcredits.Cmp(&tc.want.Microcredits) != 0 ||
					reserve.UnitPriceMicrocredits.Cmp(&tc.want.UnitPriceMicrocredits) != 0 ||
					reserve.PriceCurrency != tc.want.PriceCurrency ||
					reserve.CurrencyRateMicrocredits.Cmp(&tc.want.CurrencyRateMicrocredits) != 0 {
					t.Fatalf("reserve projection = %+v, want the per_second quote snapshot", reserve)
				}
			})
		}
	})

	t.Run("a capability the quoter refuses stops before any reserve", func(t *testing.T) {
		for _, capability := range []string{"audio", "embedding"} {
			quoter := &quoterFake{err: billingapi.ErrInvalidRequest}
			// audio without BillingMode and the unknown embedding capability are
			// both refused by the real quoter; the consumer passes the capability
			// through and stops on the error instead of pricing it locally.
			if _, err := quoteTask(ctx, quoter, taskQuoteInput{Capability: capability}); !errors.Is(err, billingapi.ErrInvalidRequest) {
				t.Fatalf("capability %q: err = %v, want ErrInvalidRequest", capability, err)
			}
			if quoter.req == nil || quoter.req.Capability != capability {
				t.Fatalf("capability %q was not passed to the quoter: %+v", capability, quoter.req)
			}
			if quoter.req.BillingMode != "" || quoter.req.ImageCount != 0 || quoter.req.Quantity != 0 {
				t.Fatalf("consumer invented pricing inputs for %q: %+v", capability, *quoter.req)
			}
		}
	})
}

// chargeRecoveredTask is the consumer side of refunded-media recovery: only an
// explicit administrator charge calls Restore. A missing actor is refused before
// the call (the capability enforces it too).
func chargeRecoveredTask(ctx context.Context, orders billingapi.OrderManager, actorUserID string, req billingapi.SettleRequest) (billingapi.Order, error) {
	if actorUserID == "" {
		return billingapi.Order{}, errRetryDenied
	}
	return orders.Restore(ctx, actorUserID, req)
}

func TestFakeConsumer_RestoreRefundedOrder(t *testing.T) {
	ctx := context.Background()
	orders := &orderManagerFake{order: billingapi.Order{
		ID: "ord-1", Status: "refunded", ReservedMicrocredits: credits(1000), RefundedMicrocredits: credits(1000),
	}}
	req := billingapi.SettleRequest{OrderID: "ord-1", InputTokens: 800, OutputTokens: 300}

	if _, err := chargeRecoveredTask(ctx, orders, "", req); !errors.Is(err, errRetryDenied) {
		t.Fatalf("empty actor err = %v, want consumer denial", err)
	}
	if orders.restoreActor != "" {
		t.Fatalf("Restore was called with an empty actor")
	}
	restored := billingapi.Order{
		ID: "ord-1", Status: "settled", ReservedMicrocredits: credits(1000),
		ActualMicrocredits: credits(60), RefundedMicrocredits: credits(940), UsageAvailable: true,
	}
	orders.order = restored
	got, err := chargeRecoveredTask(ctx, orders, "admin-1", req)
	if err != nil {
		t.Fatalf("chargeRecoveredTask: %v", err)
	}
	if orders.restoreActor != "admin-1" || orders.restoreReq == nil || *orders.restoreReq != req {
		t.Fatalf("Restore capture = actor %q req %+v, want admin-1 and %+v", orders.restoreActor, orders.restoreReq, req)
	}
	if got.Status != "settled" || got.ActualMicrocredits.Int64() != 60 || got.RefundedMicrocredits.Int64() != 940 {
		t.Fatalf("restored order = %+v, want settled/60/940", got)
	}
}

// retryCapDecision is the S2-side ApplyRetryCap read rule expressed only over
// the billing Order snapshot: missing record, missing cap or an unbounded
// request denies; an explicit charge limit bounds the retry charge.
func retryCapDecision(ctx context.Context, orders billingapi.OrderManager, orderID string, requestedMicrocredits int64) error {
	if requestedMicrocredits <= 0 {
		return errRetryDenied
	}
	order, err := orders.Order(ctx, orderID)
	if err != nil {
		if errors.Is(err, billingapi.ErrNotFound) {
			return errRetryDenied
		}
		return err
	}
	if !order.ChargeLimitSet {
		return errRetryDenied
	}
	if requestedMicrocredits > order.ChargeLimitMicrocredits.Int64() {
		return errRetryDenied
	}
	if order.Status == "refunded" {
		return errRetryDenied
	}
	return nil
}

func TestFakeConsumer_ApplyRetryCapFromOrderSnapshot(t *testing.T) {
	ctx := context.Background()
	t.Run("missing record denies", func(t *testing.T) {
		orders := &orderManagerFake{readErr: billingapi.ErrNotFound}
		if err := retryCapDecision(ctx, orders, "missing", 100); !errors.Is(err, errRetryDenied) {
			t.Fatalf("err = %v, want denial (fail closed)", err)
		}
	})
	t.Run("missing charge limit denies", func(t *testing.T) {
		orders := &orderManagerFake{order: billingapi.Order{
			ID: "ord-1", Status: "reserved", ChargeLimitSet: false, ReservedMicrocredits: credits(1000),
		}}
		if err := retryCapDecision(ctx, orders, "ord-1", 100); !errors.Is(err, errRetryDenied) {
			t.Fatalf("err = %v, want denial for an order without a charge limit", err)
		}
	})
	t.Run("refunded order denies", func(t *testing.T) {
		orders := &orderManagerFake{order: billingapi.Order{
			ID: "ord-1", Status: "refunded", ChargeLimitSet: true,
			ChargeLimitMicrocredits: credits(500), ReservedMicrocredits: credits(1000),
		}}
		if err := retryCapDecision(ctx, orders, "ord-1", 100); !errors.Is(err, errRetryDenied) {
			t.Fatalf("err = %v, want denial for a refunded order", err)
		}
	})
	t.Run("above the charge limit denies", func(t *testing.T) {
		orders := &orderManagerFake{order: billingapi.Order{
			ID: "ord-1", Status: "reserved", ChargeLimitSet: true,
			ChargeLimitMicrocredits: credits(500), ReservedMicrocredits: credits(1000),
		}}
		if err := retryCapDecision(ctx, orders, "ord-1", 501); !errors.Is(err, errRetryDenied) {
			t.Fatalf("err = %v, want denial above the cap", err)
		}
	})
	t.Run("bounded request allowed", func(t *testing.T) {
		orders := &orderManagerFake{order: billingapi.Order{
			ID: "ord-1", Status: "reserved", ChargeLimitSet: true,
			ChargeLimitMicrocredits: credits(500), ReservedMicrocredits: credits(1000),
		}}
		if err := retryCapDecision(ctx, orders, "ord-1", 500); err != nil {
			t.Fatalf("err = %v, want allowed at the charge limit", err)
		}
	})
}

// fakeTx is a minimal in-memory transaction handle for the api-only consumer:
// it records statements so the test can show that task/binding/idempotency and
// audit writes go through the same transaction the Reserve callback receives.
type fakeTx struct {
	writes     []string
	failSubstr string
}

func (f *fakeTx) Exec(_ context.Context, statement string, _ ...any) (int64, error) {
	if f.failSubstr != "" && strings.Contains(statement, f.failSubstr) {
		return 0, errors.New("injected transaction failure")
	}
	f.writes = append(f.writes, statement)
	return 1, nil
}

func (f *fakeTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, errors.New("fakeTx query is not used by this consumer")
}

// reserveOrderManagerFake mimics the ReserveRequest.Then contract: on create it
// runs Then on the transaction and commits only when Then succeeds; on replay
// it returns the stored order without running Then; an up-front refusal never
// runs Then.
type reserveOrderManagerFake struct {
	billingapi.OrderManager
	tx         *fakeTx
	created    bool
	committed  bool
	thenCalls  int
	reserveErr error
}

func (f *reserveOrderManagerFake) Reserve(_ context.Context, req billingapi.ReserveRequest) (billingapi.Order, error) {
	if f.reserveErr != nil {
		return billingapi.Order{}, f.reserveErr
	}
	if f.created {
		return billingapi.Order{ID: "ord-1", Status: "reserved", IdempotencyKey: req.IdempotencyKey}, nil
	}
	if req.Then != nil {
		f.thenCalls++
		if err := req.Then(f.tx); err != nil {
			return billingapi.Order{}, err
		}
	}
	f.created = true
	f.committed = true
	return billingapi.Order{
		ID: "ord-1", UserID: req.UserID, Capability: req.Capability,
		Status: "reserved", ReservedMicrocredits: req.Microcredits,
		IdempotencyKey: req.IdempotencyKey,
	}, nil
}

// taskIntake is a fake S2 consumer: it reserves the hold and, only inside the
// Reserve callback, writes the task rows through the provided tx.Tx. The local
// `wrote` flag distinguishes a fresh create from an idempotent replay.
type taskIntake struct {
	orders billingapi.OrderManager
	byKey  map[string]string
}

func (t *taskIntake) submit(ctx context.Context, req billingapi.ReserveRequest, taskID string) (string, bool, error) {
	wrote := false
	req.Then = func(tn tx.Tx) error {
		if _, err := tn.Exec(ctx, "INSERT INTO tasks (id, idem_key) VALUES (?, ?)", taskID, req.IdempotencyKey); err != nil {
			return err
		}
		if _, err := tn.Exec(ctx, "INSERT INTO task_bindings (task_id) VALUES (?)", taskID); err != nil {
			return err
		}
		if _, err := tn.Exec(ctx, "INSERT INTO task_idempotency (key, task_id) VALUES (?, ?)", req.IdempotencyKey, taskID); err != nil {
			return err
		}
		wrote = true
		return nil
	}
	if _, err := t.orders.Reserve(ctx, req); err != nil {
		return "", false, err
	}
	if wrote {
		t.byKey[req.IdempotencyKey] = taskID
		return taskID, true, nil
	}
	existing, ok := t.byKey[req.IdempotencyKey]
	if !ok {
		return "", false, errors.New("consumer: replay has no stored task to reload")
	}
	return existing, false, nil
}

func TestFakeConsumer_ReserveJoinsCallerTransaction(t *testing.T) {
	ctx := context.Background()
	req := billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: "task-1-reserve", Microcredits: credits(100),
	}
	t.Run("task writes share the reserve transaction", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{}}
		intake := &taskIntake{orders: orders, byKey: map[string]string{}}
		taskID, wrote, err := intake.submit(ctx, req, "task-1")
		if err != nil {
			t.Fatalf("submit: %v", err)
		}
		if taskID != "task-1" || !wrote {
			t.Fatalf("submit = task %q wrote=%v, want task-1 and a fresh write", taskID, wrote)
		}
		if orders.thenCalls != 1 || !orders.committed {
			t.Fatalf("Then calls=%d committed=%v, want 1 and true", orders.thenCalls, orders.committed)
		}
		if len(orders.tx.writes) != 3 {
			t.Fatalf("task writes in the reserve tx = %d, want 3 (task, binding, idempotency)", len(orders.tx.writes))
		}
		for _, statement := range orders.tx.writes {
			if !strings.HasPrefix(statement, "INSERT INTO task") {
				t.Fatalf("unexpected statement inside the reserve tx: %q", statement)
			}
		}
	})
	t.Run("replay returns the original task without rerunning Then", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{}}
		intake := &taskIntake{orders: orders, byKey: map[string]string{}}
		if _, _, err := intake.submit(ctx, req, "task-1"); err != nil {
			t.Fatalf("first submit: %v", err)
		}
		writesAfterFirst := len(orders.tx.writes)
		taskID, wrote, err := intake.submit(ctx, req, "task-2")
		if err != nil {
			t.Fatalf("replay submit: %v", err)
		}
		if taskID != "task-1" || wrote {
			t.Fatalf("replay submit = task %q wrote=%v, want original task-1 from a reload, not a new write", taskID, wrote)
		}
		if orders.thenCalls != 1 || len(orders.tx.writes) != writesAfterFirst {
			t.Fatalf("replay reran Then: calls=%d writes=%d, want 1 and %d", orders.thenCalls, len(orders.tx.writes), writesAfterFirst)
		}
	})
	t.Run("callback failure aborts the reserve", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{failSubstr: "task_bindings"}}
		intake := &taskIntake{orders: orders, byKey: map[string]string{}}
		if _, _, err := intake.submit(ctx, req, "task-3"); err == nil {
			t.Fatal("submit succeeded although a task write failed inside Then")
		}
		if orders.committed {
			t.Fatal("reserve committed although Then returned an error")
		}
		if _, ok := intake.byKey[req.IdempotencyKey]; ok {
			t.Fatal("consumer recorded a task after the reserve transaction failed")
		}
	})
	t.Run("up-front reserve refusal never runs Then", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{}, reserveErr: billingapi.ErrInsufficientCredits}
		intake := &taskIntake{orders: orders, byKey: map[string]string{}}
		if _, _, err := intake.submit(ctx, req, "task-4"); !errors.Is(err, billingapi.ErrInsufficientCredits) {
			t.Fatalf("submit err = %v, want ErrInsufficientCredits", err)
		}
		if orders.thenCalls != 0 {
			t.Fatalf("Then ran %d time(s) after an up-front refusal, want 0", orders.thenCalls)
		}
	})
}

// fakeAuditRecorder records AppendTx calls and the transaction handle they used.
type fakeAuditRecorder struct {
	auditapi.Recorder
	entries []auditapi.Entry
	tx      tx.Tx
	fail    bool
}

func (f *fakeAuditRecorder) AppendTx(_ context.Context, txn tx.Tx, entry auditapi.Entry) error {
	if f.fail {
		return errors.New("injected audit failure")
	}
	f.tx = txn
	f.entries = append(f.entries, entry)
	return nil
}

// submitTaskWithAudit writes the task row and its audit entry through the same
// Reserve transaction handle; an audit failure makes the reserve fail.
func submitTaskWithAudit(ctx context.Context, orders billingapi.OrderManager, audit auditapi.Recorder, req billingapi.ReserveRequest, actor, taskID string) (billingapi.Order, bool, error) {
	wrote := false
	req.Then = func(tn tx.Tx) error {
		if _, err := tn.Exec(ctx, "INSERT INTO tasks (id) VALUES (?)", taskID); err != nil {
			return err
		}
		if err := audit.AppendTx(ctx, tn, auditapi.Entry{
			ActorUserID: actor, Action: "task.create", TargetType: "task", TargetID: taskID,
			Summary: "task created",
		}); err != nil {
			return err
		}
		wrote = true
		return nil
	}
	order, err := orders.Reserve(ctx, req)
	if err != nil {
		return billingapi.Order{}, false, err
	}
	return order, wrote, nil
}

func TestFakeConsumer_AuditJoinsBusinessTx(t *testing.T) {
	ctx := context.Background()
	req := billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: "task-audit-reserve", Microcredits: credits(100),
	}
	t.Run("audit and task share one transaction handle", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{}}
		audit := &fakeAuditRecorder{}
		if _, wrote, err := submitTaskWithAudit(ctx, orders, audit, req, "admin-1", "task-1"); err != nil || !wrote {
			t.Fatalf("submit = wrote %v err %v, want a committed write", wrote, err)
		}
		if len(audit.entries) != 1 || audit.entries[0].Action != "task.create" || audit.entries[0].ActorUserID != "admin-1" {
			t.Fatalf("audit entries = %+v, want one task.create by admin-1", audit.entries)
		}
		if audit.tx != orders.tx {
			t.Fatal("audit.AppendTx did not receive the Reserve transaction handle")
		}
		if len(orders.tx.writes) != 1 || !strings.Contains(orders.tx.writes[0], "INSERT INTO tasks") {
			t.Fatalf("transaction writes = %v, want just the task insert", orders.tx.writes)
		}
	})
	t.Run("audit failure rolls the reserve back", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{}}
		audit := &fakeAuditRecorder{fail: true}
		if _, wrote, err := submitTaskWithAudit(ctx, orders, audit, req, "admin-1", "task-2"); err == nil || wrote {
			t.Fatalf("submit = wrote %v err %v, want an error and no write", wrote, err)
		}
		if orders.committed {
			t.Fatal("reserve committed although AppendTx failed")
		}
		if len(audit.entries) != 0 {
			t.Fatalf("audit entries = %d, want 0", len(audit.entries))
		}
	})
}

// errResourceUnavailable is the consumer-side outcome for a missing, foreign or
// wrong-kind resource: the reference is not usable and must be refused before
// any route/quote work.
var errResourceUnavailable = errors.New("consumer: resource is unavailable for this reference")

// assetsManagerFake implements the ResourceManager methods the task/workbench
// consumers need. The map key includes the owner so a foreign resource behaves
// exactly like the capability (ErrNotFound, never a readable row).
type assetsManagerFake struct {
	assetsapi.ResourceManager
	byID     map[string]assetsapi.Resource
	byKey    map[string]assetsapi.Resource
	putCalls int
	created  int
	putReqs  []assetsapi.UploadRequest
	failPut  error
}

func (f *assetsManagerFake) Resource(_ context.Context, userID, resourceID string) (assetsapi.Resource, error) {
	resource, ok := f.byID[resourceID]
	if !ok || resource.UserID != userID {
		return assetsapi.Resource{}, assetsapi.ErrNotFound
	}
	return resource, nil
}

func (f *assetsManagerFake) PutBytes(_ context.Context, req assetsapi.UploadRequest, data []byte) (assetsapi.Resource, error) {
	f.putCalls++
	f.putReqs = append(f.putReqs, req)
	if f.failPut != nil {
		return assetsapi.Resource{}, f.failPut
	}
	if f.byKey == nil {
		f.byKey = map[string]assetsapi.Resource{}
	}
	if f.byID == nil {
		f.byID = map[string]assetsapi.Resource{}
	}
	key := req.UserID + "\x00" + req.UploadKey
	if existing, ok := f.byKey[key]; ok {
		return existing, nil
	}
	kind := req.Kind
	if kind == "" {
		kind = "file"
	}
	resource := assetsapi.Resource{
		ID: "res-" + fmt.Sprint(f.created+1), UserID: req.UserID, Kind: kind,
		StoredBytes: int64(len(data)), UploadKey: req.UploadKey, IngestMode: "store",
	}
	f.created++
	f.byKey[key] = resource
	f.byID[resource.ID] = resource
	return resource, nil
}

// checkReference is the task/workbench reference gate expressed with only the
// assets api: owner read, then the consumer compares Kind itself.
func checkReference(ctx context.Context, resources assetsapi.ResourceManager, userID, resourceID, wantKind string) error {
	resource, err := resources.Resource(ctx, userID, resourceID)
	if err != nil {
		if errors.Is(err, assetsapi.ErrNotFound) {
			return errResourceUnavailable
		}
		return err
	}
	if resource.UserID != userID || resource.Kind != wantKind {
		return errResourceUnavailable
	}
	return nil
}

func TestFakeConsumer_OwnerReadsResource(t *testing.T) {
	ctx := context.Background()
	resources := &assetsManagerFake{byID: map[string]assetsapi.Resource{
		"res-image": {ID: "res-image", UserID: "u1", Kind: "image", StoredBytes: 120},
		"res-video": {ID: "res-video", UserID: "u2", Kind: "video", StoredBytes: 900},
	}}
	if err := checkReference(ctx, resources, "u1", "res-image", "image"); err != nil {
		t.Fatalf("own ready resource of the expected kind: %v", err)
	}
	if err := checkReference(ctx, resources, "u1", "res-video", "video"); !errors.Is(err, errResourceUnavailable) {
		t.Fatalf("foreign resource err = %v, want unavailable (ErrNotFound mapped)", err)
	}
	if err := checkReference(ctx, resources, "u2", "res-video", "image"); !errors.Is(err, errResourceUnavailable) {
		t.Fatalf("wrong-kind resource err = %v, want unavailable", err)
	}
	if err := checkReference(ctx, resources, "u1", "missing", "image"); !errors.Is(err, errResourceUnavailable) {
		t.Fatalf("missing resource err = %v, want unavailable", err)
	}
	if _, err := resources.Resource(ctx, "u1", "res-video"); !errors.Is(err, assetsapi.ErrNotFound) {
		t.Fatalf("foreign read err = %v, want ErrNotFound", err)
	}
	if _, err := resources.Resource(ctx, "u1", "res-image"); err != nil {
		t.Fatalf("owner read: %v", err)
	}
}

// registerTaskResult is the worker-side result registration: the S2 worker
// calls PutBytes with its stable upload key (task/result index) and never sees
// an object store or an object key.
func registerTaskResult(ctx context.Context, resources assetsapi.ResourceManager, userID, taskID string, index int, kind string, data []byte) (assetsapi.Resource, error) {
	return resources.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: userID, UploadKey: fmt.Sprintf("result:%s:%d", taskID, index),
		TotalSize: int64(len(data)), Kind: kind,
	}, data)
}

func TestFakeConsumer_TaskRegistersResultThroughAssets(t *testing.T) {
	ctx := context.Background()
	data := []byte("\x89PNG\r\n\x1a\nfake-image-bytes")
	resources := &assetsManagerFake{}
	first, err := registerTaskResult(ctx, resources, "u1", "task-1", 0, "image", data)
	if err != nil {
		t.Fatalf("register result: %v", err)
	}
	if first.ID == "" || first.UserID != "u1" || first.Kind != "image" || first.StoredBytes != int64(len(data)) {
		t.Fatalf("registered resource = %+v, want owner u1, kind image, stored %d", first, len(data))
	}
	if len(resources.putReqs) != 1 || resources.putReqs[0].UploadKey != "result:task-1:0" || resources.putReqs[0].ObjectKey != "" {
		t.Fatalf("PutBytes requests = %+v, want derived upload key and no client object key", resources.putReqs)
	}
	if resources.created != 1 {
		t.Fatalf("created objects after first PutBytes = %d, want 1", resources.created)
	}
	// A retry of the same task result is idempotent: same resource, no second row.
	again, err := registerTaskResult(ctx, resources, "u1", "task-1", 0, "image", data)
	if err != nil || again.ID != first.ID {
		t.Fatalf("retry PutBytes = (%+v, err=%v), want the same resource %q", again, err, first.ID)
	}
	if resources.created != 1 {
		t.Fatalf("created objects after retry = %d, want still 1 (idempotent upload key)", resources.created)
	}
	// The result is readable only by its owner, with the kind the worker declared.
	if got, err := resources.Resource(ctx, "u1", first.ID); err != nil || got.Kind != "image" {
		t.Fatalf("owner read after PutBytes = (%+v, err=%v), want kind image", got, err)
	}
	if _, err := resources.Resource(ctx, "u2", first.ID); !errors.Is(err, assetsapi.ErrNotFound) {
		t.Fatalf("foreign read after PutBytes err = %v, want ErrNotFound", err)
	}
	// Quota refusal is an error and leaves no resource behind.
	denied := &assetsManagerFake{failPut: storagequotaapi.ErrQuotaExceeded}
	if _, err := registerTaskResult(ctx, denied, "u1", "task-2", 0, "video", data); !errors.Is(err, storagequotaapi.ErrQuotaExceeded) {
		t.Fatalf("over-quota PutBytes err = %v, want ErrQuotaExceeded", err)
	}
	if denied.created != 0 {
		t.Fatalf("over-quota PutBytes created %d resources, want 0", denied.created)
	}
}

// settingsReaderFake exposes only the read side of the policysettings Store.
type settingsReaderFake struct {
	policysettingsapi.Store
	values map[string]json.RawMessage
}

func (f *settingsReaderFake) Get(_ context.Context, key string) (policysettingsapi.Setting, bool, error) {
	raw, ok := f.values[key]
	if !ok {
		return policysettingsapi.Setting{}, false, nil
	}
	return policysettingsapi.Setting{Key: key, Value: raw, Revision: 1}, true, nil
}

// workbenchFeature is the workbench feature gate read over the api Store:
// missing or malformed values fail closed (error, never a truthy guess).
func workbenchFeature(ctx context.Context, settings policysettingsapi.Store, key string) (bool, error) {
	setting, ok, err := settings.Get(ctx, key)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, fmt.Errorf("%w: %s", policysettingsapi.ErrMissingKey, key)
	}
	var enabled bool
	if err := json.Unmarshal(setting.Value, &enabled); err != nil {
		return false, fmt.Errorf("%w: %s is not a boolean", policysettingsapi.ErrInvalidValue, key)
	}
	return enabled, nil
}

func TestFakeConsumer_WorkbenchSwitchAccepted(t *testing.T) {
	ctx := context.Background()
	key := policysettingsapi.KeyWorkbenchImageEnabled
	cases := []struct {
		name    string
		value   json.RawMessage
		want    bool
		wantErr error
	}{
		{"seed default false", json.RawMessage(`false`), false, nil},
		{"enabled true", json.RawMessage(`true`), true, nil},
		{"missing fails closed", nil, false, policysettingsapi.ErrMissingKey},
		{"malformed fails closed", json.RawMessage(`"yes"`), false, policysettingsapi.ErrInvalidValue},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values := map[string]json.RawMessage{}
			if tc.value != nil {
				values[key] = tc.value
			}
			settings := &settingsReaderFake{values: values}
			got, err := workbenchFeature(ctx, settings, key)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				if got {
					t.Fatalf("gate returned %v alongside an error, want false", got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("gate = (%v, err=%v), want (%v, nil)", got, err, tc.want)
			}
		})
	}
	// The video switch is a distinct key with the same fail-closed contract.
	video := &settingsReaderFake{values: map[string]json.RawMessage{policysettingsapi.KeyWorkbenchVideoEnabled: json.RawMessage(`true`)}}
	if got, err := workbenchFeature(ctx, video, policysettingsapi.KeyWorkbenchVideoEnabled); err != nil || !got {
		t.Fatalf("video switch = (%v, err=%v), want (true, nil)", got, err)
	}
	if got, err := workbenchFeature(ctx, video, policysettingsapi.KeyWorkbenchImageEnabled); err == nil || got {
		t.Fatalf("unset image switch = (%v, err=%v), want fail-closed error", got, err)
	}
}

// controlAuthorityFake models the control-grant half of TargetAuthorizer: it
// stores issued grants, honours revocations and validates the full binding
// (owner, target kind/id, epoch, capabilities, expiry) on every verification.
type controlAuthorityFake struct {
	identityapi.TargetAuthorizer
	now     time.Time
	next    int
	grants  map[string]identityapi.Grant
	revoked map[string]bool
}

func newControlAuthorityFake(now time.Time) *controlAuthorityFake {
	return &controlAuthorityFake{
		now: now, grants: map[string]identityapi.Grant{}, revoked: map[string]bool{},
	}
}

func controlCapabilityAllowed(c identityapi.Capability) bool {
	return c == identityapi.Capability("read") || c == identityapi.Capability("write")
}

func (f *controlAuthorityFake) IssueControlGrant(_ context.Context, principal identityapi.Principal, request identityapi.AccessRequest) (identityapi.Grant, error) {
	if request.OwnerUserID == "" || request.OwnerUserID != principal.UserID {
		return identityapi.Grant{}, identityapi.ErrDenied
	}
	if request.TargetID == "" || request.Epoch <= 0 || request.Kind == "" {
		return identityapi.Grant{}, identityapi.ErrDenied
	}
	caps := request.Capabilities
	if len(caps) == 0 {
		caps = []identityapi.Capability{request.Capability}
	}
	for _, c := range caps {
		if !controlCapabilityAllowed(c) {
			return identityapi.Grant{}, identityapi.ErrDenied
		}
	}
	f.next++
	grant := identityapi.Grant{
		Token: fmt.Sprintf("control-token-%d", f.next), ID: fmt.Sprintf("grant-%d", f.next),
		Subject: principal.UserID, OwnerUserID: request.OwnerUserID,
		TargetKind: request.Kind, TargetID: request.TargetID, Epoch: request.Epoch,
		Capabilities: append([]identityapi.Capability(nil), caps...),
		IssuedAt:     f.now, ExpiresAt: f.now.Add(24 * time.Hour),
	}
	f.grants[grant.Token] = grant
	return grant, nil
}

func controlCapabilitiesCarry(have, need []identityapi.Capability) bool {
	for _, n := range need {
		found := false
		for _, h := range have {
			if h == n {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (f *controlAuthorityFake) VerifyControlGrant(_ context.Context, raw string, expected identityapi.AccessRequest) (identityapi.Claims, error) {
	grant, ok := f.grants[raw]
	if !ok || f.revoked[grant.ID] || !f.now.Before(grant.ExpiresAt) {
		return identityapi.Claims{}, identityapi.ErrDenied
	}
	if grant.Subject != expected.OwnerUserID || grant.OwnerUserID != expected.OwnerUserID {
		return identityapi.Claims{}, identityapi.ErrDenied
	}
	if grant.TargetKind != expected.Kind || grant.TargetID != expected.TargetID || grant.Epoch != expected.Epoch {
		return identityapi.Claims{}, identityapi.ErrDenied
	}
	if expected.Capability != "" && !controlCapabilitiesCarry(grant.Capabilities, []identityapi.Capability{expected.Capability}) {
		return identityapi.Claims{}, identityapi.ErrDenied
	}
	if !controlCapabilitiesCarry(grant.Capabilities, expected.Capabilities) {
		return identityapi.Claims{}, identityapi.ErrDenied
	}
	return identityapi.Claims{
		Kind: "control_grant", UserID: grant.Subject, GrantID: grant.ID,
		OwnerUserID: grant.OwnerUserID, TargetKind: grant.TargetKind, TargetID: grant.TargetID,
		Epoch: grant.Epoch, Capabilities: append([]identityapi.Capability(nil), grant.Capabilities...),
		IssuedAt: grant.IssuedAt, ExpiresAt: grant.ExpiresAt,
	}, nil
}

func (f *controlAuthorityFake) RevokeControlGrant(_ context.Context, actor identityapi.Principal, expected identityapi.AccessRequest, raw string) error {
	grant, ok := f.grants[raw]
	if !ok {
		return identityapi.ErrDenied
	}
	allowed := actor.UserID == grant.Subject || actor.UserID == grant.OwnerUserID || actor.Role == "admin"
	if !allowed {
		return identityapi.ErrDenied
	}
	if !f.now.Before(grant.ExpiresAt) {
		return nil
	}
	f.revoked[grant.ID] = true
	return nil
}

// taskBinding is the S2 task_control_bindings shape a consumer fills from the
// granted binding. It is deliberately not an identity api type: S2 owns its
// task-level projection, identity owns the grant.
type taskBinding struct {
	GrantID      string
	Subject      string
	OwnerUserID  string
	TargetKind   string
	TargetID     string
	Epoch        int64
	Capabilities []identityapi.Capability
	ExpiresAt    time.Time
}

func bindTaskTarget(ctx context.Context, auth identityapi.TargetAuthorizer, principal identityapi.Principal, target identityapi.AccessRequest) (taskBinding, identityapi.Grant, error) {
	grant, err := auth.IssueControlGrant(ctx, principal, target)
	if err != nil {
		return taskBinding{}, identityapi.Grant{}, err
	}
	claims, err := auth.VerifyControlGrant(ctx, grant.Token, target)
	if err != nil {
		return taskBinding{}, identityapi.Grant{}, err
	}
	if claims.TargetKind != target.Kind || claims.TargetID != target.TargetID ||
		claims.Epoch != target.Epoch || claims.OwnerUserID != target.OwnerUserID || claims.UserID != target.OwnerUserID {
		return taskBinding{}, identityapi.Grant{}, identityapi.ErrDenied
	}
	return taskBinding{
		GrantID: claims.GrantID, Subject: claims.UserID, OwnerUserID: claims.OwnerUserID,
		TargetKind: claims.TargetKind, TargetID: claims.TargetID, Epoch: claims.Epoch,
		Capabilities: append([]identityapi.Capability(nil), claims.Capabilities...), ExpiresAt: claims.ExpiresAt,
	}, grant, nil
}

func TestFakeConsumer_ControlGrantBoundToTargetEpoch(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	principal := identityapi.Principal{
		UserID: "u1", Role: "user", Status: "active", OwnerKind: "user",
		Capabilities: []identityapi.Capability{"read", "write", "manage"},
	}
	target := identityapi.AccessRequest{
		Kind: "canvas", Capability: "write", Owners: []string{"u1"},
		TargetID: "canvas-1", OwnerUserID: "u1", Epoch: 7,
		Capabilities: []identityapi.Capability{"read", "write"},
	}
	auth := newControlAuthorityFake(now)
	binding, grant, err := bindTaskTarget(ctx, auth, principal, target)
	if err != nil {
		t.Fatalf("bindTaskTarget: %v", err)
	}
	if binding.GrantID == "" || binding.Subject != "u1" || binding.OwnerUserID != "u1" ||
		binding.TargetKind != "canvas" || binding.TargetID != "canvas-1" || binding.Epoch != 7 {
		t.Fatalf("binding = %+v, want full target/epoch/owner binding", binding)
	}
	if len(binding.Capabilities) != 2 || !controlCapabilitiesCarry(binding.Capabilities, []identityapi.Capability{"read", "write"}) {
		t.Fatalf("binding capabilities = %v, want read and write", binding.Capabilities)
	}
	if !grant.ExpiresAt.Equal(now.Add(24*time.Hour)) || !grant.IssuedAt.Equal(now) {
		t.Fatalf("grant lifetime = %s..%s, want exactly 24h from now", grant.IssuedAt, grant.ExpiresAt)
	}
	// Verification is repeatable (a control grant is not a one-shot nonce).
	for i := 0; i < 2; i++ {
		claims, err := auth.VerifyControlGrant(ctx, grant.Token, target)
		if err != nil || claims.GrantID != binding.GrantID || claims.Epoch != 7 {
			t.Fatalf("repeat verify %d = (%+v, err=%v), want the same binding", i, claims, err)
		}
	}

	mutate := func(fn func(*identityapi.AccessRequest)) identityapi.AccessRequest {
		req := target
		req.Owners = append([]string(nil), target.Owners...)
		req.Capabilities = append([]identityapi.Capability(nil), target.Capabilities...)
		fn(&req)
		return req
	}
	bad := []struct {
		name string
		req  identityapi.AccessRequest
	}{
		{"wrong target", mutate(func(r *identityapi.AccessRequest) { r.TargetID = "canvas-2" })},
		{"wrong epoch", mutate(func(r *identityapi.AccessRequest) { r.Epoch = 8 })},
		{"wrong owner", mutate(func(r *identityapi.AccessRequest) { r.OwnerUserID = "u2" })},
		{"wrong capability", mutate(func(r *identityapi.AccessRequest) { r.Capability = "admin" })},
		{"extra capability", mutate(func(r *identityapi.AccessRequest) {
			r.Capabilities = []identityapi.Capability{"read", "write", "admin"}
		})},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := auth.VerifyControlGrant(ctx, grant.Token, tc.req); !errors.Is(err, identityapi.ErrDenied) {
				t.Fatalf("verify with %s err = %v, want ErrDenied", tc.name, err)
			}
		})
	}

	// Issuing for someone else's target or epoch 0 is refused before a grant exists.
	for _, req := range []identityapi.AccessRequest{
		mutate(func(r *identityapi.AccessRequest) { r.OwnerUserID = "u2" }),
		mutate(func(r *identityapi.AccessRequest) { r.Epoch = 0 }),
	} {
		if _, err := auth.IssueControlGrant(ctx, principal, req); !errors.Is(err, identityapi.ErrDenied) {
			t.Fatalf("issue %+v err = %v, want ErrDenied", req, err)
		}
	}

	// Revocation by the owner makes later verification fail; a non-owner cannot
	// revoke it.
	stranger := principal
	stranger.UserID = "u2"
	if err := auth.RevokeControlGrant(ctx, stranger, target, grant.Token); !errors.Is(err, identityapi.ErrDenied) {
		t.Fatalf("stranger revoke err = %v, want ErrDenied", err)
	}
	if _, err := auth.VerifyControlGrant(ctx, grant.Token, target); err != nil {
		t.Fatalf("verify after refused revoke: %v", err)
	}
	if err := auth.RevokeControlGrant(ctx, principal, target, grant.Token); err != nil {
		t.Fatalf("owner revoke: %v", err)
	}
	if _, err := auth.VerifyControlGrant(ctx, grant.Token, target); !errors.Is(err, identityapi.ErrDenied) {
		t.Fatalf("verify after revocation err = %v, want ErrDenied", err)
	}

	// Expiry: a grant is refused once the clock reaches its 24h boundary.
	expiring := newControlAuthorityFake(now)
	if _, grant2, err := bindTaskTarget(ctx, expiring, principal, target); err != nil {
		t.Fatalf("bind expiring grant: %v", err)
	} else {
		expiring.now = now.Add(24 * time.Hour)
		if _, err := expiring.VerifyControlGrant(ctx, grant2.Token, target); !errors.Is(err, identityapi.ErrDenied) {
			t.Fatalf("verify at the 24h boundary err = %v, want ErrDenied", err)
		}
	}
}
