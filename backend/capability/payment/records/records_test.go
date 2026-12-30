package records

import (
	"context"
	"encoding/csv"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
)

type fakeQueries struct {
	orderQuery api.PaymentOrderQuery
	reconQuery api.ReconciliationQuery
	itemQuery  api.ReconciliationItemQuery
	orderPage  api.PaymentOrderPage
	reconPage  api.ReconciliationPage
	itemPage   api.ReconciliationItemPage
	run        api.ReconciliationRun
	runErr     error
	err        error

	orderCalls      int
	reconCalls      int
	itemCalls       int
	runCalls        int
	orderExportCall int
	reconExportCall int
	itemExportCall  int
	orderLimit      int
	reconLimit      int
	itemLimit       int
	exportErr       error
}

func (f *fakeQueries) ListOrders(_ context.Context, query api.PaymentOrderQuery) (api.PaymentOrderPage, error) {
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

func (f *fakeQueries) FindReconciliationRun(_ context.Context, runID string) (api.ReconciliationRun, error) {
	f.runCalls++
	f.itemQuery = api.ReconciliationItemQuery{RunID: runID}
	return f.run, f.runErr
}

func (f *fakeQueries) ExportOrders(_ context.Context, query api.PaymentOrderQuery, limit int) ([]api.PaymentOrder, error) {
	f.orderExportCall++
	f.orderQuery = query
	f.orderLimit = limit
	return f.orderPage.Orders, f.exportErr
}

func (f *fakeQueries) ExportReconciliations(_ context.Context, query api.ReconciliationQuery, limit int) ([]api.ReconciliationRun, error) {
	f.reconExportCall++
	f.reconQuery = query
	f.reconLimit = limit
	return f.reconPage.Runs, f.exportErr
}

func (f *fakeQueries) ExportReconciliationItems(_ context.Context, query api.ReconciliationItemQuery, limit int) ([]api.ReconciliationItem, error) {
	f.itemExportCall++
	f.itemQuery = query
	f.itemLimit = limit
	return f.itemPage.Items, f.exportErr
}

func (f *fakeQueries) OrderPrincipalByUserIDs(_ context.Context, _ []string) (map[string]int64, error) {
	return map[string]int64{}, nil
}

func (f *fakeQueries) OrderPrincipalByIDs(_ context.Context, _ []string) (map[string]int64, error) {
	return map[string]int64{}, nil
}

// fakeProducts is the narrow product-catalogue read seam the records facade
// projects onto. It records the query it was handed.
type fakeProducts struct {
	page  api.ProductPage
	query api.ProductQuery
	calls int
	err   error
}

func (f *fakeProducts) ListProducts(_ context.Context, query api.ProductQuery) (api.ProductPage, error) {
	f.calls++
	f.query = query
	return f.page, f.err
}

func newRecords(t *testing.T, fake *fakeQueries) *T {
	t.Helper()
	return newRecordsWithProducts(t, fake, &fakeProducts{})
}

func newRecordsWithProducts(t *testing.T, fake *fakeQueries, products *fakeProducts) *T {
	t.Helper()
	records, err := New(Deps{Queries: fake, Products: products})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return records
}

func TestNew_RequiresQueries(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("New accepted a nil query seam")
	}
}

func TestNew_RequiresProducts(t *testing.T) {
	if _, err := New(Deps{Queries: &fakeQueries{}}); err == nil {
		t.Fatal("New accepted a nil product seam")
	}
}

func TestListProducts_NormalizesAndForwards(t *testing.T) {
	active := false
	products := &fakeProducts{page: api.ProductPage{Total: 1}}
	records := newRecordsWithProducts(t, &fakeQueries{}, products)
	page, err := records.ListProducts(context.Background(), api.ProductQuery{
		Keyword: " credits ", Active: &active, Page: 2, PageSize: 5,
	})
	if err != nil {
		t.Fatalf("list products: %v", err)
	}
	if page.Total != 1 || products.calls != 1 {
		t.Fatalf("page = %+v calls=%d", page, products.calls)
	}
	if products.query.Keyword != "credits" || products.query.Page != 2 || products.query.PageSize != 5 {
		t.Fatalf("query not normalized: %+v", products.query)
	}
	if products.query.Active == nil || *products.query.Active {
		t.Fatalf("active filter lost: %+v", products.query)
	}

	if _, err := records.ListProducts(context.Background(), api.ProductQuery{}); err != nil {
		t.Fatalf("list products with defaults: %v", err)
	}
	if products.query.Page != 1 || products.query.PageSize != api.DefaultPageSize || products.query.Active != nil {
		t.Fatalf("defaults not applied: %+v", products.query)
	}
}

