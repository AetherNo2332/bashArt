package view

import (
	"context"
	"errors"
	"testing"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/task/api"
)

type fakeStore struct {
	snapshot  api.TaskSnapshot
	err       error
	inFlight  []api.TaskSnapshot
	listPage  api.TaskListPage
	listErr   error
	listUser  string
	listQuery api.TaskListQuery
	listCalls int
}

func (s *fakeStore) ReadTask(context.Context, string) (api.TaskSnapshot, error) {
	return s.snapshot, s.err
}

func (s *fakeStore) ListInFlightByTarget(context.Context, string, string, string) ([]api.TaskSnapshot, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.inFlight, nil
}

func (s *fakeStore) ListTasks(_ context.Context, userID string, query api.TaskListQuery) (api.TaskListPage, error) {
	s.listCalls++
	s.listUser = userID
	s.listQuery = query
	if s.listErr != nil {
		return api.TaskListPage{}, s.listErr
	}
	return s.listPage, nil
}

type fakeBilling struct {
	order billingapi.Order
	err   error
}

func (b *fakeBilling) Order(context.Context, string) (billingapi.Order, error) {
	return b.order, b.err
}

func viewFixture() (*T, *fakeStore, *fakeBilling) {
	store := &fakeStore{snapshot: api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Execution: api.Execution{Status: "succeeded", Stage: "completed", Progress: 100},
		Billing:   api.Billing{OrderID: "order-1"},
		Resources: []api.TaskResource{{ID: "res-1", Kind: "image"}},
	}}
	billing := &fakeBilling{order: billingapi.Order{ID: "order-1", UserID: "user-1", Status: "settled",
		ReservedMicrocredits: 1000, ActualMicrocredits: 900}}
	svc, err := New(Deps{Store: store, Billing: billing})
	if err != nil {
		panic(err)
	}
	return svc, store, billing
}

func TestSnapshot_JoinsBillingResourcesAndActions(t *testing.T) {
	svc, _, _ := viewFixture()
	snap, err := svc.Snapshot(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Billing.Status != "settled" || snap.Billing.Amount != 1000 || snap.Billing.Charged != 900 ||
		snap.Billing.Refunded != 0 {
		t.Fatalf("billing snapshot = %+v", snap.Billing)
	}
	if len(snap.Resources) != 1 || len(snap.Actions) == 0 {
		t.Fatalf("snapshot missing resources/actions: %+v", snap)
	}
}

func TestSnapshot_OwnerIsolationAndMissingBillFailClosed(t *testing.T) {
	svc, store, billing := viewFixture()
	if _, err := svc.Snapshot(context.Background(), api.Principal{UserID: "user-2", OwnerKind: "user"}, "task-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("cross-owner err=%v", err)
	}
	billing.err = errors.New("missing")
	if _, err := svc.Snapshot(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, "task-1"); !errors.Is(err, api.ErrBillingUnavailable) {
		t.Fatalf("missing bill err=%v", err)
	}
	store.snapshot.Billing.OrderID = ""
	billing.err = nil
	if _, err := svc.Snapshot(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, "task-1"); !errors.Is(err, api.ErrBillingUnavailable) {
		t.Fatalf("empty order id err=%v", err)
	}
}

func TestSnapshot_RefundedFailedMediaRecoveryCannotAutomaticallyRetry(t *testing.T) {
	svc, store, billing := viewFixture()
	store.snapshot.Execution.Status = "failed"
	billing.order.Status = "refunded"
	billing.order.RefundedMicrocredits = 1000
	snap, err := svc.Snapshot(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range snap.Actions {
		if action.Name == "retry" {
			if action.Enabled {
				t.Fatal("refunded failed task advertised automatic retry")
			}
			return
		}
	}
	t.Fatal("failed snapshot has no retry action explaining the gate")
}

func TestSnapshot_OnlyInFlightOrdersAdvertiseRetry(t *testing.T) {
	svc, store, billing := viewFixture()
	store.snapshot.Execution.Status = "failed"
	for status, wantEnabled := range map[string]bool{
		"reserved": true, "running": true, "settled": false, "uncertain": false, "refunded": false,
	} {
		billing.order.Status = status
		snap, err := svc.Snapshot(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, "task-1")
		if err != nil {
			t.Fatalf("%s snapshot: %v", status, err)
		}
		found := false
		for _, action := range snap.Actions {
			if action.Name != "retry" {
				continue
			}
			found = true
			if action.Enabled != wantEnabled {
				t.Fatalf("%s retry enabled = %v, want %v (reason=%q)", status, action.Enabled, wantEnabled, action.Reason)
			}
			if !wantEnabled && action.Reason == "" {
				t.Fatalf("%s disabled retry has no reason", status)
			}
		}
		if !found {
			t.Fatalf("%s snapshot has no retry action", status)
		}
	}
}

func TestInFlight_ReturnsOccupancyAndFailsClosed(t *testing.T) {
	svc, store, _ := viewFixture()
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}
	target := api.Target{Kind: "workbench", ID: "user-1"}
	store.inFlight = []api.TaskSnapshot{{ID: "task-running", Execution: api.Execution{Status: "running"}}}
	got, err := svc.InFlight(context.Background(), principal, target)
	if err != nil || len(got) != 1 || got[0].ID != "task-running" {
		t.Fatalf("occupied in-flight = %+v err=%v", got, err)
	}
	store.inFlight = nil
	got, err = svc.InFlight(context.Background(), principal, target)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("clear in-flight = %+v err=%v, want non-nil empty", got, err)
	}
	store.err = errors.New("store unavailable")
	if _, err := svc.InFlight(context.Background(), principal, target); err == nil {
		t.Fatal("in-flight store error was treated as clear")
	}
	if _, err := svc.InFlight(context.Background(), principal, api.Target{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank target err=%v", err)
	}
	if _, err := svc.InFlight(context.Background(), api.Principal{}, target); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank principal err=%v", err)
	}
}

