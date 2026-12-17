package workerhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/tasklease"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/agentprotocol"
)

const (
	// controlLeaseReleaseAttempts bounds how many fenced release attempts a
	// pending trace is retried before it is marked abandoned (the Task lease
	// then expires on its own; the run is already terminal).
	controlLeaseReleaseAttempts = 8
	// controlLeaseReleaseRetryBatch bounds the pending-release retries done at
	// the start of one Claim tick.
	controlLeaseReleaseRetryBatch = 16
)

// StoreControlDeps is the trusted control-service dependency statement.
type StoreControlDeps struct {
	Store      *store.S
	Leases     *tasklease.T
	LeaseTTL   time.Duration
	ModelSteps ModelStepRunner
	Tools      ToolRunner
}

// StoreControl is the real Service behind the internal-agent HTTP surface: it
// uses Task's scoped claim/renew/fence through tasklease and the agent store for
// run snapshots/cancel.
type StoreControl struct {
	store      *store.S
	leases     *tasklease.T
	ttl        time.Duration
	modelSteps ModelStepRunner
	tools      ToolRunner
}

// NewStoreControl validates the dependencies (fail closed on nil).
func NewStoreControl(deps StoreControlDeps) (*StoreControl, error) {
	if deps.Store == nil || deps.Leases == nil || deps.LeaseTTL <= 0 {
		return nil, errors.New("agent/workerhttp: Store, Leases and a positive LeaseTTL are required")
	}
	return &StoreControl{store: deps.Store, leases: deps.Leases, ttl: deps.LeaseTTL,
		modelSteps: deps.ModelSteps, tools: deps.Tools}, nil
}

var _ Service = (*StoreControl)(nil)

func controlError(err error) error {
	switch {
	case errors.Is(err, taskapi.ErrLeaseLost), errors.Is(err, taskapi.ErrLeaseInvalid):
		return &FrameError{Code: agentprotocol.CodeLeaseLost, Message: "lease is no longer valid"}
	case errors.Is(err, taskapi.ErrDenied):
		return &FrameError{Code: agentprotocol.CodeForbidden, Message: "subject or target is not authorized"}
	case errors.Is(err, store.ErrNotFound):
		return &FrameError{Code: agentprotocol.CodeRunNotFound, Message: "run not found"}
	}
	return err
}

// Claim claims one agent.run control lease for the authenticated worker and
// maps it to the wire claim object (run id from the task business ref).
func (c *StoreControl) Claim(ctx context.Context, workerID string, slotsFree int) (ClaimResult, error) {
	// Converge control-Task leases whose release failed after their Run became
	// terminal. Best effort: a still-failing release stays pending (with its
	// attempt trace) for the next Claim tick or maintenance sweep and never
	// blocks claiming work.
	_, _ = c.RetryPendingControlLeaseReleases(ctx, controlLeaseReleaseRetryBatch)
	grant, found, err := c.leases.Claim(ctx, tasklease.CapabilityRun, workerID, c.ttl)
	if err != nil {
		return ClaimResult{}, controlError(err)
	}
	if !found {
		return ClaimResult{Claim: nil, RetryAfterMS: 1000}, nil
	}
	run, err := c.store.GetRun(ctx, grant.UserID, grant.RunID)
	if err != nil {
		return ClaimResult{}, &FrameError{Code: agentprotocol.CodeRunNotFound, Message: "claimed control lease has no run"}
	}
	if runTerminal(run.Status) {
		// A queued control task whose run was canceled/terminated before any
		// worker claimed it must release the Task lease instead of spinning.
		// The release outcome is durably traced: a failed Finish is recorded as
		// pending and retried by a later Claim tick instead of being ignored.
		if err := c.releaseControlLease(ctx, grant.UserID, run.ID, grant, run.Status, "run already terminal"); err != nil {
			return ClaimResult{}, controlError(err)
		}
		return ClaimResult{}, terminalLeaseError()
	}
	// Binding the Task id to the Run in the agent store closes the race
	// between a lost submit response and the first worker claim: whichever
	// side observes the association first records it atomically.
	if err := c.store.BindRunControlTask(ctx, grant.UserID, grant.RunID, grant.LeaseID); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return ClaimResult{}, &FrameError{Code: agentprotocol.CodeLeaseLost, Message: "run is bound to another control lease"}
		}
		return ClaimResult{}, controlError(err)
	}
	if _, err := c.store.MarkRunRunning(ctx, grant.UserID, grant.RunID); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return ClaimResult{}, terminalLeaseError()
		}
		return ClaimResult{}, controlError(err)
	}
	return ClaimResult{Claim: &Claim{
		RunID: grant.RunID, LeaseID: grant.LeaseID, Fence: grant.Fence, LeaseExpiresAt: grant.ExpiresAt.UTC(),
	}, RetryAfterMS: 0}, nil
}

