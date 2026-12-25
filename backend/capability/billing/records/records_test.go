package records

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"testing"

	"bashart/backend/capability/billing/api"
)

type ledgerSpy struct {
	filter api.LedgerFilter
	limit  int
	offset int
	rows   []api.LedgerEntry
	total  int64
	err    error
	calls  int
}

func (s *ledgerSpy) EntriesAll(_ context.Context, filter api.LedgerFilter, limit, offset int) ([]api.LedgerEntry, int64, error) {
	s.calls++
	s.filter, s.limit, s.offset = filter, limit, offset
	return s.rows, s.total, s.err
}

type shopSpy struct {
	batchQuery  api.RedeemBatchQuery
	batchLimit  int
	batchOffset int
	batches     []api.RedeemBatch
	batchTotal  int64

	batchID    string
	codeQuery  api.RedeemCodeQuery
	codeLimit  int
	codeOffset int
	codes      []api.RedeemCode
	codeTotal  int64

	orderRows   []api.Order
	orderTotal  int64
	orderFilter api.OrderFilter
	orderCalls  int
	byIDRows    []api.Order

	err   error
	calls int
}

func (s *shopSpy) ListRedeemBatches(_ context.Context, query api.RedeemBatchQuery, limit, offset int) ([]api.RedeemBatch, int64, error) {
	s.calls++
	s.batchQuery, s.batchLimit, s.batchOffset = query, limit, offset
	return s.batches, s.batchTotal, s.err
}

func (s *shopSpy) ListRedeemCodes(_ context.Context, batchID string, query api.RedeemCodeQuery, limit, offset int) ([]api.RedeemCode, int64, error) {
	s.calls++
	s.batchID, s.codeQuery, s.codeLimit, s.codeOffset = batchID, query, limit, offset
	return s.codes, s.codeTotal, s.err
}

func (s *shopSpy) GetRedeemCode(_ context.Context, _ string) (api.RedeemCode, error) {
	s.calls++
	return api.RedeemCode{}, s.err
}

func (s *shopSpy) ListOrders(_ context.Context, filter api.OrderFilter, _, _ int) ([]api.Order, int64, error) {
	s.orderCalls++
	s.orderFilter = filter
	return s.orderRows, s.orderTotal, s.err
}

func (s *shopSpy) GetByIDs(_ context.Context, _ []string) ([]api.Order, error) {
	return s.byIDRows, s.err
}

// modelNameSpy records the logical-model ids the reader was asked to resolve and
// returns the canned projection map.
type modelNameSpy struct {
	projections map[string]api.ModelNameProjection
	requests    [][]string
	calls       int
}

func (s *modelNameSpy) ModelNamesByIDs(_ context.Context, ids []string) ([]api.ModelNameProjection, error) {
	s.calls++
	s.requests = append(s.requests, ids)
	out := make([]api.ModelNameProjection, 0, len(s.projections))
	for _, projection := range s.projections {
		out = append(out, projection)
	}
	return out, nil
}

