package store

import (
	"context"
	"testing"

	"bashart/backend/capability/billing/api"
)

// TestSQLite_TotalsByUserIDs_ClassifiesRechargeAndConsumption pins the U5
// ledger aggregation on a real database: recharge sums only payment_topup,
// consumption nets order_settle against order_refund; bonus, redeem, grant and
// commission entries do not count as recharge.
func TestSQLite_TotalsByUserIDs_ClassifiesRechargeAndConsumption(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()

	seed := func(id, userID, entryType string, amount int64, reference string) {
		seed(t, db, `INSERT INTO credit_ledger_entries
			(id, user_id, entry_type, amount_microcredits, available_after, reserved_after,
			 reference_key, order_id, actor_user_id, memo, created_at)
			VALUES (?, ?, ?, ?, 0, 0, ?, '', 'test', '', ?)`,
			id, userID, entryType, amount, reference, fixedAt.Format("2006-01-02 15:04:05.000000000"))
	}

	// u1: 700 top-up; 300 settled, 100 refunded; excluded income/bonus types.
	seed("e1", "u1", api.EntryTypePaymentTopup, 700, "payment:t1")
	seed("e2", "u1", api.EntryTypeOrderSettle, 300, "order:o1:settle")
	seed("e3", "u1", api.EntryTypeOrderRefund, 100, "order:o1:refund")
	seed("e4", "u1", "admin_grant", 500, "admin_grant:g1")
	seed("e5", "u1", "redeem", 200, "redeem:r1")
	seed("e6", "u1", "checkin_bonus", 50, "checkin:b1")
	seed("e7", "u1", "signup_bonus", 40, "signup:b1")
	seed("e8", "u1", "referral_commission", 30, "commission:c1")
	// u2: one settled order, no recharge.
	seed("e9", "u2", api.EntryTypeOrderSettle, 50, "order:o2:settle")

	totals, err := s.TotalsByUserIDs(ctx, []string{"u1", "u2", "u3", " u1 "})
	if err != nil {
		t.Fatalf("totals: %v", err)
	}
	u1 := totals["u1"]
	if u1.RechargedMicrocredits.Int64() != 700 || u1.ConsumedMicrocredits.Int64() != 200 {
		t.Fatalf("u1 totals = %+v, want recharge 700 consumed 200", u1)
	}
	u2 := totals["u2"]
	if u2.RechargedMicrocredits.Int64() != 0 || u2.ConsumedMicrocredits.Int64() != 50 {
		t.Fatalf("u2 totals = %+v, want recharge 0 consumed 50", u2)
	}
	u3 := totals["u3"]
	if u3.RechargedMicrocredits.Int64() != 0 || u3.ConsumedMicrocredits.Int64() != 0 {
		t.Fatalf("u3 totals = %+v, want zero", u3)
	}
}