func grantOf(workerID string, lease Lease) agentapi.LeaseGrant {
	return agentapi.LeaseGrant{RunID: lease.RunID, LeaseID: lease.LeaseID, Fence: lease.Fence, WorkerID: workerID}
}

func runTerminal(status string) bool {
	return status == "succeeded" || status == "failed" || status == "canceled"
}

func terminalLeaseError() error {
	return &FrameError{Code: agentprotocol.CodeLeaseLost, Message: "run is terminal; lease is no longer writable"}
}

// authorizeLease is the single write guard: the Task adapter re-fences the
// presented worker/lease/epoch, then the agent store confirms that the owner
// and run are the ones this exact Task lease was durably bound to. A forged
// worker id, another owner's run, another run of the same owner, a missing
// association and a superseded epoch all fail closed.
func (c *StoreControl) authorizeLease(ctx context.Context, workerID string, lease Lease) (agentapi.LeaseGrant, store.Run, error) {
	if strings.TrimSpace(workerID) == "" || strings.TrimSpace(lease.RunID) == "" ||
		strings.TrimSpace(lease.LeaseID) == "" || lease.Fence <= 0 {
		return agentapi.LeaseGrant{}, store.Run{}, &FrameError{Code: agentprotocol.CodeLeaseLost, Message: "a current worker lease is required"}
	}
	fenced, err := c.leases.Fence(ctx, grantOf(workerID, lease))
	if err != nil {
		return agentapi.LeaseGrant{}, store.Run{}, controlError(err)
	}
	if fenced.RunID != lease.RunID || fenced.LeaseID != lease.LeaseID ||
		fenced.Fence != lease.Fence || fenced.WorkerID != workerID {
		return agentapi.LeaseGrant{}, store.Run{}, &FrameError{Code: agentprotocol.CodeForbidden, Message: "lease binding mismatch"}
	}
	if strings.TrimSpace(fenced.UserID) == "" {
		return agentapi.LeaseGrant{}, store.Run{}, &FrameError{Code: agentprotocol.CodeForbidden, Message: "lease has no owner"}
	}
	run, err := c.store.GetRun(ctx, fenced.UserID, lease.RunID)
	if err != nil {
		return agentapi.LeaseGrant{}, store.Run{}, controlError(err)
	}
	if run.UserID != fenced.UserID {
		return agentapi.LeaseGrant{}, store.Run{}, &FrameError{Code: agentprotocol.CodeForbidden, Message: "run owner does not match the lease"}
	}
	bound, err := c.store.GetRunControlTask(ctx, fenced.UserID, lease.RunID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return agentapi.LeaseGrant{}, store.Run{}, &FrameError{Code: agentprotocol.CodeForbidden, Message: "lease is not bound to this run"}
		}
		return agentapi.LeaseGrant{}, store.Run{}, controlError(err)
	}
	if bound != fenced.LeaseID {
		return agentapi.LeaseGrant{}, store.Run{}, &FrameError{Code: agentprotocol.CodeForbidden, Message: "lease is not bound to this run"}
	}
	return fenced, run, nil
}

// Renew extends the fenced lease and reports cancel_requested from Task.
func (c *StoreControl) Renew(ctx context.Context, workerID string, lease Lease) (RenewResult, error) {
	fenced, run, err := c.authorizeLease(ctx, workerID, lease)
	if err != nil {
		return RenewResult{}, err
	}
	if runTerminal(run.Status) {
		return RenewResult{}, terminalLeaseError()
	}
	renewed, err := c.leases.Renew(ctx, fenced, c.ttl)
	if err != nil {
		return RenewResult{}, controlError(err)
	}
	return RenewResult{LeaseExpiresAt: renewed.ExpiresAt.UTC(), CancelRequested: renewed.CancelRequested}, nil
}

