package assembly

import (
	"errors"
	"net/http"
	"strings"

	"bashart/backend/capability/agentgateway"
	agentgatewayhttp "bashart/backend/capability/agentgateway/surface/http"
	taskapi "bashart/backend/capability/task/api"
)

// control/submit, control/claim, control/renew and control/release live here.
// Every Task mutation is fenced by Task itself; this file only validates the
// wire shape, re-checks Identity, maps errors to the B02 envelope and never
// touches Billing or old Agent tables.

type agentWorkerControlSubmitRequest struct {
	OwnerUserID    string               `json:"owner_user_id"`
	RunID          string               `json:"run_id"`
	Scope          *agentWorkerScopeRef `json:"scope"`
	IdempotencyKey string               `json:"idempotency_key"`
}

type agentWorkerControlSubmitResponse struct {
	TaskID      string              `json:"task_id"`
	RunID       string              `json:"run_id"`
	OwnerUserID string              `json:"owner_user_id"`
	Scope       agentWorkerScopeRef `json:"scope"`
}

type agentWorkerControlClaimRequest struct {
	WorkerID  string `json:"worker_id"`
	SlotsFree int    `json:"slots_free"`
}

type agentWorkerControlClaimResponse struct {
	Claim        *agentWorkerClaim `json:"claim"`
	RetryAfterMS int               `json:"retry_after_ms"`
}

type agentWorkerControlRenewRequest struct {
	WorkerID string              `json:"worker_id"`
	RunID    string              `json:"run_id"`
	Scope    agentWorkerScopeRef `json:"scope"`
	LeaseID  string              `json:"lease_id"`
	Fence    int64               `json:"fence"`
}

type agentWorkerControlReleaseRequest struct {
	WorkerID string              `json:"worker_id"`
	RunID    string              `json:"run_id"`
	Scope    agentWorkerScopeRef `json:"scope"`
	LeaseID  string              `json:"lease_id"`
	Fence    int64               `json:"fence"`
	Status   string              `json:"status"`
	Reason   string              `json:"reason"`
}

type agentWorkerControlReleaseResponse struct {
	Converged bool `json:"converged"`
	Already   bool `json:"already"`
}

func validateAgentWorkerControlSubmit(body *agentWorkerControlSubmitRequest) error {
	if err := requireAgentWorkerExecutionField("owner_user_id", body.OwnerUserID); err != nil {
		return err
	}
	if err := requireAgentWorkerExecutionField("run_id", body.RunID); err != nil {
		return err
	}
	if body.Scope == nil || !agentWorkerScopeUsable(*body.Scope) {
		return agentWorkerExecutionInvalidError("scope.type and scope.id must name an enabled scope")
	}
	if body.IdempotencyKey != "agent.run:"+body.RunID {
		return agentWorkerExecutionInvalidError("idempotency_key must equal agent.run:<run_id>")
	}
	return nil
}

// validateAgentWorkerControlClaim accepts zero free slots: zero is an admission
// decision, not an invalid request. A worker that reports no free slot is told
// to retry instead of consuming a Task lease (see handleControlClaim).
func validateAgentWorkerControlClaim(body *agentWorkerControlClaimRequest) error {
	if err := requireAgentWorkerExecutionField("worker_id", body.WorkerID); err != nil {
		return err
	}
	if body.SlotsFree < 0 {
		return agentWorkerExecutionInvalidError("slots_free must be non-negative")
	}
	return nil
}

func validateAgentWorkerControlRenew(body *agentWorkerControlRenewRequest) error {
	if err := requireAgentWorkerExecutionField("worker_id", body.WorkerID); err != nil {
		return err
	}
	if err := requireAgentWorkerExecutionField("run_id", body.RunID); err != nil {
		return err
	}
	if err := requireAgentWorkerExecutionField("lease_id", body.LeaseID); err != nil {
		return err
	}
	if !agentWorkerScopeUsable(body.Scope) {
		return agentWorkerExecutionInvalidError("scope.type and scope.id must name an enabled scope")
	}
	if body.Fence <= 0 {
		return agentWorkerExecutionInvalidError("fence must be a positive integer")
	}
	return nil
}

func validateAgentWorkerControlRelease(body *agentWorkerControlReleaseRequest) error {
	if err := requireAgentWorkerExecutionField("worker_id", body.WorkerID); err != nil {
		return err
	}
	if err := requireAgentWorkerExecutionField("run_id", body.RunID); err != nil {
		return err
	}
	if err := requireAgentWorkerExecutionField("lease_id", body.LeaseID); err != nil {
		return err
	}
	if !agentWorkerScopeUsable(body.Scope) {
		return agentWorkerExecutionInvalidError("scope.type and scope.id must name an enabled scope")
	}
	if body.Fence <= 0 {
		return agentWorkerExecutionInvalidError("fence must be a positive integer")
	}
	switch body.Status {
	case "succeeded", "failed", "canceled":
		return nil
	default:
		return agentWorkerExecutionInvalidError("status must be succeeded, failed or canceled")
	}
}

