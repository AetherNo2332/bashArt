package cancel

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
)

type fakeStore struct {
	task               api.ExecutionTask
	loadErr            error
	finishResult       bool
	requestResult      bool
	finishCalls        int
	requestCalls       int
	lastFromStatus     string
	lastEpoch          int64
	lastActor          string
	lastReason         string
	lastProviderAccept bool
	finishErr          error
	requestErr         error
}

func (s *fakeStore) LoadExecution(context.Context, string) (api.ExecutionTask, error) {
	if s.loadErr != nil {
		return api.ExecutionTask{}, s.loadErr
	}
	return s.task, nil
}

func (s *fakeStore) FinishCanceled(_ context.Context, _ string, epoch int64, fromStatus, actor, reason string, _ time.Time) (bool, error) {
	s.finishCalls++
	s.lastEpoch, s.lastFromStatus, s.lastActor, s.lastReason = epoch, fromStatus, actor, reason
	return s.finishResult, s.finishErr
}

func (s *fakeStore) RequestCancel(_ context.Context, _ string, epoch int64, actor, reason string, providerAccepted bool, _ time.Time) (bool, error) {
	s.requestCalls++
	s.lastEpoch, s.lastActor, s.lastReason, s.lastProviderAccept = epoch, actor, reason, providerAccepted
	return s.requestResult, s.requestErr
}

type fakeAuthorizer struct {
	calls          int
	err            error
	lastCapability string
}

func (a *fakeAuthorizer) AuthorizeCancel(_ context.Context, _ api.Principal, _ api.Target, _ string, capability string) error {
	a.calls++
	a.lastCapability = capability
	return a.err
}

func fixture() (*T, *fakeStore, *fakeAuthorizer, time.Time) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{finishResult: true, requestResult: true, task: api.ExecutionTask{
		TaskID: "task-1", UserID: "user-1", OwnerKind: "user", ConsumerKind: "workbench",
		TargetKind: "workbench", TargetID: "user-1", BillingOrderID: "order-1",
		Status: "queued", TaskEpoch: 3, BindingEpoch: 3,
	}}
	auth := &fakeAuthorizer{}
	svc, err := New(Deps{Store: store, Authorizer: auth, Now: func() time.Time { return now }})
	if err != nil {
		panic(err)
	}
	return svc, store, auth, now
}

func owner() api.Principal {
	return api.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user"}
}

func TestCancel_QueuedBecomesTerminal(t *testing.T) {
	svc, store, auth, _ := fixture()
	handle, err := svc.Cancel(context.Background(), owner(), "task-1", "not needed")
	if err != nil {
		t.Fatal(err)
	}
	if handle.Status != "canceled" || !handle.CancelRequested || handle.TaskID != "task-1" || handle.OrderID != "order-1" {
		t.Fatalf("handle=%+v", handle)
	}
	if store.finishCalls != 1 || store.lastFromStatus != "queued" || store.lastEpoch != 3 ||
		store.lastActor != "user-1" || store.lastReason != "not needed" || store.requestCalls != 0 {
		t.Fatalf("store finish=%d req=%d %+v", store.finishCalls, store.requestCalls, store)
	}
	if auth.calls != 1 {
		t.Fatalf("authorizer calls=%d", auth.calls)
	}
	if auth.lastCapability != identityWriteCapability {
		t.Fatalf("authorizer received capability %q, want identity permission %q",
			auth.lastCapability, identityWriteCapability)
	}
}

func TestCancel_RunningLiveLeaseRecordsRequest(t *testing.T) {
	for _, tc := range []struct {
		name, provider string
		wantStatus     string
	}{
		{"not accepted", "", ""},
		{"provider accepted", "provider-1", "requested"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, store, _, now := fixture()
			store.task.Status = "running"
			store.task.LeaseOwner = "worker-1"
			store.task.LeaseExpiresAt = now.Add(time.Minute)
			store.task.ProviderRequestID = tc.provider
			handle, err := svc.Cancel(context.Background(), owner(), "task-1", "")
			if err != nil {
				t.Fatal(err)
			}
			if handle.Status != "running" || !handle.CancelRequested || handle.ProviderCancelStatus != tc.wantStatus {
				t.Fatalf("handle=%+v", handle)
			}
			if store.requestCalls != 1 || store.finishCalls != 0 || store.lastProviderAccept != (tc.provider != "") {
				t.Fatalf("store req=%d finish=%d providerAccepted=%v", store.requestCalls, store.finishCalls, store.lastProviderAccept)
			}
		})
	}
}

