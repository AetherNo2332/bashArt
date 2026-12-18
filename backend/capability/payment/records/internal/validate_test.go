package internal

import (
	"errors"
	"testing"

	"bashart/backend/capability/payment/api"
)

func TestNormalizeOrderQuery_DefaultsAndBounds(t *testing.T) {
	query, err := NormalizeOrderQuery(api.OrderQuery{})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if query.TimeField != "created" || query.Page != 1 || query.PageSize != api.DefaultPageSize {
		t.Fatalf("query = %+v", query)
	}
	if _, err := NormalizeOrderQuery(api.OrderQuery{PageSize: api.MaxPageSize + 1}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("oversize page size err = %v", err)
	}
	if _, err := NormalizeOrderQuery(api.OrderQuery{TimeField: "unknown"}); !errors.Is(err, api.ErrInvalidRequest) {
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
