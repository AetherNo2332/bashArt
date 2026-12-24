package internal

import (
	"errors"
	"testing"

	"bashart/backend/capability/billing/api"
)

func TestNormalizeLedgerQuery(t *testing.T) {
	query, err := NormalizeLedgerQuery(api.LedgerQuery{
		UserID: " u1 ", EntryType: " income ", From: " 2026-12-01 ", To: "2026-12-15",
	})
	if err != nil {
		t.Fatalf("valid query: %v", err)
	}
	if query.UserID != "u1" || query.EntryType != "income" || query.From != "2026-12-01" || query.To != "2026-12-15" {
		t.Fatalf("normalized = %+v", query)
	}
	if query.Page != 1 || query.PageSize != api.DefaultPageSize {
		t.Fatalf("defaults = page %d size %d", query.Page, query.PageSize)
	}
	explicit, err := NormalizeLedgerQuery(api.LedgerQuery{Page: 2, PageSize: api.MaxPageSize})
	if err != nil || explicit.Page != 2 || explicit.PageSize != api.MaxPageSize {
		t.Fatalf("explicit page = %+v err %v", explicit, err)
	}
	for _, bad := range []api.LedgerQuery{
		{From: "2026/12/01"},
		{From: "2026-02-30"},
		{To: "2026-12-01x"},
		{From: "2026-12-15", To: "2026-12-14"},
		{Page: -1},
		{PageSize: -1},
		{PageSize: api.MaxPageSize + 1},
	} {
		if _, err := NormalizeLedgerQuery(bad); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("query %+v error = %v, want ErrInvalidRequest", bad, err)
		}
	}
}

func TestNormalizeRedeemQueries(t *testing.T) {
	for _, status := range []string{"", " active ", "redeemed", " disabled ", " expired "} {
		query, err := NormalizeRedeemBatchQuery(api.RedeemBatchQuery{Status: status})
		if err != nil {
			t.Fatalf("batch status %q: %v", status, err)
		}
		if query.Page != 1 || query.PageSize != api.DefaultPageSize {
			t.Fatalf("batch defaults = %+v", query)
		}
	}
	for _, status := range []string{"", " redeemed ", "unredeemed"} {
		query, err := NormalizeRedeemCodeQuery(api.RedeemCodeQuery{Status: status})
		if err != nil {
			t.Fatalf("code status %q: %v", status, err)
		}
		if query.Page != 1 || query.PageSize != api.DefaultPageSize {
			t.Fatalf("code defaults = %+v", query)
		}
	}
	if _, err := NormalizeRedeemBatchQuery(api.RedeemBatchQuery{Status: "bogus"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("bad batch status error = %v, want ErrInvalidRequest", err)
	}
	if _, err := NormalizeRedeemBatchQuery(api.RedeemBatchQuery{PageSize: api.MaxPageSize + 1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("oversized batch page error = %v, want ErrInvalidRequest", err)
	}
	if _, err := NormalizeRedeemCodeQuery(api.RedeemCodeQuery{Status: "active"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("bad code status error = %v, want ErrInvalidRequest", err)
	}
	if _, err := NormalizeRedeemCodeQuery(api.RedeemCodeQuery{Page: -1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("negative code page error = %v, want ErrInvalidRequest", err)
	}
}

func TestNormalizeBatchID(t *testing.T) {
	id, err := NormalizeBatchID(" b1 ")
	if err != nil || id != "b1" {
		t.Fatalf("batch id = %q err %v", id, err)
	}
	if _, err := NormalizeBatchID("  "); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("blank batch id error = %v, want ErrInvalidRequest", err)
	}
}

func TestStoreError(t *testing.T) {
	if StoreError(nil) != nil {
		t.Fatal("nil error wrapped")
	}
	if err := StoreError(api.ErrNotFound); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("classified error = %v, want ErrNotFound", err)
	}
	if err := StoreError(errors.New("driver exploded")); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("raw error = %v, want ErrStoreUnavailable", err)
	}
}