// Snapshot returns the frozen snapshot for the presented lease after the Task
// fence/authorization gate confirms it still belongs to this worker. For a Run
// that has already made durably confirmed progress (a same-Run takeover after
// the previous worker lost its lease or crashed), the view is re-projected
// from the stored frozen initial snapshot plus this Run's current confirmed
// events, tool batches, receipts and checkpoint: already-injected input stays
// marked injected and completed tool calls carry their results so they are
// never replayed. Everything frozen (definition, model, tool catalog, budget,
// scope, owner) is preserved from the stored snapshot.
func (c *StoreControl) Snapshot(ctx context.Context, workerID string, lease Lease) (SnapshotResult, error) {
	fenced, run, err := c.authorizeLease(ctx, workerID, lease)
	if err != nil {
		return SnapshotResult{}, err
	}
	if runTerminal(run.Status) {
		return SnapshotResult{}, terminalLeaseError()
	}
	raw, err := c.store.GetRunSnapshot(ctx, fenced.UserID, lease.RunID)
	if err != nil {
		return SnapshotResult{}, controlError(err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &obj); err != nil || obj == nil {
		return SnapshotResult{}, &FrameError{Code: agentprotocol.CodeInternal, Message: "stored snapshot is not a json object"}
	}
	view, err := buildTakeoverSnapshot(ctx, c.store, run, []byte(raw))
	if err != nil {
		if errors.Is(err, agentapi.ErrRecoveryUnavailable) {
			return SnapshotResult{}, &FrameError{Code: agentprotocol.CodeInternal, Message: err.Error()}
		}
		return SnapshotResult{}, controlError(err)
	}
	return SnapshotResult{Snapshot: json.RawMessage(view)}, nil
}

// Cancel reports the worker's stop intent. The lease must still fence; the run
// store performs the single conditional terminal transition (canceled or the
// already-existing terminal state mapped to "terminal").
func (c *StoreControl) Cancel(ctx context.Context, workerID string, lease Lease, reason string) (CancelResult, error) {
	fenced, _, err := c.authorizeLease(ctx, workerID, lease)
	if err != nil {
		return CancelResult{}, err
	}
	if strings.TrimSpace(reason) == "" {
		reason = "canceled"
	}
	status, err := c.store.CancelRun(ctx, fenced.UserID, lease.RunID, reason)
	if err != nil {
		// On a database with row-level concurrency a terminal write may land
		// between CancelRun's read and its conditional UPDATE. Re-read once: if
		// the run is now terminal, answer that single terminal state instead of
		// surfacing a raw CAS conflict. A canceled winner's release is handled
		// idempotently below.
		if errors.Is(err, store.ErrConflict) {
			current, readErr := c.store.GetRun(ctx, fenced.UserID, lease.RunID)
			if readErr != nil || !runTerminal(current.Status) {
				return CancelResult{}, controlError(err)
			}
			status = current.Status
		} else {
			return CancelResult{}, controlError(err)
		}
	}
	if status == "canceled" {
		if err := c.releaseControlLease(ctx, fenced.UserID, lease.RunID, fenced, "canceled", reason); err != nil {
			return CancelResult{}, controlError(err)
		}
		return CancelResult{Status: "canceled"}, nil
	}
	if status != "succeeded" && status != "failed" && status != "canceled" {
		return CancelResult{}, fmt.Errorf("agent/workerhttp: unexpected cancel status %q", status)
	}
	return CancelResult{Status: "terminal"}, nil
}

// GuardWrite is the common pre-write gate for the remaining internal-agent
// write frames (model-step, tool-batch, tool-advance, compaction, events,
// terminal). Those capabilities are wired by later steps; until a capability
// has a real implementation the HTTP surface must never answer success. This
// gate still validates the authenticated worker, owner, Run binding, current
// Task lease and non-terminal state for every one of them.
func (c *StoreControl) GuardWrite(ctx context.Context, workerID string, lease Lease) error {
	_, run, err := c.authorizeLease(ctx, workerID, lease)
	if err != nil {
		return err
	}
	if runTerminal(run.Status) {
		return terminalLeaseError()
	}
	return nil
}

// controlReleaseErrorCode classifies one failed Finish attempt for the durable
// release trace; it never records an unstructured transport error.
func controlReleaseErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case tasklease.IsAlreadyReleased(err):
		return "already_released"
	case errors.Is(err, taskapi.ErrDenied):
		return "denied"
	case errors.Is(err, taskapi.ErrNotFound):
		return "not_found"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return "finish_failed"
}

