package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

type testClock struct{ now time.Time }

func (c *testClock) Now() time.Time { return c.now }

func newControlSQLite(t *testing.T) (*S, *sql.DB, *testClock) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "task-control.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	clock := &testClock{now: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)}
	seq := 0
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{DB: handle, Now: clock.Now, NewID: func() (string, error) {
		seq++
		return "idem-" + fmt.Sprint(seq), nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return s, db, clock
}

func controlDraft(taskID, consumer, capability, taskType string, now time.Time, grantExpiry time.Time) api.Draft {
	d := sqliteDraft(taskID, "order-"+taskID, now, "task "+taskID)
	d.Submission.ConsumerKind = consumer
	d.Submission.Intent.Capability = capability
	d.Submission.IdempotencyKey = "key-" + taskID
	d.Prepared.Capability = capability
	d.Prepared.TaskType = taskType
	d.Prepared.Reserve.Capability = capability
	d.Prepared.TaskType = taskType
	d.KeyHash = "kh-" + taskID
	d.Fingerprint = "fp-" + taskID
	d.Grant.ExpiresAt = grantExpiry
	d.Now = now
	return d
}

func mustInsertControl(t *testing.T, s *S, d api.Draft) {
	t.Helper()
	if err := insertSubmitted(context.Background(), s, d); err != nil {
		t.Fatalf("insert %s: %v", d.TaskID, err)
	}
}

// G1: the consumer scope is in the SQL query before LIMIT, so 50 live leased
// tasks of the same consumer plus expired-grant rows never starve a later
// claimable task, and a workbench worker never receives agent work (and back).
func TestSQLite_ClaimScopeFiltersBeforeLimitWithoutStarvation(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	scope := func(consumer string) (string, string, string) { return consumer, "", "" }
	agent, _, _ := scope("agent")

	// 50 earliest agent tasks become running with live 2h leases.
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("agent-live-%02d", i)
		mustInsertControl(t, s, controlDraft(id, "agent", "agent.model_step", "agent_model_step",
			base.Add(time.Duration(i)*time.Second), base.Add(time.Hour)))
		claim, ok, err := s.ClaimNext(ctx, agent, "", "", "worker-seed", base, 2*time.Hour)
		if err != nil || !ok || claim.Task.TaskID != id {
			t.Fatalf("seed claim %d = %+v ok=%v err=%v", i, claim, ok, err)
		}
	}
	// 10 more early agent rows have an already expired grant: never claimable.
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("agent-expired-%02d", i)
		mustInsertControl(t, s, controlDraft(id, "agent", "agent.model_step", "agent_model_step",
			base.Add(time.Duration(50+i)*time.Second), base.Add(-time.Hour)))
	}
	// A workbench task is older than the valid agent tail only in draft order,
	// then the one claimable agent task is created last.
	wb := controlDraft("workbench-valid", "workbench", "image", "canvas_image", base.Add(90*time.Second), base.Add(time.Hour))
	mustInsertControl(t, s, wb)
	valid := controlDraft("agent-valid", "agent", "agent.model_step", "agent_model_step", base.Add(100*time.Second), base.Add(time.Hour))
	mustInsertControl(t, s, valid)

	claim, ok, err := s.ClaimNext(ctx, agent, "", "", "worker-new", base, time.Hour)
	if err != nil || !ok || claim.Task.TaskID != "agent-valid" {
		t.Fatalf("agent claim = %+v ok=%v err=%v, want agent-valid", claim, ok, err)
	}
	if claim.Lease.ConsumerKind != "agent" {
		t.Fatalf("agent claim got consumer %q", claim.Lease.ConsumerKind)
	}
	wbClaim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-wb", base, time.Hour)
	if err != nil || !ok || wbClaim.Task.TaskID != "workbench-valid" {
		t.Fatalf("workbench claim = %+v ok=%v err=%v, want workbench-valid", wbClaim, ok, err)
	}
	if _, ok, err := s.ClaimNext(ctx, "agent", "", "", "worker-new", base, time.Hour); err != nil || ok {
		t.Fatalf("agent claimed a non-agent task: ok=%v err=%v", ok, err)
	}
}