func TestListProducts_RejectsInvalidParameters(t *testing.T) {
	products := &fakeProducts{}
	records := newRecordsWithProducts(t, &fakeQueries{}, products)
	for name, query := range map[string]api.ProductQuery{
		"page negative": {Page: -1},
		"size negative": {PageSize: -1},
		"size too big":  {PageSize: api.MaxPageSize + 1},
	} {
		if _, err := records.ListProducts(context.Background(), query); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("%s err = %v, want ErrInvalidRequest", name, err)
		}
	}
	if products.calls != 0 {
		t.Fatalf("invalid queries reached the store %d times", products.calls)
	}

	records = newRecordsWithProducts(t, &fakeQueries{}, &fakeProducts{err: errors.New("connection refused")})
	if _, err := records.ListProducts(context.Background(), api.ProductQuery{}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("raw store error = %v, want ErrStoreUnavailable", err)
	}
}

func TestListOrders_NormalizesDefaultsAndForwards(t *testing.T) {
	fake := &fakeQueries{orderPage: api.PaymentOrderPage{Total: 1}}
	records := newRecords(t, fake)
	page, err := records.ListOrders(context.Background(), api.PaymentOrderQuery{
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
	records := newRecords(t, fake)
	cases := map[string]api.PaymentOrderQuery{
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
	records := newRecords(t, fake)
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
	records := newRecords(t, &fakeQueries{err: errors.New("connection refused")})
	if _, err := records.ListOrders(context.Background(), api.PaymentOrderQuery{}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("raw store error = %v, want ErrStoreUnavailable", err)
	}

	records = newRecords(t, &fakeQueries{err: api.ErrNotFound})
	if _, err := records.ListReconciliations(context.Background(), api.ReconciliationQuery{}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("classified store error = %v, want ErrNotFound preserved", err)
	}
}

func TestExportOrdersCSV_SanitizesAndFramesBOMCRLF(t *testing.T) {
	fake := &fakeQueries{orderPage: api.PaymentOrderPage{Orders: []api.PaymentOrder{{
		ID:                   "=cmd",
		UserID:               "+1",
		ProductID:            "@mail",
		Provider:             "a\tb",
		ProviderOrderID:      " \ufeff=hidden",
		Status:               "plain",
		CreatedAt:            time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
		CreditedMicrocredits: 1000000,
	}}}}
	records := newRecords(t, fake)
	out, err := records.ExportOrdersCSV(context.Background(), api.PaymentOrderQuery{Page: -7, PageSize: 99999})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	text := string(out)
	const header = "\ufeffid,user_id,product_id,product_name,provider,provider_order_id,trade_no,amount_cents,paid_cents,currency,status,credited_microcredits,created_at,paid_at,credited_at,refunded_at,refunded_by,refund_reason\r\n"
	if !strings.HasPrefix(text, header) {
		t.Fatalf("csv header = %q", text)
	}
	for _, want := range []string{"'=cmd", "'+1", "'@mail", "'a\tb", "' \ufeff=hidden"} {
		if !strings.Contains(text, want) {
			t.Fatalf("sanitized field %q missing in csv: %q", want, text)
		}
	}
	if strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\n") {
		t.Fatalf("csv carries a bare LF: %q", text)
	}
	// Page and page_size are ignored: the store query receives no pagination and
	// the shared probe limit.
	if fake.orderQuery.Page != 0 || fake.orderQuery.PageSize != 0 || fake.orderLimit != api.MaxExportRows+1 || fake.orderExportCall != 1 {
		t.Fatalf("export query = %+v limit=%d calls=%d", fake.orderQuery, fake.orderLimit, fake.orderExportCall)
	}
	if fake.orderQuery.TimeField != "created" {
		t.Fatalf("time_field default not applied: %+v", fake.orderQuery)
	}
}

func TestExportOrdersCSV_EmptyIsHeaderOnly(t *testing.T) {
	records := newRecords(t, &fakeQueries{})
	out, err := records.ExportOrdersCSV(context.Background(), api.PaymentOrderQuery{})
	if err != nil {
		t.Fatalf("empty export: %v", err)
	}
	want := "\ufeffid,user_id,product_id,product_name,provider,provider_order_id,trade_no,amount_cents,paid_cents,currency,status,credited_microcredits,created_at,paid_at,credited_at,refunded_at,refunded_by,refund_reason\r\n"
	if string(out) != want {
		t.Fatalf("empty orders csv = %q, want header only", out)
	}
}

// TestExportOrdersCSV_RendersRefundFactsAndLeavesNonRefundedEmpty proves the
// refund cluster (refunded_at/refunded_by/refund_reason) is rendered on refunded
// orders and stays empty on a non-refunded order; the timestamp follows the
// same zero-time-empty / UTC RFC3339 rule as the other time columns.
func TestExportOrdersCSV_RendersRefundFactsAndLeavesNonRefundedEmpty(t *testing.T) {
	refundedAt := time.Date(2026, 12, 19, 11, 30, 0, 0, time.UTC)
	fake := &fakeQueries{orderPage: api.PaymentOrderPage{Orders: []api.PaymentOrder{
		{
			ID:           "order-refunded",
			Status:       "refunded",
			CreatedAt:    time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
			RefundedAt:   refundedAt,
			RefundedBy:   "admin-1",
			RefundReason: "duplicate purchase",
		},
		{
			ID:        "order-open",
			Status:    "paid",
			CreatedAt: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
		},
	}}}
	records := newRecords(t, fake)
	out, err := records.ExportOrdersCSV(context.Background(), api.PaymentOrderQuery{})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(out), "\ufeff")))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if got := rows[0][len(rows[0])-3:]; !reflect.DeepEqual(got, []string{"refunded_at", "refunded_by", "refund_reason"}) {
		t.Fatalf("header tail = %v, want the refund fact columns", got)
	}
	want := map[string][]string{
		"order-refunded": {"2026-12-19T11:30:00Z", "admin-1", "duplicate purchase"},
		"order-open":     {"", "", ""},
	}
	for _, row := range rows[1:] {
		id := row[0]
		got := row[len(row)-3:]
		wantRow, ok := want[id]
		if !ok {
			t.Fatalf("unexpected order row %q", id)
		}
		if !reflect.DeepEqual(got, wantRow) {
			t.Fatalf("order %q refund facts = %v, want %v", id, got, wantRow)
		}
	}
}

