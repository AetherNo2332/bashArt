// Package contracttest exercises the task control plane through its public api
// with in-memory fakes. It proves the submission ordering, idempotency/race
// resolution, no-write quote and unified snapshot are implementable without IO.
package contracttest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/tx"
)

// controlPlane is the private user-face constraint for Run. It mirrors
// api.ControlPlane: submission, quote, snapshot, owner list, cancel, retry and
// the naming rule. The admin read axes (AdminUserTaskReader, TaskAdminOverviewReader,
// ...) are separate contracts and must not be folded into this seam, so a caller
// typed as api.ControlPlane still satisfies it.
type controlPlane interface {
	SubmitForPrincipal(ctx context.Context, principal api.Principal, submission api.Submission) (api.Handle, error)
	SubmitControlLease(ctx context.Context, principal api.Principal, submission api.Submission) (api.Handle, error)
	QuoteTask(ctx context.Context, principal api.Principal, target api.Target, intent api.Intent) (api.TaskQuote, error)
	Snapshot(ctx context.Context, principal api.Principal, taskID string) (api.TaskSnapshot, error)
	ListTasks(ctx context.Context, principal api.Principal, query api.TaskListQuery) (api.TaskListPage, error)
	CancelTask(ctx context.Context, principal api.Principal, taskID, reason string) (api.Handle, error)
	RetryTask(ctx context.Context, principal api.Principal, taskID string) (api.RetryAuthorization, error)
	RescueMedia(ctx context.Context, principal api.Principal, taskID string) (api.TaskRescueResult, error)
	TypeForCapability(capability string) string
}

// overviewSeam is the private constraint for RunOverview. The read methods
// mirror api.TaskAdminOverviewReader; the two submit methods are only used to build
// the in-memory fixture rows. The public read contract stays on
// api.TaskAdminOverviewReader; this combined local interface wires the suite only.
type overviewSeam interface {
	SubmitForPrincipal(ctx context.Context, principal api.Principal, submission api.Submission) (api.Handle, error)
	SubmitControlLease(ctx context.Context, principal api.Principal, submission api.Submission) (api.Handle, error)
	TaskCounts(ctx context.Context) (api.AdminTaskCounts, error)
	QueuedTasks(ctx context.Context, query api.AdminQueueQuery) (api.TaskListPage, error)
}

type callLog struct{ events []string }

func (c *callLog) add(event string) { c.events = append(c.events, event) }
func (c *callLog) reset()           { c.events = nil }

func wantEvents(t *testing.T, log *callLog, want ...string) {
	t.Helper()
	if strings.Join(log.events, ",") != strings.Join(want, ",") {
		t.Fatalf("decision order = %v, want %v", log.events, want)
	}
}

var errUniqueConflict = errors.New("unique idempotency conflict")

type memoryIdem struct {
	fingerprint string
	taskID      string
	orderID     string
}

type memorySummary struct {
	userID  string
	orderID string
	item    api.TaskListItem
}

type memoryStore struct {
	log           *callLog
	tasks         map[string]api.TaskSnapshot
	idem          map[string]memoryIdem
	summaries     map[string]memorySummary
	epochs        map[string]int64
	checkCalls    int
	inserts       int
	lastDraft     api.Draft
	lastTx        tx.Tx
	lastKeyHash   string
	lastFprint    string
	checkErr      error
	insertErr     error
	execution     api.ExecutionTask
	loadErr       error
	releaseCall   int
	markCalled    int
	finishCalls   int
	claim         api.Claim
	claimOK       bool
	retryErr      error
	retryMedia    bool
	retryMiss     map[string]bool
	retryRequests map[string]api.RequeueResult
	attempts      map[string][]api.AttemptRecord
	listCalls     int
	listErr       error
	lastListUser  string
	lastListQuery api.TaskListQuery
}

func newMemoryStore(log *callLog) *memoryStore {
	return &memoryStore{
		log: log, tasks: map[string]api.TaskSnapshot{}, idem: map[string]memoryIdem{},
		summaries: map[string]memorySummary{}, epochs: map[string]int64{}, retryMiss: map[string]bool{},
		retryRequests: map[string]api.RequeueResult{}, attempts: map[string][]api.AttemptRecord{},
	}
}

func (s *memoryStore) CheckIdempotency(_ context.Context, keyHash, fingerprint string) (api.Handle, bool, error) {
	s.log.add("check_idempotency")
	s.checkCalls++
	s.lastKeyHash = keyHash
	s.lastFprint = fingerprint
	if s.checkErr != nil {
		return api.Handle{}, false, s.checkErr
	}
	rec, ok := s.idem[keyHash]
	if !ok {
		return api.Handle{}, false, nil
	}
	if rec.fingerprint != fingerprint {
		return api.Handle{}, false, api.ErrFingerprintMismatch
	}
	return api.Handle{TaskID: rec.taskID, OrderID: rec.orderID, Status: "queued", Replayed: true}, true, nil
}

func (s *memoryStore) seedWinner(taskID, orderID, status, fingerprint string) {
	keyHash := s.lastKeyHash
	s.idem[keyHash] = memoryIdem{fingerprint: fingerprint, taskID: taskID, orderID: orderID}
	s.tasks[taskID] = api.TaskSnapshot{
		ID: taskID, UserID: "user-1", Type: "canvas_image", ConsumerKind: "workbench",
		TargetKind: "workbench", TargetID: "user-1", Execution: api.Execution{Status: status, Stage: status},
		Billing: api.Billing{OrderID: orderID}, Resources: []api.TaskResource{},
	}
	s.summaries[taskID] = memorySummary{userID: "user-1", orderID: orderID, item: api.TaskListItem{
		ID: taskID, Type: "canvas_image", ConsumerKind: "workbench", TargetKind: "workbench",
		TargetID: "user-1", Status: status, Stage: status, AuthorizedMicrocredits: 1000,
		Resources: []api.TaskResource{},
	}}
	s.epochs[taskID] = 1
}

// memoryTaskItem projects one submitted draft into the summary row the real
// store derives from the tasks table.
func memoryTaskItem(draft api.Draft, status, stage string) api.TaskListItem {
	authorized := draft.Prepared.ChargeMicrocredits
	if draft.Prepared.Reserve.Microcredits > 0 {
		authorized = draft.Prepared.Reserve.Microcredits
	}
	return api.TaskListItem{
		ID: draft.TaskID, Type: draft.Prepared.TaskType, Capability: draft.Prepared.Capability,
		Operation: draft.Prepared.Operation, ConsumerKind: draft.Submission.ConsumerKind,
		TargetKind: draft.Submission.Target.Kind, TargetID: draft.Submission.Target.ID,
		WorkbenchKind: draft.Submission.WorkbenchKind, Application: draft.Submission.Application,
		BusinessRef: draft.Submission.BusinessRef, LogicalModelID: draft.Prepared.LogicalModelID,
		Model: draft.Prepared.Model, Status: status, Stage: stage, AuthorizedMicrocredits: authorized,
		Resources: []api.TaskResource{}, CreatedAt: draft.Now, UpdatedAt: draft.Now,
	}
}

// setStatus mutates the fake task's live status for list/retry scenarios.
func (s *memoryStore) setStatus(taskID, status, stage string) {
	snap := s.tasks[taskID]
	snap.Execution.Status, snap.Execution.Stage = status, stage
	s.tasks[taskID] = snap
	row := s.summaries[taskID]
	row.item.Status, row.item.Stage = status, stage
	s.summaries[taskID] = row
}

func (s *memoryStore) InsertSubmitted(_ context.Context, txn tx.Tx, draft api.Draft) error {
	s.log.add("insert_submitted")
	s.inserts++
	s.lastDraft = draft
	s.lastTx = txn
	if txn == nil {
		return errors.New("insert submitted without a transaction")
	}
	if draft.Grant.ID == "" || draft.Grant.Subject == "" || len(draft.Grant.Capabilities) == 0 || draft.Grant.ExpiresAt.IsZero() {
		return api.ErrInvalid
	}
	if s.insertErr != nil {
		return s.insertErr
	}
	if _, ok := s.idem[draft.KeyHash]; ok {
		return errUniqueConflict
	}
	s.idem[draft.KeyHash] = memoryIdem{fingerprint: draft.Fingerprint, taskID: draft.TaskID, orderID: draft.OrderID}
	s.tasks[draft.TaskID] = api.TaskSnapshot{
		ID: draft.TaskID, UserID: draft.Principal.UserID, Type: draft.Prepared.TaskType,
		ConsumerKind: draft.Submission.ConsumerKind, TargetKind: draft.Submission.Target.Kind,
		TargetID: draft.Submission.Target.ID, Execution: api.Execution{Status: "queued", Stage: "queued"},
		Billing: api.Billing{OrderID: draft.OrderID}, Resources: []api.TaskResource{},
		CreatedAt: draft.Now, UpdatedAt: draft.Now,
	}
	s.summaries[draft.TaskID] = memorySummary{userID: draft.Principal.UserID, orderID: draft.OrderID,
		item: memoryTaskItem(draft, "queued", "queued")}
	s.epochs[draft.TaskID] = 1
	return nil
}

func (s *memoryStore) InsertControlTask(_ context.Context, draft api.Draft) error {
	s.log.add("insert_control_task")
	if draft.Prepared.Unbilled != true || draft.Prepared.Reserve.Microcredits != 0 {
		return api.ErrInvalid
	}
	s.inserts++
	s.tasks[draft.TaskID] = api.TaskSnapshot{
		ID: draft.TaskID, UserID: draft.Principal.UserID, Type: draft.Prepared.TaskType,
		ConsumerKind: draft.Submission.ConsumerKind, TargetKind: draft.Submission.Target.Kind,
		TargetID: draft.Submission.Target.ID, Execution: api.Execution{Status: "queued", Stage: "queued", Unbilled: true},
		Resources: []api.TaskResource{}, CreatedAt: draft.Now, UpdatedAt: draft.Now,
	}
	s.summaries[draft.TaskID] = memorySummary{userID: draft.Principal.UserID, orderID: draft.OrderID,
		item: memoryTaskItem(draft, "queued", "queued")}
	s.epochs[draft.TaskID] = 1
	return nil
}