func TestCancel_RunningExpiredLeaseIsTerminal(t *testing.T) {
	svc, store, _, now := fixture()
	store.task.Status = "running"
	store.task.LeaseOwner = "worker-1"
	store.task.LeaseExpiresAt = now.Add(-time.Second)
	handle, err := svc.Cancel(context.Background(), owner(), "task-1", "owner gave up")
	if err != nil {
		t.Fatal(err)
	}
	if handle.Status != "canceled" || !handle.CancelRequested {
		t.Fatalf("handle=%+v", handle)
	}
	if store.finishCalls != 1 || store.lastFromStatus != "running" || store.requestCalls != 0 {
		t.Fatalf("finish=%d from=%q request=%d", store.finishCalls, store.lastFromStatus, store.requestCalls)
	}
}

func TestCancel_CrossAccountAndDeniedAuthorization(t *testing.T) {
	svc, store, auth, _ := fixture()
	other := owner()
	other.UserID = "user-2"
	if _, err := svc.Cancel(context.Background(), other, "task-1", ""); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("cross-account err=%v", err)
	}
	if auth.calls != 0 || store.finishCalls != 0 || store.requestCalls != 0 {
		t.Fatalf("cross-account reached auth=%d finish=%d request=%d", auth.calls, store.finishCalls, store.requestCalls)
	}
	auth.err = fmt.Errorf("%w: owner changed", api.ErrDenied)
	if _, err := svc.Cancel(context.Background(), owner(), "task-1", ""); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("denied err=%v", err)
	}
	if store.finishCalls != 0 || store.requestCalls != 0 {
		t.Fatal("denied cancel reached the store")
	}
}

// A non-denial failure from the authorizer (notably an identity persistence
// outage) is returned unchanged: cancel must not turn it into ErrDenied.
func TestCancel_AuthorizerFailureOtherThanDeniedIsPreserved(t *testing.T) {
	svc, store, auth, _ := fixture()
	unavailable := errors.New("identity store unavailable")
	auth.err = unavailable
	_, err := svc.Cancel(context.Background(), owner(), "task-1", "")
	if !errors.Is(err, unavailable) {
		t.Fatalf("original authorizer failure was not preserved: %v", err)
	}
	if errors.Is(err, api.ErrDenied) {
		t.Fatalf("authorizer failure was folded into ErrDenied: %v", err)
	}
	if auth.calls != 1 || auth.lastCapability != identityWriteCapability {
		t.Fatalf("authorizer calls=%d capability=%q", auth.calls, auth.lastCapability)
	}
	if store.finishCalls != 0 || store.requestCalls != 0 {
		t.Fatal("failed authorization reached the store")
	}
}

func TestCancel_TerminalConflictAndReplays(t *testing.T) {
	for _, status := range []string{"succeeded", "failed"} {
		t.Run(status, func(t *testing.T) {
			svc, store, _, _ := fixture()
			store.task.Status = status
			if _, err := svc.Cancel(context.Background(), owner(), "task-1", ""); !errors.Is(err, api.ErrConflict) {
				t.Fatalf("%s cancel err=%v", status, err)
			}
			if store.finishCalls != 0 || store.requestCalls != 0 {
				t.Fatal("terminal cancel reached the store")
			}
		})
	}
	t.Run("already canceled", func(t *testing.T) {
		svc, store, auth, _ := fixture()
		store.task.Status = "canceled"
		handle, err := svc.Cancel(context.Background(), owner(), "task-1", "")
		if err != nil || !handle.Replayed || handle.Status != "canceled" {
			t.Fatalf("handle=%+v err=%v", handle, err)
		}
		if store.finishCalls != 0 || store.requestCalls != 0 || auth.calls != 1 {
			t.Fatalf("replay finish=%d request=%d auth=%d", store.finishCalls, store.requestCalls, auth.calls)
		}
	})
	t.Run("already requested running", func(t *testing.T) {
		svc, store, _, now := fixture()
		store.task.Status = "running"
		store.task.LeaseOwner = "worker-1"
		store.task.LeaseExpiresAt = now.Add(time.Minute)
		store.task.CancelRequestedAt = now.Add(-time.Second)
		store.task.ProviderRequestID = "provider-1"
		store.task.ProviderCancelStatus = "requested"
		handle, err := svc.Cancel(context.Background(), owner(), "task-1", "")
		if err != nil || !handle.Replayed || handle.Status != "running" || !handle.CancelRequested ||
			handle.ProviderCancelStatus != "requested" {
			t.Fatalf("handle=%+v err=%v", handle, err)
		}
		if store.requestCalls != 0 || store.finishCalls != 0 {
			t.Fatalf("replay request=%d finish=%d", store.requestCalls, store.finishCalls)
		}
	})
}