func TestSQLite_ClaimScopeNarrowsByCapabilityAndTaskType(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("run-1", "agent", "agent.run", "agent_run", base, base.Add(time.Hour)))
	mustInsertControl(t, s, controlDraft("step-1", "agent", "agent.model_step", "agent_model_step", base.Add(time.Second), base.Add(time.Hour)))

	if _, _, err := s.ClaimNext(ctx, "", "", "", "w", base, time.Minute); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank consumer err=%v", err)
	}
	step, ok, err := s.ClaimNext(ctx, "agent", "agent.model_step", "", "w", base, time.Minute)
	if err != nil || !ok || step.Task.TaskID != "step-1" {
		t.Fatalf("capability narrow = %+v ok=%v err=%v", step, ok, err)
	}
	run, ok, err := s.ClaimNext(ctx, "agent", "", "agent_run", "w", base, time.Minute)
	if err != nil || !ok || run.Task.TaskID != "run-1" {
		t.Fatalf("task type narrow = %+v ok=%v err=%v", run, ok, err)
	}
}

// G2: renewal is a fenced compare-and-set. The original worker and epoch can
// extend a live lease; expired leases cannot renew themselves; after takeover
// the old epoch can neither renew nor write a terminal state.
func TestSQLite_RenewLeaseFencedByOriginalEpochAndLiveWindow(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("renew-1", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	claim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim ok=%v err=%v", ok, err)
	}
	if claim.Lease.Epoch != 2 {
		t.Fatalf("epoch = %d", claim.Lease.Epoch)
	}

	clock.now = base.Add(30 * time.Second)
	renewed, err := s.RenewLease(ctx, "renew-1", "worker-1", 2, clock.now, 5*time.Minute)
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	if !renewed.ExpiresAt.Equal(clock.now.Add(5*time.Minute)) || renewed.WorkerID != "worker-1" || renewed.Epoch != 2 {
		t.Fatalf("renewed lease = %+v", renewed)
	}
	if _, err := s.RenewLease(ctx, "renew-1", "worker-2", 2, clock.now, time.Minute); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("other worker renew err=%v", err)
	}
	if _, err := s.RenewLease(ctx, "renew-1", "worker-1", 1, clock.now, time.Minute); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("old epoch renew err=%v", err)
	}

	// Lease expiry is the end of the renewal window: at the expiry instant the
	// original holder can no longer renew itself.
	expiredAt := renewed.ExpiresAt
	clock.now = expiredAt
	if _, err := s.RenewLease(ctx, "renew-1", "worker-1", 2, clock.now, time.Hour); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("expired lease renewed: %v", err)
	}
	// A new worker reclaims the expired running lease; the old epoch is dead.
	clock.now = expiredAt.Add(time.Second)
	takeover, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-2", clock.now, time.Hour)
	if err != nil || !ok || takeover.Task.TaskID != "renew-1" || takeover.Lease.Epoch != 3 {
		t.Fatalf("takeover = %+v ok=%v err=%v", takeover, ok, err)
	}
	if _, err := s.RenewLease(ctx, "renew-1", "worker-1", 2, clock.now, time.Minute); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("stale epoch renewed after takeover: %v", err)
	}
	if err := s.FinishTask(ctx, "renew-1", "worker-1", 2, api.Completion{Status: "succeeded"}, clock.now); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("stale epoch wrote terminal state: %v", err)
	}
	if _, err := s.RenewLease(ctx, "renew-1", "worker-2", 3, clock.now, time.Minute); err != nil {
		t.Fatalf("current holder renew: %v", err)
	}
}

