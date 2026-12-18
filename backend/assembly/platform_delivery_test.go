package assembly

import (
	"context"
	"errors"
	"strings"
	"testing"

	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
	dramaapi "bashart/backend/modules/drama/api"
)

// deliveryTestIdentity is a narrow identitySubjectReader: it records the owner
// lookup and can inject a resolution failure.
type deliveryTestIdentity struct {
	err   error
	calls int
}

func (i *deliveryTestIdentity) TaskPrincipal(_ context.Context, userID string) (identityapi.Principal, error) {
	i.calls++
	if i.err != nil {
		return identityapi.Principal{}, i.err
	}
	return identityapi.Principal{UserID: userID}, nil
}

// deliveryTestDrama implements dramaDeliveryPort for the sink tests.
type deliveryTestDrama struct {
	err    error
	calls  int
	caller dramaapi.Caller
	workID string
}

func (d *deliveryTestDrama) ReconcileWork(_ context.Context, caller dramaapi.Caller, workID string) ([]dramaapi.JobResultOutcome, error) {
	d.calls++
	d.caller = caller
	d.workID = workID
	return nil, d.err
}

// TestPlatformDeliverySinks_PropagateDramaErrors proves the Drama reconciler
// refusals are no longer converted to nil.
func TestPlatformDeliverySinks_PropagateDramaErrors(t *testing.T) {
	ctx := context.Background()
	generic := errors.New("drama store unavailable")
	cases := []struct {
		name string
		err  error
	}{
		{"denied", dramaapi.ErrDenied},
		{"invalid", dramaapi.ErrInvalid},
		{"conflict", dramaapi.ErrConflict},
		{"deferred", dramaapi.ErrDeferred},
		{"confirmation_required", dramaapi.ErrConfirmationRequired},
		{"generic", generic},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			identity := &deliveryTestIdentity{}
			drama := &deliveryTestDrama{err: tc.err}
			sink := &platformDramaDeliverySink{identity: identity, drama: drama}
			completion := taskapi.Completion{OwnerUserID: "user-1", BusinessRef: "work-1"}
			err := sink.Deliver(ctx, "task-1", completion)
			if err == nil {
				t.Fatalf("Deliver returned nil for %v; the outbox would mark the task delivered", tc.err)
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("Deliver error = %v, want wrapping %v", err, tc.err)
			}
			if !strings.Contains(err.Error(), "task-1") {
				t.Fatalf("Deliver error = %q, want the task id for outbox diagnostics", err)
			}
			if drama.calls != 1 || drama.caller.UserID != "user-1" || drama.workID != "work-1" {
				t.Fatalf("ReconcileWork calls=%d caller=%+v work=%q", drama.calls, drama.caller, drama.workID)
			}
			if identity.calls != 1 {
				t.Fatalf("identity calls = %d, want 1", identity.calls)
			}
		})
	}
}

func TestPlatformDeliverySinks_DramaTrustFailure(t *testing.T) {
	ctx := context.Background()
	identityErr := errors.New("identity store unavailable")
	identity := &deliveryTestIdentity{err: identityErr}
	drama := &deliveryTestDrama{}
	sink := &platformDramaDeliverySink{identity: identity, drama: drama}
	err := sink.Deliver(ctx, "task-1", taskapi.Completion{OwnerUserID: "user-1", BusinessRef: "work-1"})
	if !errors.Is(err, identityErr) || drama.calls != 0 {
		t.Fatalf("Deliver err=%v drama calls=%d, want wrapped identity error and no ReconcileWork", err, drama.calls)
	}
	if err := sink.Deliver(ctx, "task-1", taskapi.Completion{OwnerUserID: "user-1"}); err == nil || drama.calls != 0 {
		t.Fatalf("missing work ref err=%v calls=%d, want error before ReconcileWork", err, drama.calls)
	}
}

// The Workbench sink has no downstream write to fail: Workbench reads terminal
// state directly from Task snapshots, so its explicit no-op acknowledgement is
// the complete consumer action and remains nil by contract.
func TestPlatformDeliverySinks_WorkbenchIsExplicitAck(t *testing.T) {
	if err := (platformWorkbenchDeliverySink{}).Deliver(context.Background(), "task-1", taskapi.Completion{Status: "succeeded"}); err != nil {
		t.Fatalf("workbench explicit ack = %v, want nil", err)
	}
}

// Unwired sinks fail closed instead of acknowledging.
func TestPlatformDeliverySinks_UnwiredFailClosed(t *testing.T) {
	ctx := context.Background()
	completion := taskapi.Completion{OwnerUserID: "user-1", BusinessRef: "ref-1"}
	if err := (&platformDramaDeliverySink{}).Deliver(ctx, "task-1", completion); err == nil {
		t.Fatal("unwired drama sink acknowledged delivery")
	}
}