// agentWorkerExecutionSubmitError maps Task.SubmitControlLease outcomes. The
// submission is idempotent on (owner, key), so only classified local failures
// are non-retryable; any other failure stays retryable.
func agentWorkerExecutionSubmitError(err error) error {
	switch {
	case errors.Is(err, taskapi.ErrFingerprintMismatch), errors.Is(err, taskapi.ErrConflict):
		return agentgatewayhttp.NewPlatformError(http.StatusConflict, "idempotency_conflict", "idempotency_key was already used with a different control lease request", false)
	case errors.Is(err, taskapi.ErrDenied):
		return agentWorkerExecutionForbiddenError("control lease is not authorized for this owner or target")
	case errors.Is(err, taskapi.ErrInvalid), errors.Is(err, taskapi.ErrChargeLimitExceeded):
		return agentWorkerExecutionInvalidError("control lease request is invalid")
	default:
		return agentWorkerExecutionUnavailableError("control lease submission is unavailable")
	}
}

func agentWorkerExecutionClaimError(err error) error {
	switch {
	case errors.Is(err, taskapi.ErrDenied):
		return agentWorkerExecutionForbiddenError("control claim is not authorized")
	case errors.Is(err, taskapi.ErrInvalid):
		return agentWorkerExecutionInvalidError("control claim is invalid")
	default:
		return agentWorkerExecutionUnavailableError("control claim is unavailable")
	}
}

// agentWorkerExecutionReleaseConverged reports whether a release attempt found
// the presented lease already gone: terminal, superseded, expired or never
// claimable by this worker. No state is written in that case.
func agentWorkerExecutionReleaseConverged(err error) bool {
	return errors.Is(err, taskapi.ErrLeaseLost) || errors.Is(err, taskapi.ErrLeaseInvalid) ||
		errors.Is(err, taskapi.ErrConflict) || errors.Is(err, taskapi.ErrNotFound)
}

func agentWorkerExecutionReleaseError(err error) error {
	switch {
	case errors.Is(err, taskapi.ErrDenied):
		return agentWorkerExecutionForbiddenError("control lease release is not authorized")
	case errors.Is(err, taskapi.ErrInvalid):
		return agentWorkerExecutionInvalidError("control lease release is invalid")
	default:
		return agentWorkerExecutionUnavailableError("control lease release is unavailable")
	}
}

// handleControlSubmit submits the unbilled agent.run control Task through
// Task.SubmitControlLease. The idempotency key is fixed to agent.run:<runID>,
// so a replay of the same run returns the same task id and a different
// request under one key is rejected by Task as idempotency_conflict.
func (h *AgentWorkerExecutionHandler) handleControlSubmit(w http.ResponseWriter, r *http.Request) {
	claims, err := h.authenticate(r, false)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	var body agentWorkerControlSubmitRequest
	if err := decodeAgentWorkerRequest(r, &body, agentWorkerExecutionMaxControlBody); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if err := validateAgentWorkerControlSubmit(&body); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if err := agentgateway.RequireDelegatedOwner(claims, body.OwnerUserID); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	ctx := r.Context()
	principal, err := h.requireActiveOwner(ctx, body.OwnerUserID)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if err := h.authorizeOwnerTarget(ctx, principal, body.OwnerUserID); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	handle, err := h.tasks.SubmitControlLease(ctx, taskPrincipalFromIdentity(principal), taskapi.Submission{
		Target:         taskapi.Target{Kind: agentWorkerExecutionControlTargetKind, ID: body.OwnerUserID},
		ConsumerKind:   agentWorkerExecutionTaskConsumerKind,
		BusinessRef:    body.RunID,
		IdempotencyKey: body.IdempotencyKey,
		OperationID:    agentWorkerExecutionRunOperationID,
		Intent: taskapi.Intent{
			Capability: agentWorkerExecutionRunCapability,
			Operation:  agentWorkerExecutionRunOperationID,
			Options:    map[string]any{"scope": map[string]any{"type": body.Scope.Type, "id": body.Scope.ID}},
		},
	})
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionSubmitError(err))
		return
	}
	if !agentWorkerExecutionValidID(handle.TaskID) {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusInternalServerError, "internal", "control lease submission returned no task id", false))
		return
	}
	agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerControlSubmitResponse{
		TaskID: handle.TaskID, RunID: body.RunID, OwnerUserID: body.OwnerUserID, Scope: *body.Scope,
	})
}