func newRecordsWithModels(t *testing.T, models api.ModelNameReader) (*T, *shopSpy) {
	t.Helper()
	shop := &shopSpy{}
	inner, err := New(Deps{
		Ledger:        &ledgerSpy{},
		Shop:          shop,
		Orders:        shop,
		ModelNames:    models,
		ResolveFilter: func(entryType string) []string { return nil },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner, shop
}

func newRecords(t *testing.T) (*T, *ledgerSpy, *shopSpy) {
	t.Helper()
	ledger := &ledgerSpy{}
	shop := &shopSpy{}
	inner, err := New(Deps{
		Ledger: ledger,
		Shop:   shop,
		Orders: shop,
		ResolveFilter: func(entryType string) []string {
			if entryType == "income" {
				return []string{"redeem", "admin_grant"}
			}
			if entryType == "" {
				return nil
			}
			return []string{entryType}
		},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner, ledger, shop
}

// TestNew_RequiresDeps fails closed on an incomplete dependency statement.
func TestNew_RequiresDeps(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	if _, err := New(Deps{Ledger: &ledgerSpy{}, Shop: &shopSpy{}}); err == nil {
		t.Fatal("missing ResolveFilter accepted")
	}
}

// TestAdminLedger_NormalizesAndForwards pins the paging math, the injected
// entry_type resolver and the default normalization.
func TestAdminLedger_NormalizesAndForwards(t *testing.T) {
	inner, ledger, _ := newRecords(t)
	ledger.rows = []api.LedgerEntry{{ID: "e1"}}
	ledger.total = 11
	ctx := context.Background()

	page, err := inner.AdminLedger(ctx, api.LedgerQuery{UserID: " u1 ", EntryType: " income ", Page: 2, PageSize: 5})
	if err != nil {
		t.Fatalf("admin ledger: %v", err)
	}
	if page.Total != 11 || len(page.Entries) != 1 || page.Page != 2 || page.PageSize != 5 {
		t.Fatalf("page = %+v", page)
	}
	if ledger.filter.UserID != "u1" || strings.Join(ledger.filter.EntryTypes, ",") != "redeem,admin_grant" {
		t.Fatalf("filter = %+v, want trimmed user and resolved income types", ledger.filter)
	}
	if ledger.limit != 5 || ledger.offset != 5 {
		t.Fatalf("limit/offset = %d/%d, want 5/5", ledger.limit, ledger.offset)
	}

	// Defaults: page 1, default page size, nil type list means every type.
	if _, err := inner.AdminLedger(ctx, api.LedgerQuery{}); err != nil {
		t.Fatalf("default ledger: %v", err)
	}
	if ledger.limit != api.DefaultPageSize || ledger.offset != 0 || ledger.filter.EntryTypes != nil {
		t.Fatalf("defaults = limit %d offset %d types %v", ledger.limit, ledger.offset, ledger.filter.EntryTypes)
	}

	// A nil store slice becomes an empty page, never null.
	ledger.rows = nil
	empty, err := inner.AdminLedger(ctx, api.LedgerQuery{})
	if err != nil || empty.Entries == nil {
		t.Fatalf("empty ledger entries = %#v err %v", empty.Entries, err)
	}

	// Invalid queries never reach the store.
	calls := ledger.calls
	for _, query := range []api.LedgerQuery{
		{From: "2026-13-01"},
		{To: "bad"},
		{From: "2026-12-15", To: "2026-12-01"},
		{Page: -1},
		{PageSize: api.MaxPageSize + 1},
	} {
		if _, err := inner.AdminLedger(ctx, query); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("query %+v error = %v, want ErrInvalidRequest", query, err)
		}
	}
	if ledger.calls != calls {
		t.Fatalf("invalid queries reached the store: calls %d -> %d", calls, ledger.calls)
	}

	// A raw persistence failure is wrapped in the capability sentinel; a
	// classified failure keeps its class.
	ledger.err = errors.New("boom")
	if _, err := inner.AdminLedger(ctx, api.LedgerQuery{}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("raw store error = %v, want ErrStoreUnavailable", err)
	}
	ledger.err = api.ErrInvalidRequest
	if _, err := inner.AdminLedger(ctx, api.LedgerQuery{}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("classified store error = %v, want ErrInvalidRequest", err)
	}
}

// TestListRedeemBatches_ForwardsNormalizedQuery pins status validation and
// paging.
func TestListRedeemBatches_ForwardsNormalizedQuery(t *testing.T) {
	inner, _, shop := newRecords(t)
	shop.batches = []api.RedeemBatch{{ID: "b1", Status: api.RedeemBatchActive}}
	shop.batchTotal = 3
	ctx := context.Background()

	page, err := inner.ListRedeemBatches(ctx, api.RedeemBatchQuery{Status: " active ", Page: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("list batches: %v", err)
	}
	if page.Total != 3 || len(page.Batches) != 1 || page.Page != 2 || page.PageSize != 2 {
		t.Fatalf("page = %+v", page)
	}
	if shop.batchQuery.Status != api.RedeemBatchActive || shop.batchLimit != 2 || shop.batchOffset != 2 {
		t.Fatalf("forwarded status/limit/offset = %q/%d/%d", shop.batchQuery.Status, shop.batchLimit, shop.batchOffset)
	}

	calls := shop.calls
	for _, query := range []api.RedeemBatchQuery{
		{Status: "bogus"},
		{Page: -1},
		{PageSize: api.MaxPageSize + 1},
	} {
		if _, err := inner.ListRedeemBatches(ctx, query); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("query %+v error = %v, want ErrInvalidRequest", query, err)
		}
	}
	if shop.calls != calls {
		t.Fatalf("invalid batch queries reached the shop: calls %d -> %d", calls, shop.calls)
	}

	shop.err = errors.New("down")
	if _, err := inner.ListRedeemBatches(ctx, api.RedeemBatchQuery{}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("raw shop error = %v, want ErrStoreUnavailable", err)
	}
}

// TestListRedeemCodes_NormalizesBatchIDAndStatus pins the batch id requirement,
// status validation and empty-page normalization.
func TestListRedeemCodes_NormalizesBatchIDAndStatus(t *testing.T) {
	inner, _, shop := newRecords(t)
	shop.codes = []api.RedeemCode{{ID: "c1", BatchID: "b1", Status: api.RedeemCodeUnredeemed}}
	shop.codeTotal = 1
	ctx := context.Background()

	page, err := inner.ListRedeemCodes(ctx, " b1 ", api.RedeemCodeQuery{Status: " unredeemed ", Page: 3, PageSize: 4})
	if err != nil {
		t.Fatalf("list codes: %v", err)
	}
	if page.Total != 1 || len(page.Codes) != 1 || page.Page != 3 || page.PageSize != 4 {
		t.Fatalf("page = %+v", page)
	}
	if shop.batchID != "b1" || shop.codeQuery.Status != api.RedeemCodeUnredeemed || shop.codeLimit != 4 || shop.codeOffset != 8 {
		t.Fatalf("forwarded = batch %q status %q limit %d offset %d", shop.batchID, shop.codeQuery.Status, shop.codeLimit, shop.codeOffset)
	}

	// Unknown batch: the store returns total 0 and no rows -> empty page.
	shop.codes = nil
	shop.codeTotal = 0
	unknown, err := inner.ListRedeemCodes(ctx, "missing", api.RedeemCodeQuery{})
	if err != nil || unknown.Total != 0 || unknown.Codes == nil || len(unknown.Codes) != 0 {
		t.Fatalf("unknown batch page = %+v err %v", unknown, err)
	}

	calls := shop.calls
	for _, tc := range []struct {
		batchID string
		query   api.RedeemCodeQuery
	}{
		{"  ", api.RedeemCodeQuery{}},
		{"b1", api.RedeemCodeQuery{Status: "disabled"}},
		{"b1", api.RedeemCodeQuery{Page: -1}},
		{"b1", api.RedeemCodeQuery{PageSize: api.MaxPageSize + 1}},
	} {
		if _, err := inner.ListRedeemCodes(ctx, tc.batchID, tc.query); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("batch %q query %+v error = %v, want ErrInvalidRequest", tc.batchID, tc.query, err)
		}
	}
	if shop.calls != calls {
		t.Fatalf("invalid code queries reached the shop: calls %d -> %d", calls, shop.calls)
	}
}

// TestOrderMetrics_ForwardsAndAggregates pins the normalized filter, the
// read-only aggregation over the matched rows, the invalid-range rejection and
// the store-error wrapping.
func TestOrderMetrics_ForwardsAndAggregates(t *testing.T) {
	inner, _, shop := newRecords(t)
	ctx := context.Background()

	shop.orderRows = []api.Order{
		{
			Capability: "text", Status: "settled", BillingMode: "token", UsageAvailable: true,
			ActualMicrocredits: *big.NewInt(1000),
			InputTokens:        100, OutputTokens: 20,
			CostInputTokenPriceMicrocredits:  big.NewInt(2),
			CostOutputTokenPriceMicrocredits: big.NewInt(8),
			CostCurrency:                     "USD",
			CostCurrencyRateMicrocredits:     big.NewInt(720_000),
		},
		{Capability: "text", Status: "refunded", ActualMicrocredits: *big.NewInt(500)},
	}

	result, err := inner.OrderMetrics(ctx, api.OrderMetricsQuery{
		Capability: " text ", From: "2026-12-01", To: "2026-12-25",
	})
	if err != nil {
		t.Fatalf("order metrics: %v", err)
	}
	if shop.orderFilter.Capability != "text" ||
		shop.orderFilter.FromDay != "2026-12-01" || shop.orderFilter.ToDay != "2026-12-25" {
		t.Fatalf("forwarded filter = %+v", shop.orderFilter)
	}
	if result.Total.Orders != 2 || result.Total.SettledOrders != 1 {
		t.Fatalf("orders/settled = %d/%d", result.Total.Orders, result.Total.SettledOrders)
	}
	if result.Total.KnownCostOrders != 1 || result.Total.UnknownCostOrders != 0 {
		t.Fatalf("known/unknown = %d/%d", result.Total.KnownCostOrders, result.Total.UnknownCostOrders)
	}
	if result.Total.CostMicrocredits.Cmp(big.NewInt(360)) != 0 {
		t.Fatalf("cost = %s, want 360", &result.Total.CostMicrocredits)
	}

	// An invalid range never reaches the store.
	calls := shop.orderCalls
	if _, err := inner.OrderMetrics(ctx, api.OrderMetricsQuery{From: "2026-13-01"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("bad range error = %v, want ErrInvalidRequest", err)
	}
	if shop.orderCalls != calls {
		t.Fatalf("invalid range reached the store: calls %d -> %d", calls, shop.orderCalls)
	}

	// A raw persistence failure is wrapped in the capability sentinel.
	shop.err = errors.New("boom")
	if _, err := inner.OrderMetrics(ctx, api.OrderMetricsQuery{}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("store error = %v, want ErrStoreUnavailable", err)
	}
}

// TestListBillingOrders_ProjectsModelNamesInOneBatch pins the read-time model
// projection: distinct non-empty logical model ids are resolved in a single
// batch (no N+1), duplicates collapse, and an empty id never reaches the reader.
func TestListBillingOrders_ProjectsModelNamesInOneBatch(t *testing.T) {
	ctx := context.Background()
	spy := &modelNameSpy{projections: map[string]api.ModelNameProjection{
		"lm-1": {ID: "lm-1", Code: "gpt-4o", Name: "GPT-4o"},
		"lm-2": {ID: "lm-2", Code: "sdxl", Name: "SDXL"},
	}}
	inner, shop := newRecordsWithModels(t, spy)
	shop.orderRows = []api.Order{
		{ID: "o1", LogicalModelID: "lm-1", ModelKey: "mk-1"},
		{ID: "o2", LogicalModelID: "lm-1"}, // duplicate id: one lookup only
		{ID: "o3", LogicalModelID: "lm-2"},
		{ID: "o4", LogicalModelID: ""}, // empty id: never looked up
	}

	page, err := inner.ListBillingOrders(ctx, api.OrderQuery{})
	if err != nil {
		t.Fatalf("list orders: %v", err)
	}
	if spy.calls != 1 {
		t.Fatalf("model reader calls = %d, want 1 (batch, no N+1)", spy.calls)
	}
	requested := map[string]bool{}
	for _, id := range spy.requests[0] {
		requested[id] = true
	}
	if !requested["lm-1"] || !requested["lm-2"] || len(requested) != 2 {
		t.Fatalf("requested ids = %v, want deduped [lm-1 lm-2]", spy.requests[0])
	}

	byID := map[string]api.Order{}
	for _, order := range page.Orders {
		byID[order.ID] = order
	}
	if byID["o1"].ModelCode != "gpt-4o" || byID["o1"].ModelName != "GPT-4o" {
		t.Fatalf("o1 projection = %q/%q", byID["o1"].ModelCode, byID["o1"].ModelName)
	}
	if byID["o2"].ModelCode != "gpt-4o" || byID["o2"].ModelName != "GPT-4o" {
		t.Fatalf("o2 projection = %q/%q", byID["o2"].ModelCode, byID["o2"].ModelName)
	}
	if byID["o3"].ModelCode != "sdxl" || byID["o3"].ModelName != "SDXL" {
		t.Fatalf("o3 projection = %q/%q", byID["o3"].ModelCode, byID["o3"].ModelName)
	}
	if byID["o4"].ModelCode != "" || byID["o4"].ModelName != "" {
		t.Fatalf("empty-id projection must stay empty, got %q/%q", byID["o4"].ModelCode, byID["o4"].ModelName)
	}
	// The persisted model/route facts are untouched by the read projection.
	if byID["o1"].ModelKey != "mk-1" || byID["o1"].LogicalModelID != "lm-1" {
		t.Fatalf("persisted facts mutated: %+v", byID["o1"])
	}
}

// TestListBillingOrders_NilModelNamesLeavesProjectionEmpty: a nil reader leaves
// ModelCode/ModelName explicitly empty and never fabricates a value.
func TestListBillingOrders_NilModelNamesLeavesProjectionEmpty(t *testing.T) {
	ctx := context.Background()
	inner, shop := newRecordsWithModels(t, nil)
	shop.orderRows = []api.Order{{ID: "o1", LogicalModelID: "lm-1", ModelKey: "mk-1"}}

	page, err := inner.ListBillingOrders(ctx, api.OrderQuery{})
	if err != nil {
		t.Fatalf("list orders: %v", err)
	}
	if len(page.Orders) != 1 {
		t.Fatalf("orders = %d", len(page.Orders))
	}
	if page.Orders[0].ModelCode != "" || page.Orders[0].ModelName != "" {
		t.Fatalf("nil reader projection = %q/%q, want empty", page.Orders[0].ModelCode, page.Orders[0].ModelName)
	}
	if page.Orders[0].ModelKey != "mk-1" || page.Orders[0].LogicalModelID != "lm-1" {
		t.Fatalf("persisted facts lost: %+v", page.Orders[0])
	}
}

// TestListBillingOrders_MissingProjectionStaysEmpty: an id the reader does not
// answer for leaves the code/name empty rather than a fabricated fallback.
func TestListBillingOrders_MissingProjectionStaysEmpty(t *testing.T) {
	ctx := context.Background()
	spy := &modelNameSpy{projections: map[string]api.ModelNameProjection{}}
	inner, shop := newRecordsWithModels(t, spy)
	shop.orderRows = []api.Order{{ID: "o1", LogicalModelID: "lm-unknown"}}

	page, err := inner.ListBillingOrders(ctx, api.OrderQuery{})
	if err != nil {
		t.Fatalf("list orders: %v", err)
	}
	if page.Orders[0].ModelCode != "" || page.Orders[0].ModelName != "" {
		t.Fatalf("missing projection = %q/%q, want empty", page.Orders[0].ModelCode, page.Orders[0].ModelName)
	}
}

// TestOrdersByIDs_ProjectsModelNames exercises the same projection on the
// batch-by-ids read path.
func TestOrdersByIDs_ProjectsModelNames(t *testing.T) {
	ctx := context.Background()
	spy := &modelNameSpy{projections: map[string]api.ModelNameProjection{
		"lm-1": {ID: "lm-1", Code: "gpt-4o", Name: "GPT-4o"},
	}}
	inner, shop := newRecordsWithModels(t, spy)
	shop.byIDRows = []api.Order{{ID: "o1", LogicalModelID: "lm-1"}}

	rows, err := inner.OrdersByIDs(ctx, []string{"o1"})
	if err != nil {
		t.Fatalf("orders by ids: %v", err)
	}
	if len(rows) != 1 || rows[0].ModelCode != "gpt-4o" || rows[0].ModelName != "GPT-4o" {
		t.Fatalf("rows = %+v", rows)
	}
	if spy.calls != 1 {
		t.Fatalf("reader calls = %d, want 1", spy.calls)
	}
}

func TestListBillingOrders_ProjectsCost(t *testing.T) {
	ctx := context.Background()
	inner, shop := newRecordsWithModels(t, nil)
	shop.orderRows = []api.Order{
		{ID: "ok", Status: "settled", BillingMode: "fixed", Capability: "image", Quantity: 3,
			CostUnitPriceMicrocredits:    big.NewInt(100),
			CostCurrency:                 "USD",
			CostCurrencyRateMicrocredits: big.NewInt(720_000)},
		{ID: "no-currency", Status: "settled", BillingMode: "fixed", Capability: "image", Quantity: 3,
			CostUnitPriceMicrocredits: big.NewInt(100)},
		{ID: "no-rate", Status: "settled", BillingMode: "fixed", Capability: "image", Quantity: 3,
			CostUnitPriceMicrocredits: big.NewInt(100), CostCurrency: "USD"},
		{ID: "image-qty-zero", Status: "settled", BillingMode: "fixed", Capability: "image", Quantity: 0,
			CostUnitPriceMicrocredits:    big.NewInt(100),
			CostCurrency:                 "USD",
			CostCurrencyRateMicrocredits: big.NewInt(720_000)},
		{ID: "token-no-price", Status: "settled", BillingMode: "token", UsageAvailable: true, OutputTokens: 5,
			CostCurrency:                 "USD",
			CostCurrencyRateMicrocredits: big.NewInt(720_000)},
	}

	page, err := inner.ListBillingOrders(ctx, api.OrderQuery{})
	if err != nil {
		t.Fatalf("list orders: %v", err)
	}
	byID := map[string]api.Order{}
	for _, order := range page.Orders {
		byID[order.ID] = order
	}
	if byID["ok"].CostMicrocredits == nil || byID["ok"].CostMicrocredits.Cmp(big.NewInt(300)) != 0 {
		t.Fatalf("ok cost = %v, want 300", byID["ok"].CostMicrocredits)
	}
	for _, id := range []string{"no-currency", "no-rate", "image-qty-zero", "token-no-price"} {
		if byID[id].CostMicrocredits != nil {
			t.Fatalf("%s cost = %v, want nil (unknown)", id, byID[id].CostMicrocredits)
		}
	}
}

func TestOrdersByIDs_ProjectsCost(t *testing.T) {
	ctx := context.Background()
	inner, shop := newRecordsWithModels(t, nil)
	shop.byIDRows = []api.Order{
		{ID: "ok", Status: "settled", BillingMode: "fixed", Capability: "image", Quantity: 2,
			CostUnitPriceMicrocredits:    big.NewInt(50),
			CostCurrency:                 "USD",
			CostCurrencyRateMicrocredits: big.NewInt(720_000)},
		{ID: "unknown", Status: "settled", BillingMode: "fixed", Capability: "image", Quantity: 0,
			CostUnitPriceMicrocredits:    big.NewInt(50),
			CostCurrency:                 "USD",
			CostCurrencyRateMicrocredits: big.NewInt(720_000)},
	}

	rows, err := inner.OrdersByIDs(ctx, []string{"ok", "unknown"})
	if err != nil {
		t.Fatalf("orders by ids: %v", err)
	}
	byID := map[string]api.Order{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	if byID["ok"].CostMicrocredits == nil || byID["ok"].CostMicrocredits.Cmp(big.NewInt(100)) != 0 {
		t.Fatalf("ok cost = %v, want 100", byID["ok"].CostMicrocredits)
	}
	if byID["unknown"].CostMicrocredits != nil {
		t.Fatalf("unknown cost = %v, want nil", byID["unknown"].CostMicrocredits)
	}
}