func TestExportOrdersCSV_RefusesMoreThanMaxExportRows(t *testing.T) {
	orders := make([]api.PaymentOrder, api.MaxExportRows+1)
	for i := range orders {
		orders[i] = api.PaymentOrder{ID: "order"}
	}
	fake := &fakeQueries{orderPage: api.PaymentOrderPage{Orders: orders}}
	records := newRecords(t, fake)
	out, err := records.ExportOrdersCSV(context.Background(), api.PaymentOrderQuery{Status: "paid"})
	if !errors.Is(err, api.ErrLimitExceeded) {
		t.Fatalf("over-cap err = %v, want ErrLimitExceeded", err)
	}
	if out != nil {
		t.Fatalf("over-cap export still rendered %d bytes", len(out))
	}
	if fake.orderLimit != api.MaxExportRows+1 {
		t.Fatalf("probe limit = %d, want %d", fake.orderLimit, api.MaxExportRows+1)
	}
}

func TestExportOrdersCSV_RejectsInvalidFiltersWithoutReadingStore(t *testing.T) {
	fake := &fakeQueries{}
	records := newRecords(t, fake)
	for _, query := range []api.PaymentOrderQuery{
		{TimeField: "updated"},
		{From: "2026/12/01"},
		{From: "2026-12-18", To: "2026-12-01"},
	} {
		if _, err := records.ExportOrdersCSV(context.Background(), query); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("query %+v err = %v, want ErrInvalidRequest", query, err)
		}
	}
	if fake.orderExportCall != 0 {
		t.Fatalf("invalid export queried the store %d times", fake.orderExportCall)
	}
}

