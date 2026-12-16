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

// StoreControlDeps is the trusted control-service dependency statement.
type StoreControlDeps struct {
	Store    *store.S
	Leases   *tasklease.T
	LeaseTTL time.Duration
}

// StoreControl is the real Service behind the internal-agent HTTP surface: it
// uses Task's scoped claim/renew/fence through tasklease and the agent store for
// run snapshots/cancel.
type StoreControl struct {
	store  *store.S
	leases *tasklease.T
	ttl    time.Duration
}

// NewStoreControl validates the dependencies (fail closed on nil).
func NewStoreControl(deps StoreControlDeps) (*StoreControl, error) {
	if deps.Store == nil || deps.Leases == nil || deps.LeaseTTL <= 0 {
		return nil, errors.New("agent/workerhttp: Store, Leases and a positive LeaseTTL are required")
	}
	return &StoreControl{store: deps.Store, leases: deps.Leases, ttl: deps.LeaseTTL}, nil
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
	grant, found, err := c.leases.Claim(ctx, tasklease.CapabilityRun, workerID, c.ttl)
	if err != nil {
		return ClaimResult{}, controlError(err)
	}
	if !found {
		return ClaimResult{Claim: nil, RetryAfterMS: 1000}, nil
	}
	if _, err := c.store.GetRun(ctx, grant.UserID, grant.RunID); err != nil {
		return ClaimResult{}, &FrameError{Code: agentprotocol.CodeRunNotFound, Message: "claimed control lease has no run"}
	}
	return ClaimResult{Claim: &Claim{
		RunID: grant.RunID, LeaseID: grant.LeaseID, Fence: grant.Fence, LeaseExpiresAt: grant.ExpiresAt.UTC(),
	}, RetryAfterMS: 0}, nil
}

func grantOf(workerID string, lease Lease) agentapi.LeaseGrant {
	return agentapi.LeaseGrant{RunID: lease.RunID, LeaseID: lease.LeaseID, Fence: lease.Fence, WorkerID: workerID}
}

// Renew extends the fenced lease and reports cancel_requested from Task.
func (c *StoreControl) Renew(ctx context.Context, workerID string, lease Lease) (RenewResult, error) {
	renewed, err := c.leases.Renew(ctx, grantOf(workerID, lease), c.ttl)
	if err != nil {
		return RenewResult{}, controlError(err)
	}
	if _, err := c.store.GetRun(ctx, renewed.UserID, lease.RunID); err != nil {
		return RenewResult{}, controlError(err)
	}
	return RenewResult{LeaseExpiresAt: renewed.ExpiresAt.UTC(), CancelRequested: renewed.CancelRequested}, nil
}

// Snapshot returns the stored frozen snapshot after the Task fence/authorization
// gate confirms the presented lease still belongs to this worker.
func (c *StoreControl) Snapshot(ctx context.Context, workerID string, lease Lease) (SnapshotResult, error) {
	fenced, err := c.leases.Fence(ctx, grantOf(workerID, lease))
	if err != nil {
		return SnapshotResult{}, controlError(err)
	}
	raw, err := c.store.GetRunSnapshot(ctx, fenced.UserID, lease.RunID)
	if err != nil {
		return SnapshotResult{}, controlError(err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &obj); err != nil || obj == nil {
		return SnapshotResult{}, &FrameError{Code: agentprotocol.CodeInternal, Message: "stored snapshot is not a json object"}
	}
	return SnapshotResult{Snapshot: json.RawMessage(raw)}, nil
}

// Cancel reports the worker's stop intent. The lease must still fence; the run
// store performs the single conditional terminal transition (canceled or the
// already-existing terminal state mapped to "terminal").
func (c *StoreControl) Cancel(ctx context.Context, workerID string, lease Lease, reason string) (CancelResult, error) {
	fenced, err := c.leases.Fence(ctx, grantOf(workerID, lease))
	if err != nil {
		return CancelResult{}, controlError(err)
	}
	if strings.TrimSpace(reason) == "" {
		reason = "canceled"
	}
	status, err := c.store.CancelRun(ctx, fenced.UserID, lease.RunID, reason)
	if err != nil {
		return CancelResult{}, controlError(err)
	}
	if status == "canceled" {
		return CancelResult{Status: "canceled"}, nil
	}
	if status != "succeeded" && status != "failed" && status != "canceled" {
		return CancelResult{}, fmt.Errorf("agent/workerhttp: unexpected cancel status %q", status)
	}
	return CancelResult{Status: "terminal"}, nil
}
