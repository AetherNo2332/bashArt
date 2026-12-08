package drama

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestOrderSpendByStatus(t *testing.T) {
	cases := []struct {
		name    string
		order   model.BillingOrder
		charged int64
		held    int64
		settled bool
	}{
		{"settled counts actual", model.BillingOrder{Status: model.BillingStatusSettled, AmountMicrocredits: 100, ActualAmountMicrocredits: 70}, 70, 0, true},
		{"refunded counts zero", model.BillingOrder{Status: model.BillingStatusRefunded, AmountMicrocredits: 100}, 0, 0, true},
		{"held until terminal", model.BillingOrder{Status: model.BillingStatusReserved, AmountMicrocredits: 100}, 0, 100, false},
		{"uncertain still held", model.BillingOrder{Status: model.BillingStatusUncertain, AmountMicrocredits: 40}, 0, 40, false},
	}
	for _, tc := range cases {
		charged, held, settled := OrderSpend(tc.order)
		if charged != tc.charged || held != tc.held || settled != tc.settled {
			t.Fatalf("%s: got (%d,%d,%v), want (%d,%d,%v)", tc.name, charged, held, settled, tc.charged, tc.held, tc.settled)
		}
	}
}

func TestTaskFinishedAtFallsBackToUpdate(t *testing.T) {
	completed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	updated := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	if got := TaskFinishedAt(&model.Task{CompletedAt: &completed, UpdatedAt: updated}); !got.Equal(completed) {
		t.Fatalf("completed task = %v, want %v", got, completed)
	}
	if got := TaskFinishedAt(&model.Task{UpdatedAt: updated}); !got.Equal(updated) {
		t.Fatalf("task without completion = %v, want %v", got, updated)
	}
}
