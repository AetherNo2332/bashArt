package internal

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
)

// TestValidateActor_TrimsAndRejectsBlank proves the administrator actor is
// normalized before it reaches a write or an audit row, and a missing actor is
// a classified bad request.
func TestValidateActor_TrimsAndRejectsBlank(t *testing.T) {
	actor, err := ValidateActor("  admin-1  ")
	if err != nil || actor != "admin-1" {
		t.Fatalf("actor = %q err=%v, want admin-1", actor, err)
	}
	for _, blank := range []string{"", "   ", "\t\n"} {
		if _, err := ValidateActor(blank); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("blank actor %q err = %v, want ErrInvalidRequest", blank, err)
		}
	}
}

// TestAuditEntry_CarriesActorActionTargetAndMetadata proves the one builder of
// an administrator governance entry fills the billing-aligned shape: actor,
// action, target, summary, one shared request/trace identity from NewID and the
// UTC capability clock.
func TestAuditEntry_CarriesActorActionTargetAndMetadata(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.FixedZone("CST", 8*3600))
	calls := 0
	entry, err := AuditEntry("admin-1", ActionAdminOrderClose, TargetTypeOrder, " order-1 ",
		"admin close order order-1: pending -> closed",
		StatusMetadata("pending", "closed", "testpay", map[string]string{"trade_no": "  ", "empty": ""}),
		now, func() (string, error) {
			calls++
			return "req-1", nil
		})
	if err != nil {
		t.Fatalf("audit entry: %v", err)
	}
	if calls != 1 || entry.ActorUserID != "admin-1" || entry.Action != ActionAdminOrderClose ||
		entry.TargetType != TargetTypeOrder || entry.TargetID != "order-1" ||
		entry.Summary != "admin close order order-1: pending -> closed" {
		t.Fatalf("entry = %+v (newID calls %d)", entry, calls)
	}
	if entry.RequestID != "req-1" || entry.TraceID != "req-1" {
		t.Fatalf("request/trace = %q/%q, want req-1", entry.RequestID, entry.TraceID)
	}
	if !entry.CreatedAt.Equal(now.UTC()) || entry.CreatedAt.Location() != time.UTC {
		t.Fatalf("created at = %v, want UTC %v", entry.CreatedAt, now.UTC())
	}
	if entry.Metadata["from_status"] != "pending" || entry.Metadata["to_status"] != "closed" ||
		entry.Metadata["provider"] != "testpay" {
		t.Fatalf("metadata = %+v", entry.Metadata)
	}
	if _, ok := entry.Metadata["trade_no"]; ok {
		t.Fatalf("blank optional metadata key survived: %+v", entry.Metadata)
	}
	if _, ok := entry.Metadata["empty"]; ok {
		t.Fatalf("empty optional metadata key survived: %+v", entry.Metadata)
	}

	failing := errors.New("id generator down")
	if _, err := AuditEntry("admin-1", ActionAdminOrderQuery, TargetTypeOrder, "order-1", "sum", nil, now, func() (string, error) {
		return "", failing
	}); !errors.Is(err, failing) {
		t.Fatalf("id failure err = %v, want the generator error", err)
	}
}
