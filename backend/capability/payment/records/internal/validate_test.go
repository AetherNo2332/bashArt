package internal

import (
	"errors"
	"testing"

	"bashart/backend/capability/payment/api"
)

func TestNormalizeOrderQuery_DefaultsAndBounds(t *testing.T) {
	query, err := NormalizeOrderQuery(api.PaymentOrderQuery{})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if query.TimeField != "created" || query.Page != 1 || query.PageSize != api.DefaultPageSize {
		t.Fatalf("query = %+v", query)
	}
	if _, err := NormalizeOrderQuery(api.PaymentOrderQuery{PageSize: api.MaxPageSize + 1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("oversize page size err = %v", err)
	}
	if _, err := NormalizeOrderQuery(api.PaymentOrderQuery{TimeField: "unknown"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("unknown time field err = %v", err)
	}
}

func TestNormalizeRange_RejectsBadDates(t *testing.T) {
	for _, pair := range [][2]string{{"2026-13-01", ""}, {"", "2026-1-1"}, {"2026-12-18", "2026-12-01"}} {
		if _, _, err := normalizeRange(pair[0], pair[1]); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("range %v err = %v, want ErrInvalidRequest", pair, err)
		}
	}
	if from, to, err := normalizeRange(" 2026-12-01 ", " 2026-12-18 "); err != nil || from != "2026-12-01" || to != "2026-12-18" {
		t.Fatalf("valid range = %q %q err=%v", from, to, err)
	}
}

// TestNormalizeOrderExport_IgnoresPaginationAndKeepsFilters proves the export
// normalizer reuses every list filter but never validates or forwards page /
// page_size: an out-of-range page pair is ignored instead of rejected.
func TestNormalizeOrderExport_IgnoresPaginationAndKeepsFilters(t *testing.T) {
	query, err := NormalizeOrderExport(api.PaymentOrderQuery{
		Status: " paid ", Keyword: " k ", Provider: " testpay ", TimeField: " credited ",
		From: "2026-12-01", To: "2026-12-18", Page: -7, PageSize: 99999,
	})
	if err != nil {
		t.Fatalf("normalize export: %v", err)
	}
	if query.Status != "paid" || query.Keyword != "k" || query.Provider != "testpay" || query.TimeField != "credited" ||
		query.From != "2026-12-01" || query.To != "2026-12-18" {
		t.Fatalf("filters not normalized: %+v", query)
	}
	if query.Page != 0 || query.PageSize != 0 {
		t.Fatalf("export kept pagination: page=%d pageSize=%d, want 0/0", query.Page, query.PageSize)
	}
	defaulted, err := NormalizeOrderExport(api.PaymentOrderQuery{})
	if err != nil || defaulted.TimeField != "created" || defaulted.Page != 0 || defaulted.PageSize != 0 {
		t.Fatalf("defaulted export = %+v err=%v", defaulted, err)
	}
	for name, bad := range map[string]api.PaymentOrderQuery{
		"time field": {TimeField: "updated"},
		"from date":  {From: "2026/12/01"},
		"to date":    {To: "2026-02-30"},
		"reversed":   {From: "2026-12-18", To: "2026-12-01"},
	} {
		if _, err := NormalizeOrderExport(bad); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("%s err = %v, want ErrInvalidRequest", name, err)
		}
	}
	// The paginated list query still rejects out-of-range pagination.
	if _, err := NormalizeOrderQuery(api.PaymentOrderQuery{PageSize: api.MaxPageSize + 1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("list oversize page err = %v, want ErrInvalidRequest", err)
	}
}

// TestNormalizeReconciliationExport_IgnoresPagination proves the run export
// normalizer keeps the status/day filters and ignores pagination.
func TestNormalizeReconciliationExport_IgnoresPagination(t *testing.T) {
	query, err := NormalizeReconciliationExport(api.ReconciliationQuery{
		Status: " done ", From: " 2026-12-01 ", To: " 2026-12-18 ", Page: -1, PageSize: -9,
	})
	if err != nil {
		t.Fatalf("normalize run export: %v", err)
	}
	if query.Status != "done" || query.From != "2026-12-01" || query.To != "2026-12-18" || query.Page != 0 || query.PageSize != 0 {
		t.Fatalf("run export query = %+v", query)
	}
	for name, bad := range map[string]api.ReconciliationQuery{
		"bad from":   {From: "2026-13-01"},
		"bad to":     {To: "2026-1-1"},
		"reversed":   {From: "2026-12-18", To: "2026-12-01"},
		"bad status": {Status: "archived"},
	} {
		if _, err := NormalizeReconciliationExport(bad); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("%s err = %v, want ErrInvalidRequest", name, err)
		}
	}
	if _, err := NormalizeReconciliationQuery(api.ReconciliationQuery{Status: "archived"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("list bad status err = %v, want ErrInvalidRequest", err)
	}
	if _, err := NormalizeReconciliationQuery(api.ReconciliationQuery{PageSize: api.MaxPageSize + 1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("list oversize page err = %v, want ErrInvalidRequest", err)
	}
}

// TestNormalizeReconciliationItemExport_RequiresRunAndIgnoresPagination proves
// the item export requires the run id, trims the exact kind filter, ignores
// pagination and rejects a missing run id.
func TestNormalizeReconciliationItemExport_RequiresRunAndIgnoresPagination(t *testing.T) {
	query, err := NormalizeReconciliationItemExport(api.ReconciliationItemQuery{
		RunID: " run-1 ", Result: " missing_order ", Page: -4, PageSize: 4242,
	})
	if err != nil {
		t.Fatalf("normalize item export: %v", err)
	}
	if query.RunID != "run-1" || query.Result != "missing_order" || query.Page != 0 || query.PageSize != 0 {
		t.Fatalf("item export query = %+v", query)
	}
	// result is a closed vocabulary: an unknown kind is rejected as invalid.
	if _, err := NormalizeReconciliationItemExport(api.ReconciliationItemQuery{RunID: "run-1", Result: "vendor_custom_kind"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("unknown kind err = %v, want ErrInvalidRequest", err)
	}
	if _, err := NormalizeReconciliationItemExport(api.ReconciliationItemQuery{RunID: "  "}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("missing run id err = %v, want ErrInvalidRequest", err)
	}
	if _, err := NormalizeReconciliationItemQuery(api.ReconciliationItemQuery{RunID: "run-1", Page: -1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("list negative page err = %v, want ErrInvalidRequest", err)
	}
}
