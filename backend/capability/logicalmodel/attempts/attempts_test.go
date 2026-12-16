package attempts

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/logicalmodel/api"
)

type memoryAttempts struct {
	byID map[string]api.RouteAttempt
}

func newMemory() *memoryAttempts { return &memoryAttempts{byID: map[string]api.RouteAttempt{}} }
func (m *memoryAttempts) InsertAttempt(_ context.Context, a api.RouteAttempt) (api.RouteAttempt, error) {
	for _, old := range m.byID {
		if old.TaskID == a.TaskID && old.RouteRun == a.RouteRun && old.AttemptNumber == a.AttemptNumber {
			return old, nil
		}
	}
	if a.ID == "" {
		a.ID = "attempt-1"
	}
	m.byID[a.ID] = a
	return a, nil
}
func (m *memoryAttempts) AttemptByID(_ context.Context, id string) (api.RouteAttempt, error) {
	if a, ok := m.byID[id]; ok {
		return a, nil
	}
	return api.RouteAttempt{}, api.ErrNotFound
}
func (m *memoryAttempts) LatestAttempt(_ context.Context, taskID string, run int) (api.RouteAttempt, error) {
	var latest api.RouteAttempt
	for _, a := range m.byID {
		if a.TaskID == taskID && a.RouteRun == run && a.AttemptNumber > latest.AttemptNumber {
			latest = a
		}
	}
	if latest.ID == "" {
		return api.RouteAttempt{}, api.ErrNotFound
	}
	return latest, nil
}
func (m *memoryAttempts) UpdateAttempt(_ context.Context, a api.RouteAttempt, expected api.DispatchState) error {
	if current, ok := m.byID[a.ID]; !ok || current.DispatchState != expected {
		return api.ErrConflict
	}
	m.byID[a.ID] = a
	return nil
}

func newOps(t *testing.T) (*T, *memoryAttempts) {
	t.Helper()
	store := newMemory()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	ops, err := New(Deps{Store: store, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return ops, store
}

func TestAdvance_OnlyLegalTransitionsAndAcceptedNeedsProviderID(t *testing.T) {
	ops, _ := newOps(t)
	ctx := context.Background()
	a, err := ops.Start(ctx, api.RouteAttempt{ID: "a1", TaskID: "t1", RouteRun: 0, AttemptNumber: 1})
	if err != nil || a.DispatchState != api.DispatchNotSent {
		t.Fatalf("begin = %+v err=%v", a, err)
	}
	if _, err := ops.Advance(ctx, "a1", api.DispatchAccepted, "p1", "", ""); !errors.Is(err, api.ErrInvalidState) {
		t.Fatalf("not_sent -> accepted = %v", err)
	}
	if _, err := ops.Advance(ctx, "a1", api.DispatchSubmissionUnknown, "", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.Advance(ctx, "a1", api.DispatchAccepted, "", "", ""); !errors.Is(err, api.ErrRouteDispatchUncertain) {
		t.Fatalf("accepted without provider id = %v", err)
	}
	if _, err := ops.Advance(ctx, "a1", api.DispatchAccepted, "provider-1", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.Advance(ctx, "a1", api.DispatchRejectedNoJob, "", "", ""); !errors.Is(err, api.ErrInvalidState) {
		t.Fatalf("terminal transition = %v", err)
	}
}

func TestRecover_StaleWorkerUncertaintyRule(t *testing.T) {
	ops, store := newOps(t)
	ctx := context.Background()
	_, _ = ops.Start(ctx, api.RouteAttempt{ID: "a1", TaskID: "t1", RouteRun: 0, AttemptNumber: 1})
	_ = store.UpdateAttempt(ctx, api.RouteAttempt{ID: "a1", TaskID: "t1", RouteRun: 0, AttemptNumber: 1,
		DispatchState: api.DispatchSubmissionUnknown, ProviderRequestID: ""}, api.DispatchNotSent)
	if _, _, err := ops.Recover(ctx, "t1", 0, 2); !errors.Is(err, api.ErrRouteDispatchUncertain) {
		t.Fatalf("attempts>1 with no provider id = %v", err)
	}
	_ = store.UpdateAttempt(ctx, api.RouteAttempt{ID: "a1", TaskID: "t1", RouteRun: 0, AttemptNumber: 1,
		DispatchState: api.DispatchAccepted, ProviderRequestID: "provider-1"}, api.DispatchSubmissionUnknown)
	got, skip, err := ops.Recover(ctx, "t1", 0, 2)
	if err != nil || !skip || got.ProviderRequestID != "provider-1" {
		t.Fatalf("accepted recovery = %+v skip=%v err=%v", got, skip, err)
	}
	if _, _, err := ops.Recover(ctx, "missing", 0, 1); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing attempt = %v", err)
	}
}
