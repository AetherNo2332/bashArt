package records

import (
	"context"
	"errors"
	"strings"
	"testing"

	"bashart/backend/capability/payment/api"
)

type fakeQueries struct {
	orderQuery api.OrderQuery
	reconQuery api.ReconciliationQuery
	itemQuery  api.ReconciliationItemQuery
	orderPage  api.OrderPage
	reconPage  api.ReconciliationPage
	itemPage   api.ReconciliationItemPage
	err        error
	orderCalls int
	reconCalls int
	itemCalls  int
}

func (f *fakeQueries) ListOrders(_ context.Context, query api.OrderQuery) (api.OrderPage, error) {
	f.orderCalls++
	f.orderQuery = query
	return f.orderPage, f.err
}

func (f *fakeQueries) ListReconciliations(_ context.Context, query api.ReconciliationQuery) (api.ReconciliationPage, error) {
	f.reconCalls++
	f.reconQuery = query
	return f.reconPage, f.err
}

func (f *fakeQueries) ListReconciliationItems(_ context.Context, query api.ReconciliationItemQuery) (api.ReconciliationItemPage, error) {
	f.itemCalls++
	f.itemQuery = query
	return f.itemPage, f.err
}

func (f *fakeQueries) ExportOrders(_ context.Context, query api.OrderQuery) ([]api.PaymentOrder, error) {
	f.orderQuery = query
	return f.orderPage.Orders, f.err
}

func (f *fakeQueries) ExportReconciliations(_ context.Context, query api.ReconciliationQuery) ([]api.ReconciliationRun, error) {
	f.reconQuery = query
	return f.reconPage.Runs, f.err
}

func (f *fakeQueries) ExportItems(_ context.Context, query api.ReconciliationItemQuery) ([]api.ReconciliationItem, error) {
	f.itemQuery = query
	return f.itemPage.Items, f.err
}

func TestNew_RequiresQueries(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("New accepted a nil query seam")
	}
}

func TestListOrders_NormalizesDefaultsAndForwards(t *testing.T) {
	fake := &fakeQueries{orderPage: api.OrderPage{Total: 1}}
	records, err := New(Deps{Queries: fake})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	page, err := records.ListOrders(context.Background(), api.OrderQuery{
		Status: " paid ", Keyword: " k ", Provider: " testpay ", From: "2026-12-01", To: "2026-12-18",
	})
	if err != nil {
		t.Fatalf("list orders: %v", err)
	}
	if page.Total != 1 || fake.orderCalls != 1 {
		t.Fatalf("page = %+v calls=%d", page, fake.orderCalls)
	}
	got := fake.orderQuery
	if got.Status != "paid" || got.Keyword != "k" || got.Provider != "testpay" {
		t.Fatalf("query not trimmed: %+v", got)
	}
	if got.TimeField != "created" || got.Page != 1 || got.PageSize != api.DefaultPageSize {
		t.Fatalf("defaults not applied: %+v", got)
	}
}

func TestListOrders_RejectsInvalidParameters(t *testing.T) {
	fake := &fakeQueries{}
	records, err := New(Deps{Queries: fake})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	cases := map[string]api.OrderQuery{
		"time field":    {TimeField: "updated"},
		"page negative": {Page: -1},
		"size negative": {PageSize: -1},
		"size too big":  {PageSize: api.MaxPageSize + 1},
		"from date":     {From: "2026/12/18"},
		"to date":       {To: "2026-02-30"},
		"reversed":      {From: "2026-12-18", To: "2026-12-01"},
	}
	for name, query := range cases {
		if _, err := records.ListOrders(context.Background(), query); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("%s err = %v, want ErrInvalidRequest", name, err)
		}
	}
	if fake.orderCalls != 0 {
		t.Fatalf("invalid queries reached the store %d times", fake.orderCalls)
	}
}

func TestListReconciliations_And_Items(t *testing.T) {
	fake := &fakeQueries{}
	records, err := New(Deps{Queries: fake})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := records.ListReconciliations(context.Background(), api.ReconciliationQuery{
		Status: " done ", From: "2026-12-01", To: "2026-12-18", Page: 2, PageSize: 10,
	}); err != nil {
		t.Fatalf("list reconciliations: %v", err)
	}
	if fake.reconQuery.Status != "done" || fake.reconQuery.From != "2026-12-01" || fake.reconQuery.To != "2026-12-18" ||
		fake.reconQuery.Page != 2 || fake.reconQuery.PageSize != 10 {
		t.Fatalf("recon query = %+v", fake.reconQuery)
	}
	if _, err := records.ListReconciliations(context.Background(), api.ReconciliationQuery{From: "bad"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("bad reconciliation date err = %v", err)
	}

	if _, err := records.ListReconciliationItems(context.Background(), api.ReconciliationItemQuery{RunID: " "}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("missing run id err = %v", err)
	}
	if _, err := records.ListReconciliationItems(context.Background(), api.ReconciliationItemQuery{
		RunID: " run-1 ", Result: " matched ",
	}); err != nil {
		t.Fatalf("list items: %v", err)
	}
	if fake.itemQuery.RunID != "run-1" || fake.itemQuery.Result != "matched" ||
		fake.itemQuery.Page != 1 || fake.itemQuery.PageSize != api.DefaultPageSize {
		t.Fatalf("item query = %+v", fake.itemQuery)
	}
}

func TestQueryStoreErrors_AreClassified(t *testing.T) {
	records, err := New(Deps{Queries: &fakeQueries{err: errors.New("connection refused")}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := records.ListOrders(context.Background(), api.OrderQuery{}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("raw store error = %v, want ErrStoreUnavailable", err)
	}

	records, err = New(Deps{Queries: &fakeQueries{err: api.ErrNotFound}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := records.ListReconciliations(context.Background(), api.ReconciliationQuery{}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("classified store error = %v, want ErrNotFound preserved", err)
	}
}

// TestExportOrdersCSV_SanitizesFormulaFields pins the formula-injection
// defense after the CSV writer moved to foundation/httpx: = + - @ leading
// characters, a tab-carrying field and a whitespace/BOM-padded payload are all
// apostrophe-prefixed in the exported orders CSV.
func TestExportOrdersCSV_SanitizesFormulaFields(t *testing.T) {
	fake := &fakeQueries{orderPage: api.OrderPage{Orders: []api.PaymentOrder{{
		ID:               "=cmd",
		UserID:           "+1",
		ProductID:        "@mail",
		Provider:         "a\tb",
		ProviderOrderID:  " \ufeff=hidden",
		Status:           "plain",
	}}}}
	records, err := New(Deps{Queries: fake})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	out, err := records.ExportOrdersCSV(context.Background(), api.OrderQuery{})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	text := string(out)
	for _, want := range []string{"'=cmd", "'+1", "'@mail", "'a\tb", "' \ufeff=hidden"} {
		if !strings.Contains(text, want) {
			t.Fatalf("sanitized field %q missing in csv: %q", want, text)
		}
	}
}