func (s *memoryStore) ReadTask(_ context.Context, taskID string) (api.TaskSnapshot, error) {
	snap, ok := s.tasks[taskID]
	if !ok {
		return api.TaskSnapshot{}, api.ErrNotFound
	}
	return snap, nil
}

func (s *memoryStore) ClaimNext(_ context.Context, consumerKind, capability, taskType, workerID string, now time.Time, lease time.Duration) (api.Claim, bool, error) {
	if strings.TrimSpace(consumerKind) == "" {
		return api.Claim{}, false, api.ErrInvalid
	}
	if !s.claimOK {
		return api.Claim{}, false, nil
	}
	task := api.ExecutionTask{TaskID: "task-1", UserID: "user-1", OwnerKind: "user",
		ConsumerKind: "workbench", TargetKind: "workbench", TargetID: "user-1", BillingOrderID: "order-1",
		GrantID: "grant-1", GrantSubject: "user-1", Capabilities: []string{"write"},
		GrantExpiresAt: now.Add(time.Hour), BindingEpoch: 2, TaskEpoch: 2, LeaseOwner: workerID,
		LeaseExpiresAt: now.Add(lease), Status: "running", Stage: "claimed", AuthorizedMicrocredits: 1000}
	leaseValue := api.Lease{TaskID: task.TaskID, WorkerID: workerID, Epoch: 2, ExpiresAt: task.LeaseExpiresAt,
		GrantExpiresAt: task.GrantExpiresAt, AuthorizedMicrocredits: 1000}
	return api.Claim{Lease: leaseValue, Task: task}, true, nil
}

func (s *memoryStore) LoadExecution(_ context.Context, taskID string) (api.ExecutionTask, error) {
	if s.loadErr != nil {
		return api.ExecutionTask{}, s.loadErr
	}
	if s.execution.TaskID == taskID {
		return s.execution, nil
	}
	row, ok := s.summaries[taskID]
	snap, snapOK := s.tasks[taskID]
	if !ok || !snapOK {
		return api.ExecutionTask{}, api.ErrNotFound
	}
	return api.ExecutionTask{
		TaskID: taskID, UserID: row.userID, OwnerKind: "user",
		ConsumerKind: row.item.ConsumerKind, TargetKind: row.item.TargetKind, TargetID: row.item.TargetID,
		BillingOrderID: row.orderID, Status: snap.Execution.Status, Stage: snap.Execution.Stage,
		TaskEpoch: s.epochs[taskID], BindingEpoch: s.epochs[taskID],
		CancelRequestedAt: snap.Execution.CancelRequestedAt, CancelReason: snap.Execution.CancelReason,
		ProviderCancelStatus: snap.Execution.ProviderCancelStatus,
	}, nil
}

func (s *memoryStore) MarkAccepted(context.Context, string, string, string, int64, time.Time) error {
	s.markCalled++
	return nil
}

func (s *memoryStore) FinishTask(context.Context, string, string, int64, api.Completion, time.Time) error {
	s.finishCalls++
	return nil
}

func (s *memoryStore) ReleaseLease(context.Context, string, string, time.Time) error {
	s.releaseCall++
	return nil
}

func (s *memoryStore) RenewLease(context.Context, string, string, int64, time.Time, time.Duration) (api.Lease, error) {
	return api.Lease{}, api.ErrLeaseLost
}

func (s *memoryStore) FinishCanceled(_ context.Context, taskID string, epoch int64, fromStatus, _ string, reason string, now time.Time) (bool, error) {
	snap, ok := s.tasks[taskID]
	row, rowOK := s.summaries[taskID]
	if !ok || !rowOK || snap.Execution.Status != fromStatus || s.epochs[taskID] != epoch {
		return false, nil
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "canceled by owner"
	}
	snap.Execution.Status = "canceled"
	snap.Execution.Stage = "canceled"
	snap.Execution.CancelRequested = true
	snap.Execution.CancelRequestedAt = now
	snap.Execution.CancelReason = reason
	snap.Execution.Error = reason
	snap.CompletedAt = now
	snap.UpdatedAt = now
	s.tasks[taskID] = snap
	row.item.Status = "canceled"
	row.item.Stage = "canceled"
	row.item.CancelRequested = true
	row.item.Error = reason
	row.item.CompletedAt = now
	row.item.UpdatedAt = now
	s.summaries[taskID] = row
	s.epochs[taskID]++
	return true, nil
}

func (s *memoryStore) RequestCancel(_ context.Context, taskID string, epoch int64, _ string, reason string, providerAccepted bool, now time.Time) (bool, error) {
	snap, ok := s.tasks[taskID]
	row, rowOK := s.summaries[taskID]
	if !ok || !rowOK || snap.Execution.Status != "running" || s.epochs[taskID] != epoch {
		return false, nil
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "canceled by owner"
	}
	if !snap.Execution.CancelRequested {
		snap.Execution.CancelRequested = true
		snap.Execution.CancelRequestedAt = now
		snap.Execution.CancelReason = reason
	}
	if providerAccepted && snap.Execution.ProviderCancelStatus == "" {
		snap.Execution.ProviderCancelStatus = "requested"
	}
	snap.UpdatedAt = now
	s.tasks[taskID] = snap
	row.item.CancelRequested = true
	row.item.ProviderCancelStatus = snap.Execution.ProviderCancelStatus
	s.summaries[taskID] = row
	return true, nil
}

func (s *memoryStore) ListInFlightByTarget(context.Context, string, string, string) ([]api.TaskSnapshot, error) {
	return []api.TaskSnapshot{}, nil
}

// ActiveCount derives the owner's non-terminal task count from the fake task
// rows, the same wording the SQL store counts: queued or running, and never the
// unbilled control-lease task. It adds no call-log event so existing
// wantEvents sequences stay exact.
func (s *memoryStore) ActiveCount(_ context.Context, userID string) (int, error) {
	count := 0
	for _, snap := range s.tasks {
		if snap.UserID != userID || snap.Execution.Unbilled {
			continue
		}
		if snap.Execution.Status == "queued" || snap.Execution.Status == "running" {
			count++
		}
	}
	return count, nil
}