func TestListTasks_NormalizesCanvasScopeFiltersAndPagination(t *testing.T) {
	svc, store, _ := viewFixture()
	store.listPage = api.TaskListPage{Total: 2, Items: []api.TaskListItem{
		{ID: "task-1", Status: "failed"},
		{ID: "task-2", Status: "queued", Resources: []api.TaskResource{}},
	}}
	page, err := svc.ListTasks(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, api.TaskListQuery{
		Status: " failed ", CanvasID: " canvas-1 ", ConsumerKind: " canvas ", Type: " canvas_image ",
		Capability: " image ", LogicalModelID: " model-1 ", Model: " mock-image ", Keyword: " mock-image ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.listUser != "user-1" || store.listCalls != 1 {
		t.Fatalf("store owner=%q calls=%d", store.listUser, store.listCalls)
	}
	want := api.TaskListQuery{
		Status: "failed", TargetKind: "canvas", TargetID: "canvas-1", ConsumerKind: "canvas",
		Type: "canvas_image", Capability: "image", LogicalModelID: "model-1", Model: "mock-image",
		Keyword: "mock-image",
		Page: 1, PageSize: api.DefaultTaskPageSize,
	}
	if store.listQuery != want {
		t.Fatalf("store query = %+v, want %+v", store.listQuery, want)
	}
	if page.Page != 1 || page.PageSize != api.DefaultTaskPageSize || page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("page = %+v", page)
	}

	// A nil item slice and nil resources become non-nil empty collections.
	store.listPage = api.TaskListPage{}
	page, err = svc.ListTasks(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, api.TaskListQuery{})
	if err != nil || page.Items == nil || len(page.Items) != 0 || store.listQuery.Page != 1 ||
		store.listQuery.PageSize != api.DefaultTaskPageSize {
		t.Fatalf("empty page = %+v query=%+v err=%v", page, store.listQuery, err)
	}
	store.listPage = api.TaskListPage{Items: []api.TaskListItem{{ID: "task-3"}}}
	page, err = svc.ListTasks(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, api.TaskListQuery{Page: 3, PageSize: 5})
	if err != nil || len(page.Items) != 1 || page.Items[0].Resources == nil || page.Page != 3 || page.PageSize != 5 {
		t.Fatalf("page normalization = %+v err=%v", page, err)
	}
	if store.listQuery.Page != 3 || store.listQuery.PageSize != 5 {
		t.Fatalf("explicit store paging = %+v", store.listQuery)
	}
}

func TestListTasks_RejectsInvalidFiltersAndPrincipalsBeforeStore(t *testing.T) {
	svc, store, _ := viewFixture()
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}
	cases := map[string]struct {
		principal api.Principal
		query     api.TaskListQuery
	}{
		"blank_principal":      {api.Principal{}, api.TaskListQuery{}},
		"blank_user_id":        {api.Principal{OwnerKind: "user"}, api.TaskListQuery{}},
		"non_user_owner":       {api.Principal{UserID: "user-1", OwnerKind: "org"}, api.TaskListQuery{}},
		"unknown_status":       {principal, api.TaskListQuery{Status: "cancelled"}},
		"bogus_status":         {principal, api.TaskListQuery{Status: "bogus"}},
		"canvas_kind_conflict": {principal, api.TaskListQuery{CanvasID: "canvas-1", TargetKind: "workbench"}},
		"canvas_id_conflict":   {principal, api.TaskListQuery{CanvasID: "canvas-1", TargetID: "canvas-2"}},
		"negative_page":        {principal, api.TaskListQuery{Page: -1}},
		"negative_page_size":   {principal, api.TaskListQuery{PageSize: -1}},
		"page_size_above_max":  {principal, api.TaskListQuery{PageSize: api.MaxTaskPageSize + 1}},
		"page_overflow":        {principal, api.TaskListQuery{Page: int(1) << 62, PageSize: api.MaxTaskPageSize}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := svc.ListTasks(context.Background(), tc.principal, tc.query); !errors.Is(err, api.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
	if store.listCalls != 0 {
		t.Fatalf("invalid queries reached the store %d times", store.listCalls)
	}

	store.listErr = errors.New("list store down")
	if _, err := svc.ListTasks(context.Background(), principal, api.TaskListQuery{}); !errors.Is(err, store.listErr) {
		t.Fatalf("store error = %v", err)
	}
}