func TestSQLite_RenewLeaseCannotOutliveGrant(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("grant-cap", "workbench", "image", "canvas_image", base, base.Add(10*time.Minute)))
	if _, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, 5*time.Minute); err != nil || !ok {
		t.Fatalf("claim ok=%v err=%v", ok, err)
	}
	clock.now = base.Add(time.Minute)
	renewed, err := s.RenewLease(ctx, "grant-cap", "worker-1", 2, clock.now, time.Hour)
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	if !renewed.ExpiresAt.Equal(base.Add(10 * time.Minute)) {
		t.Fatalf("renewal outlived the grant: expires=%v grant=%v", renewed.ExpiresAt, base.Add(10*time.Minute))
	}
	clock.now = base.Add(10 * time.Minute)
	if _, err := s.RenewLease(ctx, "grant-cap", "worker-1", 2, clock.now, time.Minute); !errors.Is(err, api.ErrLeaseLost) &&
		!errors.Is(err, api.ErrLeaseInvalid) {
		t.Fatalf("expired grant renew err=%v", err)
	}
}

// G3: queued cancellation is atomic and invalidates any pre-existing epoch;
// cancel and completion race to exactly one terminal state; the live-lease
// cancellation request is recorded without ending the task; a provider
// acceptance is recorded as an unresolved upstream cancel request.
func TestSQLite_CancelQueuedInvalidatesEpochAndBlocksClaim(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("cancel-queued", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	changed, err := s.FinishCanceled(ctx, "cancel-queued", 1, "queued", "user-1", "owner canceled", base)
	if err != nil || !changed {
		t.Fatalf("finish canceled changed=%v err=%v", changed, err)
	}
	exec, err := s.LoadExecution(ctx, "cancel-queued")
	if err != nil {
		t.Fatal(err)
	}
	if exec.Status != "canceled" || exec.TaskEpoch != 2 || exec.BindingEpoch != 2 || exec.LeaseOwner != "" ||
		exec.CancelRequestedAt.IsZero() || exec.CancelReason != "owner canceled" {
		t.Fatalf("canceled execution = %+v", exec)
	}
	if _, ok, err := s.ClaimNext(ctx, "workbench", "", "", "w", base, time.Minute); err != nil || ok {
		t.Fatalf("canceled task claimed: ok=%v err=%v", ok, err)
	}
	// The old queued epoch cannot finish or cancel again.
	changed, err = s.FinishCanceled(ctx, "cancel-queued", 1, "queued", "user-1", "again", base)
	if err != nil || changed {
		t.Fatalf("stale epoch canceled: changed=%v err=%v", changed, err)
	}
	snap, err := s.ReadTask(ctx, "cancel-queued")
	if err != nil || snap.Execution.Status != "canceled" || !snap.Execution.CancelRequested ||
		snap.Execution.CancelReason != "owner canceled" {
		t.Fatalf("snapshot = %+v err=%v", snap, err)
	}
}

func TestSQLite_CancelVersusCompleteHasOneTerminalState(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("race-1", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	claim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim ok=%v err=%v", ok, err)
	}
	if err := s.MarkAccepted(ctx, "race-1", "worker-1", "provider-1", claim.Lease.Epoch, base); err != nil {
		t.Fatal(err)
	}
	// Cancel is requested first (running with a live lease).
	changed, err := s.RequestCancel(ctx, "race-1", 2, "user-1", "stop", true, base)
	if err != nil || !changed {
		t.Fatalf("request cancel changed=%v err=%v", changed, err)
	}
	exec, _ := s.LoadExecution(ctx, "race-1")
	if exec.CancelRequestedAt.IsZero() || exec.ProviderCancelStatus != "requested" {
		t.Fatalf("provider cancel status = %q requestedAt=%v", exec.ProviderCancelStatus, exec.CancelRequestedAt)
	}
	// The worker completes; completion is the single terminal state.
	if err := s.FinishTask(ctx, "race-1", "worker-1", 2, api.Completion{Status: "succeeded"}, base.Add(time.Second)); err != nil {
		t.Fatalf("finish after cancel request: %v", err)
	}
	if changed, err := s.FinishCanceled(ctx, "race-1", 2, "running", "user-1", "stop", base.Add(2*time.Second)); err != nil || changed {
		t.Fatalf("cancel after completion changed=%v err=%v", changed, err)
	}
	snap, _ := s.ReadTask(ctx, "race-1")
	if snap.Execution.Status != "succeeded" {
		t.Fatalf("status after race = %q", snap.Execution.Status)
	}

	// Reverse order: the worker completes first; a later cancel request is a
	// no-op because the task is no longer running.
	mustInsertControl(t, s, controlDraft("race-2", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	claim2, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim2 ok=%v err=%v", ok, err)
	}
	if err := s.FinishTask(ctx, "race-2", "worker-1", claim2.Lease.Epoch,
		api.Completion{Status: "succeeded"}, base.Add(time.Second)); err != nil {
		t.Fatalf("finish race-2: %v", err)
	}
	if changed, err := s.RequestCancel(ctx, "race-2", claim2.Lease.Epoch, "user-1", "stop", true,
		base.Add(2*time.Second)); err != nil || changed {
		t.Fatalf("request cancel after completion changed=%v err=%v", changed, err)
	}
	if changed, err := s.FinishCanceled(ctx, "race-2", claim2.Lease.Epoch, "running", "user-1", "stop",
		base.Add(2*time.Second)); err != nil || changed {
		t.Fatalf("finish canceled after completion changed=%v err=%v", changed, err)
	}
	snap2, _ := s.ReadTask(ctx, "race-2")
	if snap2.Execution.Status != "succeeded" {
		t.Fatalf("status after reverse race = %q", snap2.Execution.Status)
	}
}

func TestSQLite_TaskFactReportsProviderSuccessAndPersistenceFailure(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("evidence-1", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	claim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim ok=%v err=%v", ok, err)
	}
	if err := s.FinishTask(ctx, "evidence-1", "worker-1", claim.Lease.Epoch, api.Completion{
		Status: "failed", Error: "provider result could not be stored as assets",
		ProviderSucceeded: true, ResultPersistenceFailed: true,
	}, base.Add(time.Second)); err != nil {
		t.Fatalf("finish evidence task: %v", err)
	}
	status, restored, providerSucceeded, persistenceFailed, found, err := s.TaskFactForOrder(ctx, "order-evidence-1")
	if err != nil || !found || status != "failed" || restored || !providerSucceeded || !persistenceFailed {
		t.Fatalf("fact = status %q restored=%v providerSucceeded=%v persistenceFailed=%v found=%v err=%v",
			status, restored, providerSucceeded, persistenceFailed, found, err)
	}

	mustInsertControl(t, s, controlDraft("evidence-2", "workbench", "image", "canvas_image",
		base.Add(2*time.Second), base.Add(time.Hour)))
	claim2, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base.Add(2*time.Second), time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim2 ok=%v err=%v", ok, err)
	}
	if err := s.FinishTask(ctx, "evidence-2", "worker-1", claim2.Lease.Epoch,
		api.Completion{Status: "succeeded"}, base.Add(3*time.Second)); err != nil {
		t.Fatalf("finish succeeded task: %v", err)
	}
	status, restored, providerSucceeded, persistenceFailed, found, err = s.TaskFactForOrder(ctx, "order-evidence-2")
	if err != nil || !found || status != "succeeded" || restored || !providerSucceeded || persistenceFailed {
		t.Fatalf("succeeded fact = status %q restored=%v providerSucceeded=%v persistenceFailed=%v found=%v err=%v",
			status, restored, providerSucceeded, persistenceFailed, found, err)
	}
}

func TestSQLite_ListInFlightByTargetIsCompleteAndOwnerScoped(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("in-flight-1", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	mustInsertControl(t, s, controlDraft("in-flight-2", "workbench", "image", "canvas_image", base.Add(time.Second), base.Add(time.Hour)))

	inFlight, err := s.ListInFlightByTarget(ctx, "user-1", "workbench", "user-1")
	if err != nil || len(inFlight) != 2 || inFlight[0].ID != "in-flight-1" || inFlight[1].ID != "in-flight-2" {
		t.Fatalf("queued in-flight = %+v err=%v", inFlight, err)
	}
	claim1, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok || claim1.Task.TaskID != "in-flight-1" {
		t.Fatalf("claim1 = %+v ok=%v err=%v", claim1, ok, err)
	}
	claim2, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok || claim2.Task.TaskID != "in-flight-2" {
		t.Fatalf("claim2 = %+v ok=%v err=%v", claim2, ok, err)
	}
	inFlight, err = s.ListInFlightByTarget(ctx, "user-1", "workbench", "user-1")
	if err != nil || len(inFlight) != 2 || inFlight[0].Execution.Status != "running" {
		t.Fatalf("running in-flight = %+v err=%v", inFlight, err)
	}
	if err := s.FinishTask(ctx, "in-flight-2", "worker-1", claim2.Lease.Epoch,
		api.Completion{Status: "succeeded"}, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	inFlight, err = s.ListInFlightByTarget(ctx, "user-1", "workbench", "user-1")
	if err != nil || len(inFlight) != 1 || inFlight[0].ID != "in-flight-1" {
		t.Fatalf("after terminal in-flight = %+v err=%v", inFlight, err)
	}
	// Another owner cannot see user-1's occupancy; the owner filter scopes it.
	other := controlDraft("in-flight-other", "workbench", "image", "canvas_image", base.Add(2*time.Second), base.Add(time.Hour))
	other.Principal.UserID = "user-2"
	mustInsertControl(t, s, other)
	if got, err := s.ListInFlightByTarget(ctx, "user-1", "workbench", "user-1"); err != nil || len(got) != 1 {
		t.Fatalf("cross-owner leak: %+v err=%v", got, err)
	}
	if got, err := s.ListInFlightByTarget(ctx, "user-2", "workbench", "user-1"); err != nil || len(got) != 1 || got[0].ID != "in-flight-other" {
		t.Fatalf("owner-2 in-flight = %+v err=%v", got, err)
	}
}

func TestSQLite_ControlLeaseTaskClaimsAndFinishesWithoutBillingOrder(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	d := controlDraft("control-1", "agent", "agent.run", "agent_run", base, base.Add(time.Hour))
	d.OrderID = ""
	d.Prepared.Unbilled = true
	d.Prepared.ChargeMicrocredits = 0
	d.Prepared.MultiplierBPS = 0
	d.Prepared.Reserve = api.ReserveSnapshot{}
	if err := s.InsertControlTask(ctx, d); err != nil {
		t.Fatalf("insert control task: %v", err)
	}
	// A priced draft cannot take the unbilled path, and an unbilled draft
	// cannot take the paid transaction path.
	if err := s.InsertControlTask(ctx, controlDraft("control-bad", "agent", "agent.run", "agent_run", base, base.Add(time.Hour))); err == nil {
		t.Fatal("priced plan inserted as a control lease")
	}
	claim, ok, err := s.ClaimNext(ctx, "agent", "agent.run", "agent_run", "worker-1", base, time.Minute)
	if err != nil || !ok || claim.Task.TaskID != "control-1" || !claim.Task.Unbilled {
		t.Fatalf("control claim = %+v ok=%v err=%v", claim, ok, err)
	}
	if claim.Lease.BillingOrderID != "" || claim.Lease.AuthorizedMicrocredits != 0 {
		t.Fatalf("control lease billing fields = %+v", claim.Lease)
	}
	snap, err := s.ReadTask(ctx, "control-1")
	if err != nil || !snap.Execution.Unbilled || snap.Billing.OrderID != "" {
		t.Fatalf("control snapshot = %+v err=%v", snap.Execution, err)
	}
	// A workbench-scope worker must never claim it.
	if _, ok, err := s.ClaimNext(ctx, "workbench", "", "", "wb-worker", base, time.Minute); err != nil || ok {
		t.Fatalf("workbench claimed a control lease: ok=%v err=%v", ok, err)
	}
	if err := s.FinishTask(ctx, "control-1", "worker-1", claim.Lease.Epoch,
		api.Completion{Status: "succeeded"}, base.Add(time.Second)); err != nil {
		t.Fatalf("finish control lease: %v", err)
	}
}

func TestSQLite_TerminalWriteEnqueuesDurableDelivery(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("deliver-1", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	claim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim ok=%v err=%v", ok, err)
	}
	if err := s.FinishTask(ctx, "deliver-1", "worker-1", claim.Lease.Epoch,
		api.Completion{Status: "succeeded", ResultJSON: json.RawMessage(`{"resources":[]}`)}, base.Add(time.Second)); err != nil {
		t.Fatalf("finish: %v", err)
	}
	snap, err := s.ReadTask(ctx, "deliver-1")
	if err != nil || snap.Execution.DeliveryState != "pending" || snap.Execution.DeliveryAttempts != 0 {
		t.Fatalf("delivery state after terminal write = %q attempts=%d err=%v",
			snap.Execution.DeliveryState, snap.Execution.DeliveryAttempts, err)
	}
	due, err := s.ListDueDeliveries(ctx, base.Add(2*time.Second), 10)
	if err != nil || len(due) != 1 || due[0].ID != "deliver-1" || due[0].Execution.Status != "succeeded" {
		t.Fatalf("due deliveries = %+v err=%v", due, err)
	}
	claimed, err := s.ClaimDelivery(ctx, "deliver-1", "dispatcher-1", base.Add(2*time.Second), 30*time.Second)
	if err != nil || !claimed {
		t.Fatalf("claim delivery claimed=%v err=%v", claimed, err)
	}
	if again, err := s.ClaimDelivery(ctx, "deliver-1", "dispatcher-2", base.Add(3*time.Second), 30*time.Second); err != nil || again {
		t.Fatalf("second dispatcher claimed a leased delivery: %v %v", again, err)
	}
	if ok, err := s.MarkDelivered(ctx, "deliver-1", "dispatcher-1", base.Add(4*time.Second)); err != nil || !ok {
		t.Fatalf("mark delivered ok=%v err=%v", ok, err)
	}
	if ok, err := s.MarkDelivered(ctx, "deliver-1", "dispatcher-1", base.Add(5*time.Second)); err != nil || ok {
		t.Fatalf("repeated mark delivered ok=%v err=%v", ok, err)
	}
	if due, err := s.ListDueDeliveries(ctx, base.Add(10*time.Second), 10); err != nil || len(due) != 0 {
		t.Fatalf("delivered row still due: %+v err=%v", due, err)
	}
	delivered, _ := s.ReadTask(ctx, "deliver-1")
	if delivered.Execution.DeliveryState != "delivered" {
		t.Fatalf("delivery state = %q", delivered.Execution.DeliveryState)
	}

	// A failed dispatch keeps a durable attempt count, last error and backoff.
	mustInsertControl(t, s, controlDraft("deliver-2", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	claim2, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim2 ok=%v err=%v", ok, err)
	}
	if err := s.FinishTask(ctx, "deliver-2", "worker-1", claim2.Lease.Epoch,
		api.Completion{Status: "failed", Error: "upstream failed"}, base.Add(time.Second)); err != nil {
		t.Fatalf("finish2: %v", err)
	}
	if ok, err := s.ClaimDelivery(ctx, "deliver-2", "dispatcher-1", base.Add(2*time.Second), 30*time.Second); err != nil || !ok {
		t.Fatalf("claim delivery2 ok=%v err=%v", ok, err)
	}
	next := base.Add(7 * time.Second)
	if ok, err := s.RecordDeliveryFailure(ctx, "deliver-2", "dispatcher-1", "pending", "sink down",
		next, base.Add(2*time.Second)); err != nil || !ok {
		t.Fatalf("record delivery failure ok=%v err=%v", ok, err)
	}
	if due, err := s.ListDueDeliveries(ctx, base.Add(3*time.Second), 10); err != nil || len(due) != 0 {
		t.Fatalf("backed-off delivery still due: %+v err=%v", due, err)
	}
	due, err = s.ListDueDeliveries(ctx, next, 10)
	if err != nil || len(due) != 1 || due[0].ID != "deliver-2" ||
		due[0].Execution.DeliveryAttempts != 1 || due[0].Execution.DeliveryLastError != "sink down" {
		t.Fatalf("retry due delivery = %+v err=%v", due, err)
	}
}