func (s *memoryStore) ListTasks(_ context.Context, userID string, query api.TaskListQuery) (api.TaskListPage, error) {
	s.listCalls++
	s.lastListUser = userID
	s.lastListQuery = query
	if s.listErr != nil {
		return api.TaskListPage{}, s.listErr
	}
	rows := make([]api.TaskListItem, 0, len(s.summaries))
	for _, row := range s.summaries {
		if row.userID != userID {
			continue
		}
		item := row.item
		switch {
		case query.Status != "" && item.Status != query.Status:
			continue
		case query.TargetKind != "" && item.TargetKind != query.TargetKind:
			continue
		case query.TargetID != "" && item.TargetID != query.TargetID:
			continue
		case query.ConsumerKind != "" && item.ConsumerKind != query.ConsumerKind:
			continue
		case query.Type != "" && item.Type != query.Type:
			continue
		case query.Capability != "" && item.Capability != query.Capability:
			continue
		case query.LogicalModelID != "" && item.LogicalModelID != query.LogicalModelID:
			continue
		case query.Model != "" && item.Model != query.Model:
			continue
		}
		if item.Resources == nil {
			item.Resources = []api.TaskResource{}
		}
		rows = append(rows, item)
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].CreatedAt.Equal(rows[j].CreatedAt) {
			return rows[i].CreatedAt.After(rows[j].CreatedAt)
		}
		return rows[i].ID > rows[j].ID
	})
	total := int64(len(rows))
	start := (query.Page - 1) * query.PageSize
	if start > len(rows) {
		start = len(rows)
	}
	end := start + query.PageSize
	if end > len(rows) {
		end = len(rows)
	}
	items := make([]api.TaskListItem, end-start)
	copy(items, rows[start:end])
	return api.TaskListPage{Items: items, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

// AdminTaskCounts derives the platform-wide status buckets from the fake task
// rows, excluding unbilled control leases the same wording the SQL store uses.
func (s *memoryStore) AdminTaskCounts(_ context.Context) (api.AdminTaskCounts, error) {
	var out api.AdminTaskCounts
	for _, snap := range s.tasks {
		if snap.Execution.Unbilled {
			continue
		}
		out.Total++
		switch snap.Execution.Status {
		case "queued":
			out.Queued++
		case "running":
			out.Running++
		case "succeeded":
			out.Succeeded++
		case "failed":
			out.Failed++
		case "canceled":
			out.Canceled++
		}
	}
	return out, nil
}

// ListQueuedTasks returns the fake non-terminal rows, global scope, oldest
// first, paged the same way the SQL store lists them. Unbilled control leases
// are excluded like the real store.
func (s *memoryStore) ListQueuedTasks(_ context.Context, query api.AdminQueueQuery) (api.TaskListPage, error) {
	if query.Page < 1 || query.PageSize < 1 || query.PageSize > api.MaxTaskPageSize {
		return api.TaskListPage{}, api.ErrInvalid
	}
	rows := make([]api.TaskListItem, 0, len(s.summaries))
	for id, row := range s.summaries {
		snap := s.tasks[id]
		if snap.Execution.Unbilled {
			continue
		}
		if snap.Execution.Status != "queued" && snap.Execution.Status != "running" {
			continue
		}
		item := row.item
		if item.Resources == nil {
			item.Resources = []api.TaskResource{}
		}
		rows = append(rows, item)
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].CreatedAt.Equal(rows[j].CreatedAt) {
			return rows[i].CreatedAt.Before(rows[j].CreatedAt)
		}
		return rows[i].ID < rows[j].ID
	})
	total := int64(len(rows))
	start := (query.Page - 1) * query.PageSize
	if start > len(rows) {
		start = len(rows)
	}
	end := start + query.PageSize
	if end > len(rows) {
		end = len(rows)
	}
	items := make([]api.TaskListItem, end-start)
	copy(items, rows[start:end])
	return api.TaskListPage{Items: items, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

func (s *memoryStore) ListDueDeliveries(context.Context, time.Time, int) ([]api.TaskSnapshot, error) {
	return nil, nil
}

// ListTaskLogs satisfies api.Store. The contract suite does not exercise the
// log read axis; the log facade and store have their own narrow tests and an
// empty page is the truthful answer for the in-memory fixture.
func (s *memoryStore) ListTaskLogs(_ context.Context, _ string, query api.TaskLogQuery) (api.TaskLogPage, error) {
	return api.TaskLogPage{Items: []api.TaskLogEntry{}, Total: 0, Page: query.Page, PageSize: query.PageSize}, nil
}

func (s *memoryStore) ClaimDelivery(context.Context, string, string, time.Time, time.Duration) (bool, error) {
	return false, nil
}

func (s *memoryStore) MarkDelivered(context.Context, string, string, time.Time) (bool, error) {
	return false, nil
}

func (s *memoryStore) RecordDeliveryFailure(context.Context, string, string, string, string, time.Time, time.Time) (bool, error) {
	return false, nil
}

func (s *memoryStore) LoadRecoveryRequest(context.Context, string) (api.RecoveryRecord, bool, error) {
	return api.RecoveryRecord{}, false, nil
}

func (s *memoryStore) InsertRecoveryPending(context.Context, api.RecoveryRecord) (bool, error) {
	return false, nil
}

func (s *memoryStore) MarkRecoveryRecovered(context.Context, string, string, time.Time) error {
	return nil
}

func (s *memoryStore) MarkRecoveryFailed(context.Context, string, string, time.Time) error {
	return nil
}

func (s *memoryStore) RequeueForRecovery(context.Context, string, string, time.Time, func(tx.Tx) error) (bool, error) {
	return true, nil
}

func (s *memoryStore) CompleteRecovered(_ context.Context, taskID, _ string, resource api.TaskResource, _ time.Time, then func(tx.Tx) error) (bool, error) {
	if then != nil {
		if err := then(memoryTx{}); err != nil {
			return false, err
		}
	}
	snap, ok := s.tasks[taskID]
	if !ok {
		return false, nil
	}
	snap.Execution.Status = "succeeded"
	snap.Execution.Stage = "completed"
	snap.Resources = []api.TaskResource{resource}
	s.tasks[taskID] = snap
	return true, nil
}

func (s *memoryStore) LoadRescueFacts(_ context.Context, userID, taskID string) (api.RescueFacts, bool, error) {
	snap, ok := s.tasks[taskID]
	if !ok || snap.UserID != userID {
		return api.RescueFacts{}, false, nil
	}
	return api.RescueFacts{
		Status: snap.Execution.Status, OrderID: snap.Billing.OrderID,
		TargetKind: snap.TargetKind, TargetID: snap.TargetID, ConsumerKind: snap.ConsumerKind,
		Resources: snap.Resources,
	}, true, nil
}

func (s *memoryStore) SaveRescueCheckpoint(_ context.Context, _, _, checkpointJSON string, _ time.Time) error {
	_ = checkpointJSON
	return nil
}

func (s *memoryStore) ClaimRecovery(context.Context, string, string, time.Time, time.Duration) (bool, error) {
	return true, nil
}

func (s *memoryStore) ReleaseRecoveryLease(context.Context, string, string) error {
	return nil
}

type memorySink struct{ calls int }

func (s *memorySink) Deliver(context.Context, string, string, api.Completion) error {
	s.calls++
	return nil
}

func (s *memoryStore) LoadRetry(_ context.Context, userID, taskID string) (int64, bool, bool, string, bool, error) {
	if s.retryErr != nil {
		return 0, false, false, "", false, s.retryErr
	}
	if s.retryMiss[taskID] {
		return 0, false, false, "", false, nil
	}
	row, ok := s.summaries[taskID]
	if !ok || row.userID != userID {
		return 0, false, false, "", false, nil
	}
	if row.orderID == "" {
		return 0, false, s.retryMedia, "", true, nil
	}
	return row.item.AuthorizedMicrocredits, row.item.AuthorizedMicrocredits > 0, s.retryMedia, row.orderID, true, nil
}

func (s *memoryStore) GetRetryRequest(_ context.Context, taskID, idempotencyKey string) (api.RequeueResult, bool, error) {
	res, ok := s.retryRequests[taskID+"\x00"+idempotencyKey]
	if !ok {
		return api.RequeueResult{}, false, nil
	}
	res.Replayed = true
	return res, true, nil
}

func (s *memoryStore) RequeueTx(_ context.Context, txn tx.Tx, draft api.RequeueDraft) (api.RequeueResult, error) {
	if txn == nil {
		return api.RequeueResult{}, api.ErrInvalid
	}
	return s.requeueMemory(draft)
}

func (s *memoryStore) RequeueTask(_ context.Context, draft api.RequeueDraft) (api.RequeueResult, error) {
	return s.requeueMemory(draft)
}

func (s *memoryStore) requeueMemory(draft api.RequeueDraft) (api.RequeueResult, error) {
	if existing, ok, err := s.GetRetryRequest(context.Background(), draft.TaskID, draft.IdempotencyKey); err != nil || ok {
		return existing, err
	}
	snap, ok := s.tasks[draft.TaskID]
	if !ok || snap.UserID != draft.UserID {
		return api.RequeueResult{}, api.ErrNotFound
	}
	if snap.Execution.Status != "failed" && snap.Execution.Status != "canceled" {
		return api.RequeueResult{}, api.ErrConflict
	}
	nextEpoch := s.epochs[draft.TaskID] + 1
	s.epochs[draft.TaskID] = nextEpoch
	nextAttempt := len(s.attempts[draft.TaskID]) + 1
	if snap.Execution.Attempts >= nextAttempt {
		nextAttempt = snap.Execution.Attempts + 1
	}
	s.setStatus(draft.TaskID, "queued", "requeued")
	res := api.RequeueResult{TaskID: draft.TaskID, Status: "queued", AttemptNo: nextAttempt, LeaseEpoch: nextEpoch}
	s.retryRequests[draft.TaskID+"\x00"+draft.IdempotencyKey] = res
	s.attempts[draft.TaskID] = append(s.attempts[draft.TaskID], api.AttemptRecord{
		AttemptID: fmt.Sprintf("att-%s-%d", draft.TaskID, nextAttempt), TaskID: draft.TaskID,
		AttemptNo: nextAttempt, LeaseEpoch: nextEpoch, Status: "queued",
	})
	return res, nil
}

func (s *memoryStore) ListAttempts(_ context.Context, taskID string) ([]api.AttemptRecord, error) {
	items := s.attempts[taskID]
	if items == nil {
		return []api.AttemptRecord{}, nil
	}
	out := make([]api.AttemptRecord, len(items))
	copy(out, items)
	return out, nil
}

func (s *memoryStore) TaskFactForOrder(context.Context, string) (string, bool, bool, bool, bool, error) {
	return "", false, false, false, false, nil
}

type memoryAuthorizer struct {
	log                  *callLog
	calls                int
	cancelCalls          int
	lastCancelTarget     api.Target
	lastCancelConsumer   string
	lastCancelCapability string
	now                  time.Time
	deny                 bool
	err                  error
	grant                *api.TaskControlGrant
}

func (a *memoryAuthorizer) Authorize(_ context.Context, principal api.Principal, _ string, _ api.Target, _, _, _ string) (api.TaskControlGrant, error) {
	a.log.add("authorize")
	a.calls++
	if a.err != nil {
		return api.TaskControlGrant{}, a.err
	}
	if a.deny {
		return api.TaskControlGrant{}, fmt.Errorf("%w: target is not owned by principal", api.ErrDenied)
	}
	if a.grant != nil {
		return *a.grant, nil
	}
	return api.TaskControlGrant{
		ID: "grant-1", ExpiresAt: a.now.Add(time.Hour), Subject: principal.UserID,
		OwnerUserID: principal.UserID, Capabilities: []identity.Capability{"write"},
	}, nil
}

func (a *memoryAuthorizer) AuthorizeCancel(_ context.Context, principal api.Principal, target api.Target, consumerKind, capability string) error {
	a.log.add("authorize_cancel")
	a.cancelCalls++
	a.lastCancelTarget = target
	a.lastCancelConsumer = consumerKind
	a.lastCancelCapability = capability
	if a.err != nil {
		return a.err
	}
	if a.deny {
		return fmt.Errorf("%w: target is not owned by principal", api.ErrDenied)
	}
	if principal.UserID == "" || principal.OwnerKind != "user" || consumerKind == "" || capability == "" {
		return fmt.Errorf("%w: cancel authorization is incomplete", api.ErrDenied)
	}
	return nil
}

type memoryPreparer struct {
	log          *callLog
	calls        int
	afterPrepare func()
	prepared     api.Prepared
	hasPrepared  bool
	err          error
}

func defaultPrepared() api.Prepared {
	return api.Prepared{
		TaskType: "canvas_image", Capability: "image", Operation: "text_to_image",
		LogicalModelID: "model-1", LogicalModelRevisionID: "rev-1", RouteID: "route-1",
		ChannelModelID: "cm-1", ChannelID: "channel-1", Model: "mock-image", Protocol: "image.openai",
		InputJSON:          json.RawMessage(`{"prompt":"safe token=sk-secret-token-123","api_key":"hidden"}`),
		PlanJSON:           json.RawMessage(`{"authorization":"Bearer supersecret"}`),
		ChargeMicrocredits: 1000, MultiplierBPS: 10000,
		Reserve: api.ReserveSnapshot{
			Capability: "image", BillingMode: "fixed", Microcredits: 1000,
			Model: "mock-image", LogicalModelID: "model-1", ChannelID: "channel-1", ChannelModelID: "cm-1",
			ChargeLimitSet: true, ChargeLimitMicrocredits: 1000, MultiplierBPS: 10000,
			PriceTierID: "tier-1", PriceTierVersion: 3, UserGroup: "default", PriceCurrency: "CNY",
			CurrencyRateMicrocredits: 10000, VideoFormulaTokens: 7, ReferenceVideoDurationMillis: 5000,
			ReferenceVideoPixels: 1280, InputTokenPriceMicrocredits: 11, OutputTokenPriceMicrocredits: 22,
			CachedTokenPriceMicrocredits: 3, CacheWriteTokenPriceMicrocredits: 4, UnitPriceMicrocredits: 5,
		},
	}
}

func (p *memoryPreparer) Prepare(context.Context, api.PrepareRequest) (api.Prepared, error) {
	p.log.add("prepare")
	p.calls++
	if p.afterPrepare != nil {
		p.afterPrepare()
	}
	if p.err != nil {
		return api.Prepared{}, p.err
	}
	if p.hasPrepared {
		return p.prepared, nil
	}
	return defaultPrepared(), nil
}

// memoryTx is a non-nil transaction marker. The fake store only checks that
// the callback received a tx.Tx; it performs no SQL.
type memoryTx struct{}

func (memoryTx) Exec(context.Context, string, ...any) (int64, error) {
	return 0, errors.New("memory tx does not execute SQL")
}

func (memoryTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, errors.New("memory tx does not query SQL")
}

type memoryBilling struct {
	log               *callLog
	orders            map[string]billingapi.Order
	reserveCalls      int
	thenCalls         int
	orderCalls        int
	runningCalls      int
	settleCalls       int
	lastRequest       api.OrderReserveRequest
	lastUsage         api.Usage
	lastSettleOrderID string
	reserveErr        error
	settleErr         error
	reserveOverride   func(ctx context.Context, request api.OrderReserveRequest, then func(tx.Tx) error) (string, bool, error)
}

func (b *memoryBilling) Reserve(ctx context.Context, request api.OrderReserveRequest, then func(tx.Tx) error) (string, bool, error) {
	b.log.add("reserve")
	b.reserveCalls++
	b.lastRequest = request
	if b.reserveOverride != nil {
		return b.reserveOverride(ctx, request, then)
	}
	if b.reserveErr != nil {
		return "", false, b.reserveErr
	}
	b.thenCalls++
	if err := then(memoryTx{}); err != nil {
		// Mirrors the real adapter: Then ran, so wrote is true, but the billing
		// order/hold and the callback rows roll back together.
		return "", true, err
	}
	b.orders[request.OrderID] = billingapi.Order{
		ID: request.OrderID, UserID: request.UserID, Capability: request.Capability, Status: "reserved",
		ReservedMicrocredits: request.Microcredits, ChargeLimitSet: request.ChargeLimitSet,
		ChargeLimitMicrocredits: request.ChargeLimitMicrocredits,
	}
	return request.OrderID, true, nil
}

func (b *memoryBilling) Order(_ context.Context, orderID string) (billingapi.Order, error) {
	b.log.add("order")
	b.orderCalls++
	order, ok := b.orders[orderID]
	if !ok {
		return billingapi.Order{}, errors.New("missing order")
	}
	return order, nil
}

func (b *memoryBilling) MarkRunning(context.Context, string, string) error {
	b.log.add("mark_running")
	b.runningCalls++
	return nil
}

func (b *memoryBilling) Settle(_ context.Context, orderID string, usage api.Usage) error {
	b.log.add("settle")
	b.settleCalls++
	b.lastSettleOrderID = orderID
	b.lastUsage = usage
	return b.settleErr
}

type memoryWake struct {
	log   *callLog
	calls int
	err   error
}

func (w *memoryWake) Wake(context.Context, string) error {
	w.log.add("wake")
	w.calls++
	return w.err
}

type fixture struct {
	deps     api.Deps
	now      time.Time
	log      *callLog
	store    *memoryStore
	auth     *memoryAuthorizer
	preparer *memoryPreparer
	billing  *memoryBilling
	wake     *memoryWake
}

func newFixture() *fixture {
	log := &callLog{}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	store := newMemoryStore(log)
	auth := &memoryAuthorizer{log: log, now: now}
	prep := &memoryPreparer{log: log}
	billing := &memoryBilling{log: log, orders: map[string]billingapi.Order{}}
	wake := &memoryWake{log: log}
	f := &fixture{now: now, log: log, store: store, auth: auth, preparer: prep, billing: billing, wake: wake}
	seq := 0
	f.deps = api.Deps{
		Store: store, Authorizer: auth, CancelAuthorizer: auth, Preparer: prep, Billing: billing, Wake: wake,
		Sinks: &memorySink{},
		Now:   func() time.Time { return f.now },
		NewID: func() (string, error) {
			seq++
			switch seq {
			case 1:
				return "task-1", nil
			case 2:
				return "order-1", nil
			default:
				return fmt.Sprintf("id-%d", seq), nil
			}
		},
	}
	return f
}

func principal() api.Principal {
	return api.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user", Capabilities: []identity.Capability{"write"}}
}

func submission() api.Submission {
	return api.Submission{Target: api.Target{Kind: "workbench", ID: "user-1"}, ConsumerKind: "workbench",
		IdempotencyKey: "key-1", Intent: api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"}}
}

func mustModule[T any](t *testing.T, f *fixture, newModule func(api.Deps) (T, error)) T {
	t.Helper()
	svc, err := newModule(f.deps)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// Run executes the task contract suite.
func Run[T controlPlane](t *testing.T, newModule func(api.Deps) (T, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("submit_authorizes_before_preflight", func(t *testing.T) {
		f := newFixture()
		f.auth.deny = true
		svc := mustModule(t, f, newModule)
		if _, err := svc.SubmitForPrincipal(ctx, principal(), submission()); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("want ErrDenied, got %v", err)
		}
		if f.auth.calls != 1 || f.preparer.calls != 0 || f.store.inserts != 0 ||
			f.billing.reserveCalls != 0 || f.wake.calls != 0 {
			t.Fatalf("authorization order violated: auth=%d prep=%d inserts=%d reserve=%d wake=%d",
				f.auth.calls, f.preparer.calls, f.store.inserts, f.billing.reserveCalls, f.wake.calls)
		}
		wantEvents(t, f.log, "authorize")
	})

	t.Run("submit_commits_inside_reserve_callback_and_wakes_once", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		handle, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil {
			t.Fatal(err)
		}
		if handle.TaskID != "task-1" || handle.OrderID != "order-1" || handle.Status != "queued" || handle.Replayed {
			t.Fatalf("handle = %+v", handle)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency", "prepare", "reserve", "insert_submitted", "wake")
		if f.billing.reserveCalls != 1 || f.billing.thenCalls != 1 || f.store.inserts != 1 || f.wake.calls != 1 {
			t.Fatalf("calls reserve=%d then=%d inserts=%d wake=%d",
				f.billing.reserveCalls, f.billing.thenCalls, f.store.inserts, f.wake.calls)
		}
		if f.store.lastTx == nil {
			t.Fatal("InsertSubmitted did not receive the reserve callback transaction")
		}
		draft := f.store.lastDraft
		if draft.TaskID != handle.TaskID || draft.OrderID != handle.OrderID || draft.Grant.ID != "grant-1" ||
			draft.Grant.Subject != "user-1" || draft.Grant.OwnerUserID != "user-1" ||
			len(draft.Grant.Capabilities) != 1 || draft.Grant.Capabilities[0] != "write" {
			t.Fatalf("draft = %+v", draft)
		}
		if strings.Contains(string(draft.Prepared.InputJSON), "sk-secret") ||
			strings.Contains(string(draft.Prepared.InputJSON), "hidden") ||
			strings.Contains(string(draft.Prepared.PlanJSON), "supersecret") {
			t.Fatalf("secret survived redaction: input=%s plan=%s", string(draft.Prepared.InputJSON), string(draft.Prepared.PlanJSON))
		}
		request := f.billing.lastRequest
		if request.UserID != "user-1" || request.OrderID != handle.OrderID ||
			request.IdempotencyKey != "task:"+handle.TaskID {
			t.Fatalf("reserve request identity = %+v", request)
		}
		snapshot := api.ReserveSnapshot{
			Capability: request.Capability, BillingMode: request.BillingMode, Microcredits: request.Microcredits,
			Model: request.Model, LogicalModelID: request.LogicalModelID, ChannelID: request.ChannelID,
			ChannelModelID: request.ChannelModelID, Quantity: request.Quantity,
			Resolution: request.Resolution, VideoSeconds: request.VideoSeconds,
			ChargeLimitSet: request.ChargeLimitSet, ChargeLimitMicrocredits: request.ChargeLimitMicrocredits,
			MultiplierBPS: request.MultiplierBPS, PriceTierID: request.PriceTierID, PriceTierVersion: request.PriceTierVersion,
			UserGroup: request.UserGroup, PriceCurrency: request.PriceCurrency,
			CurrencyRateMicrocredits: request.CurrencyRateMicrocredits, VideoFormulaTokens: request.VideoFormulaTokens,
			ReferenceVideoDurationMillis:     request.ReferenceVideoDurationMillis,
			ReferenceVideoPixels:             request.ReferenceVideoPixels,
			InputTokenPriceMicrocredits:      request.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits:     request.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits:     request.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: request.CacheWriteTokenPriceMicrocredits,
			UnitPriceMicrocredits:            request.UnitPriceMicrocredits,
		}
		if snapshot != defaultPrepared().Reserve || snapshot != draft.Prepared.Reserve {
			t.Fatalf("reserve snapshot drifted: request=%+v draft=%+v", snapshot, draft.Prepared.Reserve)
		}
		if f.billing.orders[handle.OrderID].Status != "reserved" {
			t.Fatal("reserve did not commit the order")
		}
	})

	t.Run("submit_replay_is_early_and_different_fingerprint_conflicts", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		first, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil {
			t.Fatal(err)
		}
		f.log.reset()
		prepares, inserts, reserves := f.preparer.calls, f.store.inserts, f.billing.reserveCalls
		second, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil || !second.Replayed || second.TaskID != first.TaskID || second.OrderID != first.OrderID ||
			second.Status != first.Status {
			t.Fatalf("second=%+v want=%+v err=%v", second, first, err)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency")
		if f.preparer.calls != prepares || f.store.inserts != inserts || f.billing.reserveCalls != reserves || f.wake.calls != 1 {
			t.Fatalf("replay had side effects: prep=%d inserts=%d reserve=%d wake=%d",
				f.preparer.calls, f.store.inserts, f.billing.reserveCalls, f.wake.calls)
		}
		f.log.reset()
		changed := submission()
		changed.Intent.Prompt = "a different cat"
		if _, err := svc.SubmitForPrincipal(ctx, principal(), changed); !errors.Is(err, api.ErrFingerprintMismatch) {
			t.Fatalf("want ErrFingerprintMismatch, got %v", err)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency")
		if f.preparer.calls != prepares {
			t.Fatal("fingerprint conflict reached preflight")
		}
	})

	t.Run("reserve_replay_before_commit_returns_original_handle", func(t *testing.T) {
		f := newFixture()
		f.preparer.afterPrepare = func() { f.store.seedWinner("winner-task", "winner-order", "queued", f.store.lastFprint) }
		f.billing.reserveOverride = func(context.Context, api.OrderReserveRequest, func(tx.Tx) error) (string, bool, error) {
			return "winner-order", false, nil
		}
		svc := mustModule(t, f, newModule)
		handle, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil || !handle.Replayed || handle.TaskID != "winner-task" || handle.OrderID != "winner-order" ||
			handle.Status != "queued" {
			t.Fatalf("handle=%+v err=%v", handle, err)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency", "prepare", "reserve", "check_idempotency")
		if f.store.checkCalls != 2 || f.store.inserts != 0 || f.billing.thenCalls != 0 ||
			f.billing.reserveCalls != 1 || f.wake.calls != 0 {
			t.Fatalf("replay path calls check=%d inserts=%d then=%d reserve=%d wake=%d",
				f.store.checkCalls, f.store.inserts, f.billing.thenCalls, f.billing.reserveCalls, f.wake.calls)
		}
	})

	t.Run("unique_conflict_race_resolves_to_concurrent_winner", func(t *testing.T) {
		f := newFixture()
		f.preparer.afterPrepare = func() { f.store.seedWinner("winner-task", "winner-order", "queued", f.store.lastFprint) }
		svc := mustModule(t, f, newModule)
		handle, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil || !handle.Replayed || handle.TaskID != "winner-task" || handle.OrderID != "winner-order" {
			t.Fatalf("handle=%+v err=%v", handle, err)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency", "prepare", "reserve", "insert_submitted", "check_idempotency")
		if f.store.checkCalls != 2 || f.store.inserts != 1 || f.billing.thenCalls != 1 || f.wake.calls != 0 {
			t.Fatalf("race calls check=%d inserts=%d then=%d wake=%d",
				f.store.checkCalls, f.store.inserts, f.billing.thenCalls, f.wake.calls)
		}
		if _, ok := f.billing.orders["order-1"]; ok {
			t.Fatal("losing reserve order survived the rolled-back callback")
		}
	})

	t.Run("unique_conflict_race_with_other_fingerprint_is_rejected", func(t *testing.T) {
		f := newFixture()
		f.preparer.afterPrepare = func() {
			f.store.seedWinner("winner-task", "winner-order", "queued", "different-fingerprint")
		}
		svc := mustModule(t, f, newModule)
		handle, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if !errors.Is(err, api.ErrFingerprintMismatch) {
			t.Fatalf("want ErrFingerprintMismatch, got %v", err)
		}
		if handle.TaskID != "" || f.wake.calls != 0 {
			t.Fatalf("mismatched race leaked a handle=%+v or woke (%d)", handle, f.wake.calls)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency", "prepare", "reserve", "insert_submitted", "check_idempotency")
	})

	t.Run("reserve_failures_are_not_swallowed", func(t *testing.T) {
		reserveBoom := errors.New("billing unavailable")
		f := newFixture()
		f.billing.reserveErr = reserveBoom
		svc := mustModule(t, f, newModule)
		if _, err := svc.SubmitForPrincipal(ctx, principal(), submission()); !errors.Is(err, reserveBoom) {
			t.Fatalf("reserve error swallowed: %v", err)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency", "prepare", "reserve", "check_idempotency")
		if f.billing.thenCalls != 0 || f.store.inserts != 0 || f.wake.calls != 0 {
			t.Fatalf("failed reserve ran Then or woke: then=%d inserts=%d wake=%d",
				f.billing.thenCalls, f.store.inserts, f.wake.calls)
		}

		insertBoom := errors.New("task insert failed")
		f2 := newFixture()
		f2.store.insertErr = insertBoom
		svc2 := mustModule(t, f2, newModule)
		if _, err := svc2.SubmitForPrincipal(ctx, principal(), submission()); !errors.Is(err, insertBoom) {
			t.Fatalf("Then error swallowed: %v", err)
		}
		if f2.billing.thenCalls != 1 || f2.store.inserts != 1 || f2.wake.calls != 0 || len(f2.billing.orders) != 0 {
			t.Fatalf("Then failure not reported cleanly: then=%d inserts=%d wake=%d orders=%d",
				f2.billing.thenCalls, f2.store.inserts, f2.wake.calls, len(f2.billing.orders))
		}
		wantEvents(t, f2.log, "authorize", "check_idempotency", "prepare", "reserve", "insert_submitted", "check_idempotency")

		f3 := newFixture()
		f3.billing.reserveOverride = func(context.Context, api.OrderReserveRequest, func(tx.Tx) error) (string, bool, error) {
			return "", false, nil
		}
		svc3 := mustModule(t, f3, newModule)
		if _, err := svc3.SubmitForPrincipal(ctx, principal(), submission()); err == nil {
			t.Fatal("reserve replay without a task record was accepted")
		}
		if f3.wake.calls != 0 {
			t.Fatal("replayed reserve without a task woke the worker")
		}

		f4 := newFixture()
		f4.billing.reserveOverride = func(_ context.Context, request api.OrderReserveRequest, then func(tx.Tx) error) (string, bool, error) {
			f4.billing.thenCalls++
			if err := then(memoryTx{}); err != nil {
				return "", true, err
			}
			return "unexpected-order", true, nil
		}
		svc4 := mustModule(t, f4, newModule)
		if _, err := svc4.SubmitForPrincipal(ctx, principal(), submission()); !errors.Is(err, api.ErrBillingUnavailable) {
			t.Fatalf("mismatched reserve order id err = %v", err)
		}
		if f4.wake.calls != 0 {
			t.Fatal("mismatched reserve order id woke the worker")
		}
	})

	t.Run("grant_must_be_complete_and_live", func(t *testing.T) {
		cases := []struct {
			name  string
			grant api.TaskControlGrant
		}{
			{"missing_id", api.TaskControlGrant{ExpiresAt: time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC), Subject: "user-1", Capabilities: []identity.Capability{"write"}}},
			{"missing_subject", api.TaskControlGrant{ID: "grant-1", ExpiresAt: time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC), Capabilities: []identity.Capability{"write"}}},
			{"missing_capabilities", api.TaskControlGrant{ID: "grant-1", ExpiresAt: time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC), Subject: "user-1"}},
			{"expired", api.TaskControlGrant{ID: "grant-1", ExpiresAt: time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC), Subject: "user-1", Capabilities: []identity.Capability{"write"}}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				f := newFixture()
				grant := tc.grant
				f.auth.grant = &grant
				svc := mustModule(t, f, newModule)
				if _, err := svc.SubmitForPrincipal(ctx, principal(), submission()); !errors.Is(err, api.ErrDenied) {
					t.Fatalf("want ErrDenied, got %v", err)
				}
				wantEvents(t, f.log, "authorize")
				if f.store.checkCalls != 0 || f.preparer.calls != 0 || f.billing.reserveCalls != 0 {
					t.Fatal("invalid grant reached replay check, preflight or billing")
				}
			})
		}
	})

	t.Run("quote_is_no_write_and_authorized", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		quote, err := svc.QuoteTask(ctx, principal(), api.Target{Kind: "workbench", ID: "user-1"},
			api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"})
		if err != nil || quote.AmountMicrocredits != 1000 || quote.MultiplierBPS != 10000 {
			t.Fatalf("quote=%+v err=%v", quote, err)
		}
		wantEvents(t, f.log, "authorize", "prepare")
		if f.store.checkCalls != 0 || f.store.inserts != 0 || f.billing.reserveCalls != 0 ||
			f.wake.calls != 0 || f.auth.calls != 1 || f.preparer.calls != 1 {
			t.Fatalf("quote had side effects: check=%d inserts=%d reserve=%d wake=%d auth=%d prep=%d",
				f.store.checkCalls, f.store.inserts, f.billing.reserveCalls, f.wake.calls, f.auth.calls, f.preparer.calls)
		}
		f.auth.deny = true
		if _, err := svc.QuoteTask(ctx, principal(), api.Target{Kind: "workbench", ID: "user-1"},
			api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"}); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("denied quote err=%v", err)
		}
		if f.preparer.calls != 1 {
			t.Fatal("denied quote reached pricing")
		}
	})

	t.Run("snapshot_is_unified_and_owner_only", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		handle, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil {
			t.Fatal(err)
		}
		f.billing.orders[handle.OrderID] = billingapi.Order{ID: handle.OrderID, UserID: "user-1", Status: "settled",
			ReservedMicrocredits: 1000, ActualMicrocredits: 900, RefundedMicrocredits: 50}
		snap, err := svc.Snapshot(ctx, principal(), handle.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Billing.Status != "settled" || snap.Billing.Amount != 1000 || snap.Billing.Charged != 900 ||
			snap.Billing.Refunded != 50 || snap.Resources == nil || snap.Actions == nil ||
			snap.Execution.Status != "queued" {
			t.Fatalf("snapshot incomplete: %+v", snap)
		}
		// The read-only provider projection fields pass through the snapshot
		// join untouched. The seeded fake records no upstream status and no poll
		// observation count, so both stay at their zero values; the real
		// attempts->poll_count derivation is covered by the store sqlite test.
		if snap.Execution.PollCount != 0 || snap.Execution.ProviderStatus != "" {
			t.Fatalf("unexpected provider projection: %+v", snap.Execution)
		}
		other := principal()
		other.UserID = "user-2"
		if _, err := svc.Snapshot(ctx, other, handle.TaskID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("cross-owner snapshot err=%v", err)
		}
		delete(f.billing.orders, handle.OrderID)
		if _, err := svc.Snapshot(ctx, principal(), handle.TaskID); !errors.Is(err, api.ErrBillingUnavailable) {
			t.Fatalf("missing billing evidence err=%v", err)
		}
	})

	t.Run("cancel_task_keeps_owner_state_and_replay_semantics", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		userPrincipal := func(userID string) api.Principal {
			return api.Principal{UserID: userID, OwnerKind: "user", Actor: "user", Capabilities: []identity.Capability{"write"}}
		}
		seq := 0
		submit := func(userID string) api.Handle {
			t.Helper()
			seq++
			f.now = f.now.Add(time.Second)
			sub := submission()
			sub.IdempotencyKey = fmt.Sprintf("cancel-key-%d", seq)
			f.preparer.hasPrepared = true
			f.preparer.prepared = defaultPrepared()
			handle, err := svc.SubmitForPrincipal(ctx, userPrincipal(userID), sub)
			if err != nil {
				t.Fatalf("submit %d: %v", seq, err)
			}
			return handle
		}
		hQueued := submit("user-1")
		hFailed := submit("user-1")
		hSucceeded := submit("user-1")
		hRunning := submit("user-1")
		hOther := submit("user-2")
		f.store.setStatus(hFailed.TaskID, "failed", "failed")
		f.store.setStatus(hSucceeded.TaskID, "succeeded", "completed")
		f.store.setStatus(hRunning.TaskID, "running", "claimed")

		// The owner cancels a queued task: terminal canceled at once, the
		// capability authorizes with the identity write permission and the
		// trimmed reason is recorded.
		f.log.reset()
		handle, err := svc.CancelTask(ctx, principal(), hQueued.TaskID, "  owner changed mind  ")
		if err != nil {
			t.Fatal(err)
		}
		if handle.TaskID != hQueued.TaskID || handle.OrderID != hQueued.OrderID || handle.Status != "canceled" ||
			handle.Replayed || !handle.CancelRequested {
			t.Fatalf("cancel handle = %+v", handle)
		}
		wantEvents(t, f.log, "authorize_cancel")
		if f.auth.lastCancelTarget != (api.Target{Kind: "workbench", ID: "user-1"}) ||
			f.auth.lastCancelConsumer != "workbench" || f.auth.lastCancelCapability != "write" {
			t.Fatalf("cancel authorization = target %+v consumer %q capability %q",
				f.auth.lastCancelTarget, f.auth.lastCancelConsumer, f.auth.lastCancelCapability)
		}
		snap, err := svc.Snapshot(ctx, principal(), hQueued.TaskID)
		if err != nil || snap.Execution.Status != "canceled" || !snap.Execution.CancelRequested ||
			snap.Execution.CancelReason != "owner changed mind" || snap.CompletedAt.IsZero() {
			t.Fatalf("canceled snapshot = %+v err=%v", snap.Execution, err)
		}

		// Repeating the cancel is an authorized idempotent replay with no write.
		epochBefore := f.store.epochs[hQueued.TaskID]
		f.log.reset()
		again, err := svc.CancelTask(ctx, principal(), hQueued.TaskID, "again")
		if err != nil || !again.Replayed || again.Status != "canceled" || !again.CancelRequested {
			t.Fatalf("replay handle = %+v err=%v", again, err)
		}
		wantEvents(t, f.log, "authorize_cancel")
		if f.store.epochs[hQueued.TaskID] != epochBefore {
			t.Fatal("idempotent cancel replay advanced the task epoch")
		}

		// A failed or succeeded task is a state conflict and stays untouched.
		for name, h := range map[string]api.Handle{"failed": hFailed, "succeeded": hSucceeded} {
			if _, err := svc.CancelTask(ctx, principal(), h.TaskID, ""); !errors.Is(err, api.ErrConflict) {
				t.Fatalf("%s cancel err=%v, want ErrConflict", name, err)
			}
			snap, err := svc.Snapshot(ctx, principal(), h.TaskID)
			if err != nil || snap.Execution.Status != name {
				t.Fatalf("%s task changed after refused cancel: %+v err=%v", name, snap.Execution, err)
			}
		}

		// Foreign, missing and blank inputs never reach authorization or writes.
		authCalls := f.auth.cancelCalls
		if _, err := svc.CancelTask(ctx, userPrincipal("user-2"), hQueued.TaskID, ""); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign cancel err=%v", err)
		}
		if _, err := svc.CancelTask(ctx, principal(), hOther.TaskID, ""); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("reverse foreign cancel err=%v", err)
		}
		if _, err := svc.CancelTask(ctx, principal(), "missing", ""); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("missing cancel err=%v", err)
		}
		if _, err := svc.CancelTask(ctx, api.Principal{}, hRunning.TaskID, ""); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("blank principal cancel err=%v", err)
		}
		if _, err := svc.CancelTask(ctx, principal(), "  ", ""); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("blank task cancel err=%v", err)
		}
		if f.auth.cancelCalls != authCalls {
			t.Fatal("foreign/missing/invalid cancel consulted the target authorizer")
		}

		// A denied target authorization refuses the cancel and writes nothing.
		f.auth.deny = true
		if _, err := svc.CancelTask(ctx, principal(), hRunning.TaskID, "stop"); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("denied cancel err=%v", err)
		}
		f.auth.deny = false
		snap, err = svc.Snapshot(ctx, principal(), hRunning.TaskID)
		if err != nil || snap.Execution.Status != "running" || snap.Execution.CancelRequested {
			t.Fatalf("denied cancel mutated task: %+v err=%v", snap.Execution, err)
		}

		// A running task without a live lease is terminally canceled in place.
		handle, err = svc.CancelTask(ctx, principal(), hRunning.TaskID, "stop")
		if err != nil || handle.Status != "canceled" || !handle.CancelRequested {
			t.Fatalf("running expired-lease cancel = %+v err=%v", handle, err)
		}
		snap, err = svc.Snapshot(ctx, principal(), hRunning.TaskID)
		if err != nil || snap.Execution.Status != "canceled" {
			t.Fatalf("running cancel snapshot = %+v err=%v", snap.Execution, err)
		}
	})

	t.Run("list_tasks_is_owner_scoped_filtered_and_paged", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		userPrincipal := func(userID string) api.Principal {
			return api.Principal{UserID: userID, OwnerKind: "user", Actor: "user", Capabilities: []identity.Capability{"write"}}
		}
		seq := 0
		submit := func(userID string, mutate func(*api.Submission), prepare func(*api.Prepared)) api.Handle {
			t.Helper()
			seq++
			f.now = f.now.Add(time.Second)
			sub := submission()
			sub.IdempotencyKey = fmt.Sprintf("list-key-%d", seq)
			sub.Target = api.Target{Kind: "canvas", ID: "canvas-1"}
			sub.ConsumerKind = "canvas"
			if mutate != nil {
				mutate(&sub)
			}
			p := defaultPrepared()
			p.LogicalModelID = "model-1"
			p.Model = "mock-image"
			if prepare != nil {
				prepare(&p)
			}
			f.preparer.hasPrepared = true
			f.preparer.prepared = p
			handle, err := svc.SubmitForPrincipal(ctx, userPrincipal(userID), sub)
			if err != nil {
				t.Fatalf("submit %d for %s: %v", seq, userID, err)
			}
			return handle
		}
		video := func(p *api.Prepared) {
			p.TaskType = "canvas_video"
			p.Capability = "video"
			p.Operation = "image_to_video"
			p.LogicalModelID = "model-2"
			p.Model = "mock-video"
			p.Reserve.Capability = "video"
		}
		text := func(p *api.Prepared) {
			p.TaskType = "canvas_text"
			p.Capability = "text"
			p.Operation = "generate"
			p.LogicalModelID = "model-3"
			p.Model = "mock-text"
			p.Reserve.Capability = "text"
		}
		canvas2 := func(s *api.Submission) { s.Target = api.Target{Kind: "canvas", ID: "canvas-2"} }
		workbench := func(s *api.Submission) {
			s.Target = api.Target{Kind: "workbench", ID: "user-1"}
			s.ConsumerKind = "workbench"
		}

		hQueued := submit("user-1", nil, nil)
		hFailed := submit("user-1", nil, nil)
		hSucceeded := submit("user-1", canvas2, video)
		hOther := submit("user-2", nil, nil)
		hCanceled := submit("user-1", workbench, text)
		f.store.setStatus(hFailed.TaskID, "failed", "failed")
		f.store.setStatus(hSucceeded.TaskID, "succeeded", "completed")
		f.store.setStatus(hCanceled.TaskID, "canceled", "canceled")
		f.store.setStatus(hOther.TaskID, "failed", "failed")

		// Defaults: page 1, page_size 20, newest first, owner-only.
		page, err := svc.ListTasks(ctx, principal(), api.TaskListQuery{})
		if err != nil {
			t.Fatal(err)
		}
		wantIDs := []string{hCanceled.TaskID, hSucceeded.TaskID, hFailed.TaskID, hQueued.TaskID}
		if len(page.Items) != len(wantIDs) || page.Total != int64(len(wantIDs)) || page.Page != 1 || page.PageSize != api.DefaultTaskPageSize {
			t.Fatalf("unfiltered page = total %d page %d size %d items %d", page.Total, page.Page, page.PageSize, len(page.Items))
		}
		for i, id := range wantIDs {
			if page.Items[i].ID != id {
				t.Fatalf("item %d = %s, want %s", i, page.Items[i].ID, id)
			}
		}
		if f.store.lastListUser != "user-1" {
			t.Fatalf("store owner = %q, want user-1", f.store.lastListUser)
		}
		row := page.Items[1]
		if row.Type != "canvas_video" || row.Capability != "video" || row.Operation != "image_to_video" ||
			row.ConsumerKind != "canvas" || row.TargetKind != "canvas" || row.TargetID != "canvas-2" ||
			row.LogicalModelID != "model-2" || row.Model != "mock-video" || row.Status != "succeeded" ||
			row.AuthorizedMicrocredits != 1000 || row.Resources == nil || row.CreatedAt.IsZero() || row.UpdatedAt.IsZero() {
			t.Fatalf("summary row = %+v", row)
		}

		// Another owner sees only its own task, never user-1's rows.
		other := userPrincipal("user-2")
		page, err = svc.ListTasks(ctx, other, api.TaskListQuery{CanvasID: "canvas-1"})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 || page.Items[0].ID != hOther.TaskID || page.Total != 1 {
			t.Fatalf("user-2 page = %+v", page)
		}
		// The same target scope with no matching owner row is an empty page.
		page, err = svc.ListTasks(ctx, other, api.TaskListQuery{CanvasID: "canvas-2"})
		if err != nil || page.Items == nil || len(page.Items) != 0 || page.Total != 0 {
			t.Fatalf("cross-owner canvas page = %+v err=%v", page, err)
		}

		// Canvas scope follows the existing Target{Kind:"canvas", ID:canvasID}
		// model and is normalized by the capability before the store sees it.
		f.store.lastListQuery = api.TaskListQuery{}
		page, err = svc.ListTasks(ctx, principal(), api.TaskListQuery{CanvasID: "canvas-1"})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 2 || page.Items[0].ID != hFailed.TaskID || page.Items[1].ID != hQueued.TaskID {
			t.Fatalf("canvas-1 page = %+v", page)
		}
		if got := f.store.lastListQuery; got.CanvasID != "" || got.TargetKind != "canvas" || got.TargetID != "canvas-1" {
			t.Fatalf("normalized store query = %+v", got)
		}
		page, err = svc.ListTasks(ctx, principal(), api.TaskListQuery{TargetKind: "canvas"})
		if err != nil || len(page.Items) != 3 || page.Total != 3 {
			t.Fatalf("target-kind canvas page = %+v err=%v", page, err)
		}
		page, err = svc.ListTasks(ctx, principal(), api.TaskListQuery{CanvasID: "canvas-1", TargetKind: "canvas", TargetID: "canvas-1"})
		if err != nil || len(page.Items) != 2 {
			t.Fatalf("consistent canvas + target page = %+v err=%v", page, err)
		}

		// Exact filters, individually and ANDed.
		for name, query := range map[string]api.TaskListQuery{
			"status":        {Status: "failed"},
			"type":          {Type: "canvas_video"},
			"model":         {Model: "mock-text"},
			"logical_model": {LogicalModelID: "model-2"},
			"consumer":      {ConsumerKind: "workbench"},
			"capability":    {Capability: "video"},
		} {
			page, err := svc.ListTasks(ctx, principal(), query)
			if err != nil || len(page.Items) != 1 || page.Total != 1 {
				t.Fatalf("%s filter page = %+v err=%v", name, page, err)
			}
		}
		page, err = svc.ListTasks(ctx, principal(), api.TaskListQuery{
			Status: "failed", CanvasID: "canvas-1", ConsumerKind: "canvas", Type: "canvas_image",
			Capability: "image", LogicalModelID: "model-1", Model: "mock-image",
		})
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != hFailed.TaskID {
			t.Fatalf("ANDed filters = %+v err=%v", page, err)
		}
		page, err = svc.ListTasks(ctx, principal(), api.TaskListQuery{Type: "canvas_image", Model: "mock-video"})
		if err != nil || page.Items == nil || len(page.Items) != 0 || page.Total != 0 {
			t.Fatalf("contradictory filters = %+v err=%v", page, err)
		}
		page, err = svc.ListTasks(ctx, principal(), api.TaskListQuery{Status: "running"})
		if err != nil || page.Items == nil || len(page.Items) != 0 || page.Total != 0 {
			t.Fatalf("running status = %+v err=%v", page, err)
		}

		// Pagination boundaries: page 1/2, past the end, and max page size.
		page, err = svc.ListTasks(ctx, principal(), api.TaskListQuery{Page: 1, PageSize: 2})
		if err != nil || len(page.Items) != 2 || page.Total != 4 || page.Items[0].ID != hCanceled.TaskID ||
			page.Items[1].ID != hSucceeded.TaskID || page.Page != 1 || page.PageSize != 2 {
			t.Fatalf("page 1 = %+v err=%v", page, err)
		}
		page, err = svc.ListTasks(ctx, principal(), api.TaskListQuery{Page: 2, PageSize: 2})
		if err != nil || len(page.Items) != 2 || page.Items[0].ID != hFailed.TaskID || page.Items[1].ID != hQueued.TaskID {
			t.Fatalf("page 2 = %+v err=%v", page, err)
		}
		page, err = svc.ListTasks(ctx, principal(), api.TaskListQuery{Page: 3, PageSize: 2})
		if err != nil || page.Items == nil || len(page.Items) != 0 || page.Total != 4 || page.Page != 3 {
			t.Fatalf("page past end = %+v err=%v", page, err)
		}
		page, err = svc.ListTasks(ctx, principal(), api.TaskListQuery{Page: 1, PageSize: api.MaxTaskPageSize})
		if err != nil || len(page.Items) != 4 || page.PageSize != api.MaxTaskPageSize {
			t.Fatalf("max page size = %+v err=%v", page, err)
		}

		// Invalid filters and pagination fail closed rather than widening scope.
		for name, query := range map[string]api.TaskListQuery{
			"unknown_status":       {Status: "cancelled"},
			"bogus_status":         {Status: "bogus"},
			"canvas_kind_conflict": {CanvasID: "canvas-1", TargetKind: "workbench"},
			"canvas_id_conflict":   {CanvasID: "canvas-1", TargetID: "canvas-2"},
			"negative_page":        {Page: -1},
			"negative_page_size":   {PageSize: -1},
			"page_size_above_max":  {PageSize: api.MaxTaskPageSize + 1},
			"page_overflow":        {Page: int(1) << 62, PageSize: 100},
		} {
			if _, err := svc.ListTasks(ctx, principal(), query); !errors.Is(err, api.ErrInvalid) {
				t.Fatalf("%s err = %v, want ErrInvalid", name, err)
			}
		}
		if _, err := svc.ListTasks(ctx, api.Principal{}, api.TaskListQuery{}); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("blank principal err=%v", err)
		}
		if _, err := svc.ListTasks(ctx, api.Principal{UserID: "user-1", OwnerKind: "org"}, api.TaskListQuery{}); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("non-user principal err=%v", err)
		}
		calls := f.store.listCalls
		boom := errors.New("list store down")
		f.store.listErr = boom
		if _, err := svc.ListTasks(ctx, principal(), api.TaskListQuery{}); !errors.Is(err, boom) {
			t.Fatalf("store error = %v", err)
		}
		if f.store.listCalls != calls+1 {
			t.Fatalf("store calls = %d, want %d", f.store.listCalls, calls+1)
		}
		f.store.listErr = nil
	})

	t.Run("retry_gate_is_owner_authorized_capped_and_stateless", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		userPrincipal := func(userID string) api.Principal {
			return api.Principal{UserID: userID, OwnerKind: "user", Actor: "user", Capabilities: []identity.Capability{"write"}}
		}
		seq := 0
		submit := func(userID string) api.Handle {
			t.Helper()
			seq++
			f.now = f.now.Add(time.Second)
			sub := submission()
			sub.IdempotencyKey = fmt.Sprintf("retry-key-%d", seq)
			sub.Target = api.Target{Kind: "canvas", ID: "canvas-1"}
			sub.ConsumerKind = "canvas"
			f.preparer.hasPrepared = true
			f.preparer.prepared = defaultPrepared()
			handle, err := svc.SubmitForPrincipal(ctx, userPrincipal(userID), sub)
			if err != nil {
				t.Fatalf("submit %d: %v", seq, err)
			}
			return handle
		}
		hFailed := submit("user-1")
		hCanceled := submit("user-1")
		hQueued := submit("user-1")
		hSucceeded := submit("user-1")
		hOther := submit("user-2")
		f.store.setStatus(hFailed.TaskID, "failed", "failed")
		f.store.setStatus(hCanceled.TaskID, "canceled", "canceled")
		f.store.setStatus(hSucceeded.TaskID, "succeeded", "completed")
		f.store.setStatus(hOther.TaskID, "failed", "failed")

		// A failed task with valid cap, order and target permission is approved.
		f.log.reset()
		reserves, wakes, inserts := f.billing.reserveCalls, f.wake.calls, f.store.inserts
		auth, err := svc.RetryTask(ctx, principal(), hFailed.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if auth.TaskID != hFailed.TaskID || auth.OrderID != hFailed.OrderID || auth.Status != "failed" ||
			auth.MaxChargeMicrocredits != 1000 {
			t.Fatalf("retry authorization = %+v", auth)
		}
		wantEvents(t, f.log, "order", "authorize_cancel", "order")
		if f.auth.lastCancelTarget != (api.Target{Kind: "canvas", ID: "canvas-1"}) ||
			f.auth.lastCancelConsumer != "canvas" || f.auth.lastCancelCapability != "write" {
			t.Fatalf("retry authorization call = target %+v consumer %q capability %q",
				f.auth.lastCancelTarget, f.auth.lastCancelConsumer, f.auth.lastCancelCapability)
		}
		if f.billing.reserveCalls != reserves || f.wake.calls != wakes || f.store.inserts != inserts {
			t.Fatalf("retry gate had side effects: reserve=%d wake=%d inserts=%d",
				f.billing.reserveCalls-reserves, f.wake.calls-wakes, f.store.inserts-inserts)
		}
		if snap, err := svc.Snapshot(ctx, principal(), hFailed.TaskID); err != nil || snap.Execution.Status != "failed" {
			t.Fatalf("task status changed after retry gate: %+v err=%v", snap.Execution, err)
		}
		if f.billing.orders[hFailed.OrderID].Status != "reserved" {
			t.Fatalf("order changed after retry gate: %+v", f.billing.orders[hFailed.OrderID])
		}

		// Canceled work with a valid cap is retryable too.
		auth, err = svc.RetryTask(ctx, principal(), hCanceled.TaskID)
		if err != nil || auth.Status != "canceled" || auth.MaxChargeMicrocredits != 1000 {
			t.Fatalf("canceled retry = %+v err=%v", auth, err)
		}

		// Non-terminal or successful tasks are a state conflict, never approved.
		for name, handle := range map[string]api.Handle{"queued": hQueued, "succeeded": hSucceeded} {
			if _, err := svc.RetryTask(ctx, principal(), handle.TaskID); !errors.Is(err, api.ErrConflict) {
				t.Fatalf("%s retry err = %v, want ErrConflict", name, err)
			}
		}

		// Unknown and foreign tasks are indistinguishable: ErrNotFound, no auth.
		f.log.reset()
		if _, err := svc.RetryTask(ctx, principal(), "missing-task"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("missing retry err=%v", err)
		}
		otherCalls := f.auth.cancelCalls
		if _, err := svc.RetryTask(ctx, principal(), hOther.TaskID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign retry err=%v", err)
		}
		if _, err := svc.RetryTask(ctx, userPrincipal("user-2"), hFailed.TaskID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("reverse foreign retry err=%v", err)
		}
		if f.auth.cancelCalls != otherCalls {
			t.Fatalf("foreign/missing retry consulted the target authorizer: %d calls", f.auth.cancelCalls-otherCalls)
		}

		// Target authorization denial is classified and returns before the cap.
		f.auth.deny = true
		f.log.reset()
		if _, err := svc.RetryTask(ctx, principal(), hFailed.TaskID); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("denied retry err=%v", err)
		}
		wantEvents(t, f.log, "order", "authorize_cancel")
		f.auth.deny = false

		// The existing ceiling classifications are preserved.
		f.store.retryMiss[hFailed.TaskID] = true
		if _, err := svc.RetryTask(ctx, principal(), hFailed.TaskID); !errors.Is(err, api.ErrRetryCapUnavailable) {
			t.Fatalf("missing retry evidence err=%v", err)
		}
		delete(f.store.retryMiss, hFailed.TaskID)
		order := f.billing.orders[hFailed.OrderID]
		order.ChargeLimitMicrocredits = 500
		f.billing.orders[hFailed.OrderID] = order
		if _, err := svc.RetryTask(ctx, principal(), hFailed.TaskID); !errors.Is(err, api.ErrChargeLimitExceeded) {
			t.Fatalf("over cap err=%v", err)
		}
		order.ChargeLimitMicrocredits = 1000
		order.Status = "refunded"
		f.billing.orders[hFailed.OrderID] = order
		if _, err := svc.RetryTask(ctx, principal(), hFailed.TaskID); !errors.Is(err, api.ErrRetryCapUnavailable) {
			t.Fatalf("refunded err=%v", err)
		}
		f.store.retryMedia = true
		if _, err := svc.RetryTask(ctx, principal(), hFailed.TaskID); !errors.Is(err, api.ErrMediaRecoveryRefunded) {
			t.Fatalf("refunded media recovery err=%v", err)
		}
		f.store.retryMedia = false
		order.Status = "reserved"
		f.billing.orders[hFailed.OrderID] = order

		// An unbilled control lease carries no billing order and never retries.
		f.now = f.now.Add(time.Second)
		control := defaultPrepared()
		control.Unbilled = true
		control.ChargeMicrocredits = 0
		control.MultiplierBPS = 0
		control.Reserve = api.ReserveSnapshot{}
		f.preparer.hasPrepared = true
		f.preparer.prepared = control
		controlSub := submission()
		controlSub.IdempotencyKey = "retry-control-key"
		controlHandle, err := svc.SubmitControlLease(ctx, principal(), controlSub)
		if err != nil {
			t.Fatalf("control lease submit: %v", err)
		}
		f.store.setStatus(controlHandle.TaskID, "failed", "failed")
		if _, err := svc.RetryTask(ctx, principal(), controlHandle.TaskID); !errors.Is(err, api.ErrRetryCapUnavailable) {
			t.Fatalf("unbilled retry err=%v", err)
		}

		// Missing billing evidence fails closed instead of approving a retry.
		delete(f.billing.orders, hFailed.OrderID)
		if _, err := svc.RetryTask(ctx, principal(), hFailed.TaskID); !errors.Is(err, api.ErrBillingUnavailable) {
			t.Fatalf("missing billing retry err=%v", err)
		}

		// Input validation happens before any port call.
		calls := f.auth.cancelCalls
		if _, err := svc.RetryTask(ctx, api.Principal{}, hFailed.TaskID); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("blank principal retry err=%v", err)
		}
		if _, err := svc.RetryTask(ctx, principal(), "  "); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("blank task retry err=%v", err)
		}
		if f.auth.cancelCalls != calls {
			t.Fatal("invalid retry input reached the target authorizer")
		}
	})

	t.Run("type_for_capability_is_the_only_naming_rule", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		if svc.TypeForCapability("image") != "canvas_image" || svc.TypeForCapability(" VIDEO ") != "canvas_video" {
			t.Fatal("task type naming drifted")
		}
		if svc.TypeForCapability("custom") != "" {
			t.Fatal("unknown capability received a fabricated task type")
		}
	})
}