// handleControlClaim claims at most one agent.run control Task in the trusted
// "agent"/"agent.run"/"agent_run" scope. Service token is sufficient because a
// scheduler tick is not scoped to one user and carries no owner; a delegation,
// when supplied, is still verified and must name the claimed task's owner.
//
// slots_free is a claim admission gate, not a Task parameter: Task.ClaimScoped
// takes no slot argument and has no notion of worker capacity. A worker that
// reports zero free slots must not consume (claim) a Task, so the handler
// answers exactly like Task's no-task path (claim:null + retry_after_ms)
// without calling ClaimScoped. Any positive count admits the claim; the worker
// remains the owner of its own concurrency limit.
//
// If validation or owner/target authorization fails after Task has claimed the
// row, no lease is returned and no renewal or release is attempted: the Task
// lease is left to expire by its TTL, matching the old tasklease adapter's
// fail-closed behaviour. The worker never receives a lease it is not
// authorized to hold.
func (h *AgentWorkerExecutionHandler) handleControlClaim(w http.ResponseWriter, r *http.Request) {
	claims, err := h.authenticate(r, true)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	var body agentWorkerControlClaimRequest
	if err := decodeAgentWorkerRequest(r, &body, agentWorkerExecutionMaxControlBody); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if err := validateAgentWorkerControlClaim(&body); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if body.SlotsFree == 0 {
		// No free slot: do not touch Task. The worker retries after
		// retry_after_ms, the same shape as a claim that found no task.
		agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerControlClaimResponse{
			Claim: nil, RetryAfterMS: agentWorkerExecutionClaimRetryAfterMS,
		})
		return
	}
	ctx := r.Context()
	claim, err := h.tasks.ClaimScoped(ctx, agentWorkerExecutionTaskConsumerKind,
		agentWorkerExecutionRunCapability, agentWorkerExecutionRunTaskType, body.WorkerID, h.leaseTTL)
	if err != nil {
		if errors.Is(err, taskapi.ErrNoTask) {
			agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerControlClaimResponse{
				Claim: nil, RetryAfterMS: agentWorkerExecutionClaimRetryAfterMS,
			})
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionClaimError(err))
		return
	}
	wire, err := agentWorkerClaimFromClaim(claim, body.WorkerID)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if claims.Sub != "" && claims.Sub != claim.Task.UserID {
		// Do not hand out a lease for a task outside the delegated subject.
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionForbiddenError("owner does not match the delegated subject"))
		return
	}
	principal, err := h.requireActiveOwner(ctx, claim.Task.UserID)
	if err != nil {
		// The claimed Task lease is left to expire; no lease is returned.
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if err := h.authorizeOwnerTarget(ctx, principal, claim.Task.UserID); err != nil {
		// The claimed Task lease is left to expire; no lease is returned.
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerControlClaimResponse{Claim: wire, RetryAfterMS: 0})
}

// handleControlRenew extends one live agent.run control lease for the same
// worker/epoch. A delegation, when supplied, must name the lease owner; a
// service token alone is sufficient so a restarted worker holding a valid
// lease can renew safely. The response is the same claim object as
// control/claim's "claim" field with the new expiry and cancel_requested.
func (h *AgentWorkerExecutionHandler) handleControlRenew(w http.ResponseWriter, r *http.Request) {
	claims, err := h.authenticate(r, true)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	var body agentWorkerControlRenewRequest
	if err := decodeAgentWorkerRequest(r, &body, agentWorkerExecutionMaxControlBody); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if err := validateAgentWorkerControlRenew(&body); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	ctx := r.Context()
	fenced, err := h.tasks.FenceClaimed(ctx, body.LeaseID, body.WorkerID)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseError(err))
		return
	}
	if fenced.TaskID != body.LeaseID || fenced.WorkerID != body.WorkerID || fenced.Epoch != body.Fence {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseLostError("control lease is no longer valid"))
		return
	}
	if claims.Sub != "" && claims.Sub != fenced.UserID {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionForbiddenError("owner does not match the delegated subject"))
		return
	}
	owner := fenced.UserID
	if !agentWorkerExecutionControlLeaseValid(fenced, body.WorkerID, owner) {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionForbiddenError("control lease binding mismatch"))
		return
	}
	principal, err := h.requireActiveOwner(ctx, owner)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if err := h.authorizeOwnerTarget(ctx, principal, owner); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	snapshot, err := h.tasks.Snapshot(ctx, taskPrincipalFromIdentity(principal), body.LeaseID)
	if err != nil {
		if errors.Is(err, taskapi.ErrNotFound) {
			agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseLostError("control lease is no longer bound to this run"))
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionUnavailableError("control lease state is unavailable"))
		return
	}
	if !agentWorkerExecutionControlSnapshotValid(snapshot, owner, body.RunID) || !agentWorkerControlScopeMatchesInput(snapshot.InputJSON, snapshot.BusinessRef, body.Scope) {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionForbiddenError("control lease binding mismatch"))
		return
	}
	if snapshot.Execution.Status != "running" {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseLostError("control lease is no longer valid"))
		return
	}
	renewed, err := h.tasks.RenewClaimed(ctx, taskapi.Lease{TaskID: body.LeaseID, WorkerID: body.WorkerID, Epoch: body.Fence}, h.leaseTTL)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseError(err))
		return
	}
	if renewed.TaskID != body.LeaseID || renewed.WorkerID != body.WorkerID || renewed.Epoch != body.Fence ||
		renewed.UserID != owner || renewed.ConsumerKind != agentWorkerExecutionTaskConsumerKind ||
		renewed.TargetKind != agentWorkerExecutionControlTargetKind || renewed.TargetID != owner ||
		strings.TrimSpace(renewed.BillingOrderID) != "" || renewed.AuthorizedMicrocredits != 0 ||
		renewed.ExpiresAt.IsZero() {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseLostError("control lease is no longer valid"))
		return
	}
	wire, err := agentWorkerClaimFromRenewedLease(renewed, body.WorkerID, owner, body.RunID)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	wire.Scope = body.Scope
	agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, wire)
}