func TestExportReconciliationsCSV_RendersSanitizedAndRefusesOverCap(t *testing.T) {
	created := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fake := &fakeQueries{reconPage: api.ReconciliationPage{Runs: []api.ReconciliationRun{{
		ID: "=run", Day: "2026-12-17", Status: "done", Checked: 2, Mismatched: 1, CreatedAt: created,
	}}}}
	records := newRecords(t, fake)
	out, err := records.ExportReconciliationsCSV(context.Background(), api.ReconciliationQuery{
		Status: " done ", From: "2026-12-01", To: "2026-12-18", Page: -3, PageSize: 5000,
	})
	if err != nil {
		t.Fatalf("export runs: %v", err)
	}
	text := string(out)
	if !strings.HasPrefix(text, "\ufeffid,day,provider,status,checked,mismatched,created_at\r\n") {
		t.Fatalf("runs csv header = %q", text)
	}
	if !strings.Contains(text, "'=run,2026-12-17,,done,2,1,2026-12-18T10:00:00Z\r\n") {
		t.Fatalf("runs csv row = %q", text)
	}
	if fake.reconQuery.Status != "done" || fake.reconQuery.From != "2026-12-01" || fake.reconQuery.To != "2026-12-18" ||
		fake.reconQuery.Page != 0 || fake.reconQuery.PageSize != 0 || fake.reconLimit != api.MaxExportRows+1 {
		t.Fatalf("run export query = %+v limit=%d", fake.reconQuery, fake.reconLimit)
	}

	// Empty run list still yields the header document.
	empty := newRecords(t, &fakeQueries{})
	out, err = empty.ExportReconciliationsCSV(context.Background(), api.ReconciliationQuery{})
	if err != nil || string(out) != "\ufeffid,day,provider,status,checked,mismatched,created_at\r\n" {
		t.Fatalf("empty runs csv = %q err=%v", out, err)
	}

	// Invalid filters are refused before the store is read.
	invalidFake := &fakeQueries{}
	invalid := newRecords(t, invalidFake)
	for _, query := range []api.ReconciliationQuery{{From: "2026-13-01"}, {From: "2026-12-18", To: "2026-12-01"}} {
		if _, err := invalid.ExportReconciliationsCSV(context.Background(), query); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("query %+v err = %v, want ErrInvalidRequest", query, err)
		}
	}
	if invalidFake.reconExportCall != 0 {
		t.Fatalf("invalid run export queried the store %d times", invalidFake.reconExportCall)
	}

	// More than MaxExportRows rows is refused without rendering.
	runs := make([]api.ReconciliationRun, api.MaxExportRows+1)
	for i := range runs {
		runs[i] = api.ReconciliationRun{ID: "run"}
	}
	over := newRecords(t, &fakeQueries{reconPage: api.ReconciliationPage{Runs: runs}})
	out, err = over.ExportReconciliationsCSV(context.Background(), api.ReconciliationQuery{})
	if !errors.Is(err, api.ErrLimitExceeded) || out != nil {
		t.Fatalf("over-cap runs export = %d bytes, err %v; want nil + ErrLimitExceeded", len(out), err)
	}
}