// RunOverview executes the admin overview read-axis suite separately from the
// user-face ControlPlane seam. It drives the platform-wide task counts and the
// non-terminal snapshot reads; the two submit methods are used only to build
// the in-memory fixture rows. The public read contract stays api.TaskAdminOverviewReader.
func RunOverview[T overviewSeam](t *testing.T, newModule func(api.Deps) (T, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("overview_counts_and_queue_snapshot", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		userPrincipal := func(userID string) api.Principal {
			return api.Principal{UserID: userID, OwnerKind: "user", Actor: "user", Capabilities: []identity.Capability{"write"}}
		}
		seq := 0
		submit := func(userID, status string) api.Handle {
			t.Helper()
			seq++
			f.now = f.now.Add(time.Second)
			sub := submission()
			sub.IdempotencyKey = fmt.Sprintf("overview-key-%d", seq)
			f.preparer.hasPrepared = true
			f.preparer.prepared = defaultPrepared()
			handle, err := svc.SubmitForPrincipal(ctx, userPrincipal(userID), sub)
			if err != nil {
				t.Fatalf("submit %d: %v", seq, err)
			}
			if status != "" {
				f.store.setStatus(handle.TaskID, status, status)
			}
			return handle
		}
		hQueued := submit("user-1", "")
		hRunning := submit("user-1", "running")
		hFailed := submit("user-1", "failed")
		hSucceeded := submit("user-1", "succeeded")
		hCanceled := submit("user-1", "canceled")

		// A control lease is internal control work and must stay out of the
		// overview counts and the non-terminal snapshot.
		controlPrepared := defaultPrepared()
		controlPrepared.Unbilled = true
		controlPrepared.ChargeMicrocredits = 0
		controlPrepared.MultiplierBPS = 0
		controlPrepared.Reserve = api.ReserveSnapshot{}
		f.preparer.hasPrepared = true
		f.preparer.prepared = controlPrepared
		controlSub := submission()
		controlSub.IdempotencyKey = "overview-control"
		if _, err := svc.SubmitControlLease(ctx, principal(), controlSub); err != nil {
			t.Fatalf("control lease: %v", err)
		}

		counts, err := svc.TaskCounts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if counts.Total != 5 || counts.Queued != 1 || counts.Running != 1 || counts.Succeeded != 1 ||
			counts.Failed != 1 || counts.Canceled != 1 {
			t.Fatalf("counts = %+v", counts)
		}

		// The snapshot holds only the two non-terminal paid tasks, oldest first.
		page, err := svc.QueuedTasks(ctx, api.AdminQueueQuery{})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 2 || len(page.Items) != 2 || page.Page != 1 || page.PageSize != api.DefaultTaskPageSize {
			t.Fatalf("queue snapshot total=%d page=%d size=%d items=%d", page.Total, page.Page, page.PageSize, len(page.Items))
		}
		if page.Items[0].ID != hQueued.TaskID || page.Items[1].ID != hRunning.TaskID {
			t.Fatalf("queue order = %+v", page.Items)
		}

		page, err = svc.QueuedTasks(ctx, api.AdminQueueQuery{Page: 1, PageSize: 1})
		if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != hQueued.TaskID {
			t.Fatalf("queue page size 1 = %+v err=%v", page, err)
		}
		page, err = svc.QueuedTasks(ctx, api.AdminQueueQuery{Page: 2, PageSize: 1})
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != hRunning.TaskID {
			t.Fatalf("queue page 2 = %+v err=%v", page, err)
		}
		if _, err := svc.QueuedTasks(ctx, api.AdminQueueQuery{PageSize: api.MaxTaskPageSize + 1}); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("invalid queue query err=%v", err)
		}
		_ = hFailed
		_ = hSucceeded
		_ = hCanceled
	})
}
