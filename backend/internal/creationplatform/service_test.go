package creationplatform

import (
	"context"
	"testing"
	"time"
)

type fakeSubmissions struct {
	byTask map[string]SubmissionFacts
	byKey  map[string]SubmissionFacts
}

func scopedKey(userID, value string) string { return userID + "|" + value }

func (f *fakeSubmissions) SubmissionForTask(userID, taskID string) (SubmissionFacts, bool, error) {
	facts, ok := f.byTask[scopedKey(userID, taskID)]
	return facts, ok, nil
}

func (f *fakeSubmissions) SubmissionByKey(userID, application, key string) (SubmissionFacts, bool, error) {
	facts, ok := f.byKey[scopedKey(userID, application+"|"+key)]
	return facts, ok, nil
}

type fakeTasks struct {
	revisions map[string]int64
	facts     map[string]TaskFacts
	orders    map[string]BillingFacts
	calls     []string
}

func (f *fakeTasks) Revision(taskID string) (int64, error) {
	f.calls = append(f.calls, "revision")
	return f.revisions[taskID], nil
}

func (f *fakeTasks) FactsForUser(userID, taskID string) (TaskFacts, bool, error) {
	f.calls = append(f.calls, "facts")
	facts, ok := f.facts[scopedKey(userID, taskID)]
	return facts, ok, nil
}

func (f *fakeTasks) BillingOrder(orderID string) (BillingFacts, bool, error) {
	f.calls = append(f.calls, "billing")
	order, ok := f.orders[orderID]
	return order, ok, nil
}

type fakeEvents struct {
	current, prunedBefore int64
	rows                  []EventFacts
	scope                 EventScope
}

func (f *fakeEvents) Watermarks() (int64, int64, error) { return f.current, f.prunedBefore, nil }

func (f *fakeEvents) Events(scope EventScope) ([]EventFacts, error) {
	f.scope = scope
	return f.rows, nil
}

type fakeControl struct {
	calls []string
	wake  int
}

func (f *fakeControl) Cancel(context.Context, string, string) error {
	f.calls = append(f.calls, "cancel")
	return nil
}

func (f *fakeControl) Retry(context.Context, string, string) error {
	f.calls = append(f.calls, "retry")
	return nil
}

func (f *fakeControl) RecoverMedia(context.Context, string, string) error {
	f.calls = append(f.calls, "recover_media")
	return nil
}

func (f *fakeControl) WakeDispatcher() { f.wake++ }

type fakeAccounts struct {
	balance     CreditBalance
	aggregate   BillingAggregate
	userID      string
	application string
	projectID   string
}

func (f *fakeAccounts) Balance(userID string) (CreditBalance, error) {
	f.userID = userID
	return f.balance, nil
}

func (f *fakeAccounts) BillingAggregate(userID, application, projectID string) (BillingAggregate, error) {
	f.userID, f.application, f.projectID = userID, application, projectID
	return f.aggregate, nil
}

type platformFixture struct {
	service     *Service
	submissions *fakeSubmissions
	tasks       *fakeTasks
	events      *fakeEvents
	control     *fakeControl
	accounts    *fakeAccounts
	generation  *fakeGeneration
}

func newPlatformFixture() *platformFixture {
	fixture := &platformFixture{
		submissions: &fakeSubmissions{byTask: map[string]SubmissionFacts{}, byKey: map[string]SubmissionFacts{}},
		tasks:       &fakeTasks{revisions: map[string]int64{}, facts: map[string]TaskFacts{}, orders: map[string]BillingFacts{}},
		events:      &fakeEvents{},
		control:     &fakeControl{},
		accounts:    &fakeAccounts{},
		generation:  &fakeGeneration{},
	}
	fixture.service = NewService(fixture.submissions, fixture.tasks, fixture.events, fixture.control, fixture.accounts, fixture.generation)
	return fixture
}

func (f *platformFixture) seed(userID, taskID string, facts TaskFacts, revision int64) {
	f.submissions.byTask[scopedKey(userID, taskID)] = SubmissionFacts{TaskID: taskID, Capability: CapabilityImage, Business: BusinessRef{Application: "canvas"}}
	f.tasks.facts[scopedKey(userID, taskID)] = facts
	f.tasks.revisions[taskID] = revision
}

func platformCode(t *testing.T, err error) ErrorCode {
	t.Helper()
	platformErr, ok := AsError(err)
	if !ok {
		t.Fatalf("error %v is not a platform error", err)
	}
	return platformErr.Code
}

func TestTaskFailsClosedForForeignCallerAndAnonymous(t *testing.T) {
	f := newPlatformFixture()
	f.seed("user-a", "task-1", TaskFacts{TaskID: "task-1", State: TaskStateRunning}, 3)
	ctx := context.Background()

	if _, err := f.service.Task(ctx, Caller{UserID: "user-b"}, "task-1"); platformCode(t, err) != CodeNotFound {
		t.Fatalf("foreign caller = %v, want not_found", err)
	}
	if _, err := f.service.Task(ctx, Caller{}, "task-1"); platformCode(t, err) != CodeUnauthorized {
		t.Fatalf("anonymous caller = %v, want unauthorized", err)
	}
	snapshot, err := f.service.Task(ctx, Caller{UserID: "user-a"}, "task-1")
	if err != nil || snapshot.TaskID != "task-1" || snapshot.Revision != 3 {
		t.Fatalf("owner snapshot = %+v, %v", snapshot, err)
	}
}