func TestExportReconciliationItemsCSV_ChecksRunStatusThenFilters(t *testing.T) {
	created := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fake := &fakeQueries{
		run: api.ReconciliationRun{ID: "run-1", Day: "2026-12-17", Status: "done"},
		itemPage: api.ReconciliationItemPage{Items: []api.ReconciliationItem{{
			ID: "item-1", RunID: "run-1", PaymentOrderID: "order-1", Kind: "missing_order",
			Detail: "=HYPERLINK(\"http://x\")", CreatedAt: created,
		}}},
	}
	records := newRecords(t, fake)
	out, err := records.ExportReconciliationItemsCSV(context.Background(), api.ReconciliationItemQuery{
		RunID: " run-1 ", Result: " missing_order ", Page: -2, PageSize: 777,
	})
	if err != nil {
		t.Fatalf("export items: %v", err)
	}
	text := string(out)
	if !strings.HasPrefix(text, "\ufeffid,run_id,payment_order_id,kind,detail,created_at\r\n") {
		t.Fatalf("items csv header = %q", text)
	}
	if !strings.Contains(text, "item-1,run-1,order-1,missing_order,") || !strings.Contains(text, "'=HYPERLINK") {
		t.Fatalf("items csv row not sanitized: %q", text)
	}
	if strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\n") {
		t.Fatalf("items csv carries a bare LF: %q", text)
	}
	if fake.runCalls != 1 || fake.itemQuery.RunID != "run-1" || fake.itemQuery.Result != "missing_order" ||
		fake.itemQuery.Page != 0 || fake.itemQuery.PageSize != 0 || fake.itemLimit != api.MaxExportRows+1 {
		t.Fatalf("item export runCalls=%d query=%+v limit=%d", fake.runCalls, fake.itemQuery, fake.itemLimit)
	}

	// Missing run: 404 classified error before reading any item row.
	e := newRecords(t, &fakeQueries{run: api.ReconciliationRun{}, itemPage: fake.itemPage})
	if out, err := e.ExportReconciliationItemsCSV(context.Background(), api.ReconciliationItemQuery{RunID: "missing"}); !errors.Is(err, api.ErrNotFound) || out != nil {
		t.Fatalf("missing run export = %d bytes, err %v; want nil + ErrNotFound", len(out), err)
	}

	// A stored run that is not done: 409 classified error before reading items.
	notDone := &fakeQueries{run: api.ReconciliationRun{ID: "run-1", Status: "running"}, itemPage: fake.itemPage}
	e = newRecords(t, notDone)
	if out, err := e.ExportReconciliationItemsCSV(context.Background(), api.ReconciliationItemQuery{RunID: "run-1"}); !errors.Is(err, api.ErrIllegalTransition) || out != nil {
		t.Fatalf("non-done run export = %d bytes, err %v; want nil + ErrIllegalTransition", len(out), err)
	}
	if notDone.itemExportCall != 0 {
		t.Fatalf("non-done run read %d item exports, want 0", notDone.itemExportCall)
	}

	// Missing run_id is invalid input and never reaches the run lookup.
	invalid := &fakeQueries{}
	e = newRecords(t, invalid)
	if _, err := e.ExportReconciliationItemsCSV(context.Background(), api.ReconciliationItemQuery{RunID: "  "}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("missing run id err = %v, want ErrInvalidRequest", err)
	}
	if invalid.runCalls != 0 || invalid.itemExportCall != 0 {
		t.Fatalf("invalid item export reached store: runCalls=%d itemCalls=%d", invalid.runCalls, invalid.itemExportCall)
	}

	// A store failure on the run lookup is classified, not swallowed.
	broken := newRecords(t, &fakeQueries{runErr: errors.New("db down")})
	if _, err := broken.ExportReconciliationItemsCSV(context.Background(), api.ReconciliationItemQuery{RunID: "run-1"}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("run lookup failure err = %v, want ErrStoreUnavailable", err)
	}

	// Over-cap items: refused before rendering.
	items := make([]api.ReconciliationItem, api.MaxExportRows+1)
	for i := range items {
		items[i] = api.ReconciliationItem{ID: "item", RunID: "run-1"}
	}
	over := newRecords(t, &fakeQueries{
		run:      api.ReconciliationRun{ID: "run-1", Status: "done"},
		itemPage: api.ReconciliationItemPage{Items: items},
	})
	if out, err := over.ExportReconciliationItemsCSV(context.Background(), api.ReconciliationItemQuery{RunID: "run-1"}); !errors.Is(err, api.ErrLimitExceeded) || out != nil {
		t.Fatalf("over-cap items export = %d bytes, err %v; want nil + ErrLimitExceeded", len(out), err)
	}
}

func TestExports_StoreErrorsAreClassified(t *testing.T) {
	records := newRecords(t, &fakeQueries{exportErr: errors.New("connection refused")})
	if _, err := records.ExportOrdersCSV(context.Background(), api.PaymentOrderQuery{}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("raw export store error = %v, want ErrStoreUnavailable", err)
	}
	preserved := newRecords(t, &fakeQueries{exportErr: api.ErrNotFound})
	if _, err := preserved.ExportReconciliationsCSV(context.Background(), api.ReconciliationQuery{}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("classified export store error = %v, want ErrNotFound preserved", err)
	}
}