// releaseControlLease performs one fenced control-Task release attempt and
// durably records its outcome in the Run's event log. Finish errors that mean
// the lease is already gone or superseded are converged; any other failure is
// traced as pending (with the classified cause and attempt number) and
// returned so a later Claim tick retries it. The caller owns the Run's single
// terminal state and must not write a second one.
func (c *StoreControl) releaseControlLease(ctx context.Context, owner, runID string, grant agentapi.LeaseGrant, status, reason string) error {
	finishErr := c.leases.Finish(ctx, grant, status, reason)
	state := "released"
	lastCode := controlReleaseErrorCode(finishErr)
	if finishErr != nil && !tasklease.IsAlreadyReleased(finishErr) {
		state = "pending"
	}
	rec := store.ControlLeaseRelease{
		RunID: runID, UserID: owner, TaskID: grant.LeaseID, WorkerID: grant.WorkerID,
		Fence: grant.Fence, Status: status, Reason: reason, State: state, LastCode: lastCode,
	}
	recErr := c.recordControlLeaseRelease(ctx, rec)
	if recErr != nil {
		if finishErr != nil {
			return fmt.Errorf("agent/workerhttp: release control lease for run %s: %v (trace: %v)", runID, finishErr, recErr)
		}
		return fmt.Errorf("agent/workerhttp: record control lease release for run %s: %v", runID, recErr)
	}
	if state == "pending" {
		return fmt.Errorf("agent/workerhttp: control lease release pending for run %s: %w", runID, finishErr)
	}
	return nil
}

// recordControlLeaseRelease appends one release trace with the Run event CAS.
// A concurrent release trace (for the same or a superseded attempt) may have
// advanced latest_seq between read and write; retry once on the new head. The
// Task's own epoch fence makes the release itself safe.
func (c *StoreControl) recordControlLeaseRelease(ctx context.Context, rec store.ControlLeaseRelease) error {
	err := c.store.RecordControlLeaseRelease(ctx, rec)
	if err != nil && errors.Is(err, store.ErrConflict) {
		err = c.store.RecordControlLeaseRelease(ctx, rec)
	}
	return err
}

// RetryPendingControlLeaseReleases converges terminal Runs whose control-Task
// release was recorded as pending. It is bounded, idempotent and restart-safe:
// candidates come from the durable release trace, a still-failing Finish stays
// pending (or is abandoned after the bounded attempt budget), and a row whose
// trace write fails stays at its previous pending state for a later pass. The
// Task's own epoch fence makes every Finish retry safe. Control Tasks are
// unbilled, so this sweep never settles or refunds money and repeated
// convergence never writes a second terminal release.
//
// converged counts rows this call moved to "released" or "abandoned". A Finish
// failure recorded as still pending is not itself an error; a list or
// trace-write failure is returned (after attempting the remaining rows) so the
// caller can back off while all durable rows stay available to the next scan.
func (c *StoreControl) RetryPendingControlLeaseReleases(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = controlLeaseReleaseRetryBatch
	}
	if limit > 100 {
		limit = 100
	}
	pending, err := c.store.ListPendingControlLeaseReleases(ctx, limit)
	if err != nil {
		return 0, err
	}
	converged := 0
	var firstErr error
	for _, p := range pending {
		grant := agentapi.LeaseGrant{RunID: p.RunID, LeaseID: p.TaskID, Fence: p.Fence, WorkerID: p.WorkerID, UserID: p.UserID}
		finishErr := c.leases.Finish(ctx, grant, p.Status, p.Reason)
		state := "released"
		lastCode := controlReleaseErrorCode(finishErr)
		if finishErr != nil && !tasklease.IsAlreadyReleased(finishErr) {
			if p.Attempt+1 >= controlLeaseReleaseAttempts {
				state = "abandoned"
			} else {
				state = "pending"
			}
		}
		rec := store.ControlLeaseRelease{
			RunID: p.RunID, UserID: p.UserID, TaskID: p.TaskID, WorkerID: p.WorkerID, Fence: p.Fence,
			Status: p.Status, Reason: p.Reason, State: state, LastCode: lastCode,
		}
		if recErr := c.recordControlLeaseRelease(ctx, rec); recErr != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("agent/workerhttp: record control lease release for run %s: %w", p.RunID, recErr)
			}
			continue
		}
		if state != "pending" {
			converged++
		}
	}
	return converged, firstErr
}
