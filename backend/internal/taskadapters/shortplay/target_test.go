package shortplay

import (
	"testing"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

func validShortplayGrant(now time.Time) identity.Grant {
	return identity.Grant{
		ID:           "grant-1",
		Subject:      "user-a",
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"},
		Target:       Target("shortplay-a"),
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        1,
		ExpiresAt:    now.Add(time.Hour),
	}
}

func TestTargetAndSubmissionUseShortplayConsumer(t *testing.T) {
	target := Target(" shortplay-a ")
	if target.Kind != KindShortplay || target.ID != "shortplay-a" {
		t.Fatalf("target = %+v", target)
	}
	submission := Submission("shortplay-a", "canvas_text", task.Spec{Operation: "text"}, task.IdempotencyKey{
		OperationID: "op-1", ClientID: "client-1",
	})
	if submission.Consumer != ConsumerShortplay || submission.Target != target || submission.Kind != "canvas_text" {
		t.Fatalf("submission = %+v", submission)
	}
}

func TestBindingBuildsControlRowFromGrant(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	grant := validShortplayGrant(now)
	binding, err := Binding(&model.Task{ID: "task-1", UserID: "user-a"}, grant, now)
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	if binding.TaskID != "task-1" || binding.OwnerID != "user-a" || binding.TargetKind != string(KindShortplay) ||
		binding.TargetID != "shortplay-a" || binding.ConsumerKind != string(ConsumerShortplay) {
		t.Fatalf("binding = %+v", binding)
	}
	if _, err := Binding(&model.Task{ID: "task-1", UserID: "user-b"}, grant, now); err == nil {
		t.Fatal("cross-account binding must fail")
	}
	if _, err := Binding(nil, grant, now); err == nil {
		t.Fatal("nil task row must fail")
	}
}

func TestBindingRejectsNonShortplayTarget(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	grant := validShortplayGrant(now)
	grant.Target = identity.ResourceRef{Kind: "canvas", ID: "canvas-1"}
	if _, err := Binding(&model.Task{ID: "task-1", UserID: "user-a"}, grant, now); err == nil {
		t.Fatal("non-shortplay target must fail")
	}
}