func TestSnapshotReadsRevisionBeforeTaskState(t *testing.T) {
	f := newPlatformFixture()
	f.seed("user-a", "task-1", TaskFacts{TaskID: "task-1", State: TaskStateQueued}, 7)
	if _, err := f.service.Task(context.Background(), Caller{UserID: "user-a"}, "task-1"); err != nil {
		t.Fatal(err)
	}
	want := []string{"revision", "facts"}
	if len(f.tasks.calls) != len(want) {
		t.Fatalf("task reads = %v, want %v", f.tasks.calls, want)
	}
	for index := range want {
		if f.tasks.calls[index] != want[index] {
			t.Fatalf("task reads = %v, want %v", f.tasks.calls, want)
		}
	}
}

func TestSnapshotProjectsDeliveringFailureAndRecoverAction(t *testing.T) {
	f := newPlatformFixture()
	f.seed("user-a", "task-1", TaskFacts{
		TaskID: "task-1", State: TaskStateFailed, MediaRecoveryPending: true,
		ErrorMessage: "转存失败", BillingOrderID: "order-1",
	}, 4)
	f.tasks.orders["order-1"] = BillingFacts{State: BillingOrderReserved, AmountMicrocredits: 500}
	snapshot, err := f.service.Task(context.Background(), Caller{UserID: "user-a"}, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Execution != ExecutionSucceeded || snapshot.Resources != ResourcesFailed {
		t.Fatalf("execution/resources = %s/%s", snapshot.Execution, snapshot.Resources)
	}
	if snapshot.Billing.Status != BillingReserved || snapshot.Billing.ReservedMicrocredits != 500 {
		t.Fatalf("billing = %+v", snapshot.Billing)
	}
	if !snapshot.Allows(ActionRecoverMedia) || snapshot.Allows(ActionRetry) {
		t.Fatalf("actions = %v", snapshot.Actions)
	}
	if snapshot.Error == nil || snapshot.Error.Code != CodeMediaDeliveryFailed || snapshot.Error.TaskID != "task-1" {
		t.Fatalf("error = %+v", snapshot.Error)
	}
}

func TestSnapshotReportsSettledChargeAndBlocksRetryOnPendingReview(t *testing.T) {
	f := newPlatformFixture()
	f.seed("user-a", "settled", TaskFacts{TaskID: "settled", State: TaskStateSucceeded, BillingOrderID: "order-1"}, 1)
	f.tasks.orders["order-1"] = BillingFacts{State: BillingOrderSettled, AmountMicrocredits: 500, ActualMicrocredits: 300}
	settled, err := f.service.Task(context.Background(), Caller{UserID: "user-a"}, "settled")
	if err != nil {
		t.Fatal(err)
	}
	if settled.Billing.ChargedMicrocredits == nil || *settled.Billing.ChargedMicrocredits != 300 {
		t.Fatalf("charged = %v", settled.Billing.ChargedMicrocredits)
	}
	if len(settled.Actions) != 0 {
		t.Fatalf("succeeded task actions = %v", settled.Actions)
	}

	f.seed("user-a", "review", TaskFacts{TaskID: "review", State: TaskStateFailed, BillingOrderID: "order-2"}, 2)
	f.tasks.orders["order-2"] = BillingFacts{State: BillingOrderUncertain, AmountMicrocredits: 500}
	review, err := f.service.Task(context.Background(), Caller{UserID: "user-a"}, "review")
	if err != nil {
		t.Fatal(err)
	}
	if review.Billing.Status != BillingPendingReview || review.Billing.ChargedMicrocredits != nil {
		t.Fatalf("billing = %+v", review.Billing)
	}
	if len(review.Actions) != 0 {
		t.Fatalf("pending review actions = %v", review.Actions)
	}
	if _, err := f.service.Retry(context.Background(), Caller{UserID: "user-a"}, "review"); platformCode(t, err) != CodeBillingPendingReview {
		t.Fatalf("retry = %v, want billing_pending_review", err)
	}
}

func TestRunActionRejectsDisallowedAndWakesOnRetry(t *testing.T) {
	f := newPlatformFixture()
	f.seed("user-a", "queued", TaskFacts{TaskID: "queued", State: TaskStateQueued}, 1)
	if _, err := f.service.Retry(context.Background(), Caller{UserID: "user-a"}, "queued"); platformCode(t, err) != CodeActionNotAllowed {
		t.Fatalf("retry queued = %v, want action_not_allowed", err)
	}
	if len(f.control.calls) != 0 {
		t.Fatalf("control calls = %v", f.control.calls)
	}

	f.seed("user-a", "failed", TaskFacts{TaskID: "failed", State: TaskStateFailed}, 2)
	if _, err := f.service.Retry(context.Background(), Caller{UserID: "user-a"}, "failed"); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if len(f.control.calls) != 1 || f.control.calls[0] != "retry" || f.control.wake != 1 {
		t.Fatalf("control = %v wake=%d", f.control.calls, f.control.wake)
	}
}

func TestExistingSubmissionReplaysOrConflictsWithinUserScope(t *testing.T) {
	f := newPlatformFixture()
	f.seed("user-a", "task-1", TaskFacts{TaskID: "task-1", State: TaskStateQueued}, 1)
	f.submissions.byKey[scopedKey("user-a", "canvas|key-1")] = SubmissionFacts{TaskID: "task-1", Fingerprint: "fp", Capability: CapabilityImage}

	receipt, err := f.service.ExistingSubmission("user-a", "canvas", "key-1", "fp")
	if err != nil || receipt == nil || !receipt.Replayed || receipt.Snapshot.TaskID != "task-1" {
		t.Fatalf("replay = %+v, %v", receipt, err)
	}
	if _, err := f.service.ExistingSubmission("user-a", "canvas", "key-1", "other"); platformCode(t, err) != CodeIdempotencyConflict {
		t.Fatalf("conflict = %v", err)
	}
	if receipt, err := f.service.ExistingSubmission("user-b", "canvas", "key-1", "fp"); receipt != nil || err != nil {
		t.Fatalf("foreign key lookup = %+v, %v", receipt, err)
	}
	if receipt, err := f.service.ExistingSubmission("user-a", "canvas", "missing", "fp"); receipt != nil || err != nil {
		t.Fatalf("missing key lookup = %+v, %v", receipt, err)
	}
}

func TestEventsResyncCursorScopeAndLimit(t *testing.T) {
	f := newPlatformFixture()
	f.events.current, f.events.prunedBefore = 9, 5
	ctx := context.Background()

	page, err := f.service.Events(ctx, Caller{UserID: "user-a"}, EventQuery{TaskID: "task-1", After: "0"})
	if err != nil || !page.ResyncRequired || page.NextCursor != "9" || len(page.Events) != 0 {
		t.Fatalf("stale cursor page = %+v, %v", page, err)
	}

	f.events.rows = []EventFacts{
		{Position: 6, TaskID: "task-1", Type: EventSubmitted, State: TaskStateQueued, OccurredAt: time.Unix(1, 0)},
		{Position: 7, TaskID: "task-1", Type: EventStateChanged, State: TaskStateSucceeded, HasResources: true, Billing: BillingOrderSettled, OccurredAt: time.Unix(2, 0)},
	}
	page, err = f.service.Events(ctx, Caller{UserID: "user-a"}, EventQuery{TaskID: " task-1 ", After: "5", Limit: 5000})
	if err != nil {
		t.Fatal(err)
	}
	if page.NextCursor != "7" || len(page.Events) != 2 || page.Events[1].Execution != ExecutionSucceeded || page.Events[1].Resources != ResourcesReady {
		t.Fatalf("page = %+v", page)
	}
	if f.events.scope.UserID != "user-a" || f.events.scope.TaskID != "task-1" || f.events.scope.Limit != MaxEventPageLimit {
		t.Fatalf("scope = %+v", f.events.scope)
	}

	if _, err := f.service.Events(ctx, Caller{UserID: "user-a"}, EventQuery{Application: "unknown"}); platformCode(t, err) != CodeInvalidRequest {
		t.Fatalf("unregistered application = %v", err)
	}
	if _, err := f.service.Events(ctx, Caller{}, EventQuery{TaskID: "task-1"}); platformCode(t, err) != CodeUnauthorized {
		t.Fatalf("anonymous events = %v", err)
	}
}

func TestBalanceAndAggregateStayInCallerScope(t *testing.T) {
	f := newPlatformFixture()
	f.accounts.balance = CreditBalance{AvailableMicrocredits: 100, ReservedMicrocredits: 20}
	f.accounts.aggregate = BillingAggregate{Application: "canvas", ProjectID: "project-1", TaskCount: 2}
	ctx := context.Background()

	balance, err := f.service.Balance(ctx, Caller{UserID: "user-a"})
	if err != nil || balance.AvailableMicrocredits != 100 || f.accounts.userID != "user-a" {
		t.Fatalf("balance = %+v, %v (user %q)", balance, err, f.accounts.userID)
	}
	aggregate, err := f.service.BillingAggregate(ctx, Caller{UserID: "user-a"}, BusinessRef{Application: "canvas", ProjectID: " project-1 "})
	if err != nil || aggregate.TaskCount != 2 || f.accounts.application != "canvas" || f.accounts.projectID != "project-1" {
		t.Fatalf("aggregate = %+v, %v", aggregate, err)
	}
	if _, err := f.service.BillingAggregate(ctx, Caller{UserID: "user-a"}, BusinessRef{Application: "unknown"}); platformCode(t, err) != CodeInvalidRequest {
		t.Fatalf("unregistered application = %v", err)
	}
	if _, err := f.service.Balance(ctx, Caller{}); platformCode(t, err) != CodeUnauthorized {
		t.Fatalf("anonymous balance = %v", err)
	}
}