// handleControlRelease converges one terminal control Task through Task's
// CompleteClaimed/FailClaimed. Control Tasks are unbilled, so this handler
// never calls Billing, settles or refunds: both the fenced lease and the Task
// snapshot must prove the task is an unbilled agent.run task before the
// terminal write. A fence mismatch is treated as already released and never
// terminates a newer epoch. An owner deactivated after the run still converges:
// release depends only on the service token and the Task fence, never on live
// owner/target identity. Every non-converged failure remains retryable.
func (h *AgentWorkerExecutionHandler) handleControlRelease(w http.ResponseWriter, r *http.Request) {
	if _, err := h.authenticate(r, true); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	var body agentWorkerControlReleaseRequest
	if err := decodeAgentWorkerRequest(r, &body, agentWorkerExecutionMaxControlBody); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	if err := validateAgentWorkerControlRelease(&body); err != nil {
		agentgatewayhttp.WritePlatformError(w, err)
		return
	}
	ctx := r.Context()
	fenced, err := h.tasks.FenceClaimed(ctx, body.LeaseID, body.WorkerID)
	if err != nil {
		if agentWorkerExecutionReleaseConverged(err) {
			agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerControlReleaseResponse{Converged: true, Already: true})
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionLeaseError(err))
		return
	}
	if fenced.TaskID != body.LeaseID || fenced.WorkerID != body.WorkerID || fenced.Epoch != body.Fence {
		// This presentation is a stale or foreign epoch. It owns nothing to
		// terminate; never let it close a newer lease.
		agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerControlReleaseResponse{Converged: true, Already: true})
		return
	}
	owner := fenced.UserID
	if !agentWorkerExecutionControlLeaseValid(fenced, body.WorkerID, owner) {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionForbiddenError("control lease binding mismatch"))
		return
	}
	snapshot, err := h.tasks.Snapshot(ctx, taskapi.Principal{UserID: owner, OwnerKind: "user"}, body.LeaseID)
	if err != nil {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionUnavailableError("control lease state is unavailable"))
		return
	}
	if !agentWorkerExecutionControlSnapshotValid(snapshot, owner, body.RunID) || !agentWorkerControlScopeMatchesInput(snapshot.InputJSON, snapshot.BusinessRef, body.Scope) {
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionForbiddenError("control lease binding mismatch"))
		return
	}
	lease := taskapi.Lease{TaskID: body.LeaseID, WorkerID: body.WorkerID, Epoch: body.Fence}
	switch body.Status {
	case "succeeded":
		err = h.tasks.CompleteClaimed(ctx, lease, taskapi.Completion{Status: "succeeded"})
	default:
		reason := strings.TrimSpace(body.Reason)
		if reason == "" {
			reason = body.Status
		}
		err = h.tasks.FailClaimed(ctx, lease, body.Status, reason)
	}
	if err != nil {
		if agentWorkerExecutionReleaseConverged(err) {
			agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerControlReleaseResponse{Converged: true, Already: true})
			return
		}
		agentgatewayhttp.WritePlatformError(w, agentWorkerExecutionReleaseError(err))
		return
	}
	agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerControlReleaseResponse{Converged: true, Already: false})
}
