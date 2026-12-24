package records

import (
	"context"
	"errors"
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

func (s *shopSpy) ListOrders(_ context.Context, _ api.OrderFilter, _, _ int) ([]api.Order, int64, error) {
	return nil, 0, s.err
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
