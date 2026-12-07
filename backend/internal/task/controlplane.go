package task

// Control-plane implementation of ControlPlane and ExecutionControl.
//
// Identity rules enforced here:
//   - identity.Principal is minted only by authz; every entry point rejects an
//     empty principal, owner, or actor.
//   - The owner scope is derived only from Principal.Owner. Submission has no
//     owner/user field, and Task.UserID is written as Owner.ID only for the
//     user-kind fast index.
//   - A non-empty target must be authorized by the registered
//     authz.TargetAuthorizer inside the submission transaction.
//   - ExecutionLease is derived only here after a claim, and reads are fenced by
//     that lease. Unknown, unregistered, expired, or mismatched authority fails
//     closed.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var (
	ErrControlUnavailable   = errors.New("task control: control plane is unavailable")
	ErrPrincipalRequired    = errors.New("task control: authz-minted principal, owner, and actor are required")
	ErrOwnerKindUnsupported = errors.New("task control: only user-kind owners are supported")
	ErrTargetUnauthorized   = errors.New("task control: target is not authorized")
	ErrSubmissionRejected   = errors.New("task control: submission rejected")
	ErrTaskNotFound         = errors.New("task control: task not found")
	ErrTaskNotCancellable   = errors.New("task control: task cannot be cancelled in its current state")
	ErrTaskNotRetryable     = errors.New("task control: task cannot be retried in its current state")
	ErrSubscribeUnavailable = errors.New("task control: event subscription is not implemented")
	ErrNoTaskAvailable      = errors.New("task control: no task is available")
	ErrLeaseNotHeld         = errors.New("task control: lease is not held by this worker")
	ErrWorkerGrantRequired  = errors.New("task control: worker grant is required")
)

// ControlPlaneRepository is the narrow persistence surface the control plane
// needs. It is implemented by *repository.Repository and stays inside
// repository/model; no consumer package is imported.
type ControlPlaneRepository interface {
	TaskIdempotencyByKey(keyHash string) (*model.TaskIdempotency, error)
	SubmitTaskControlPlane(task *model.Task, binding *model.TaskControlBinding, idempotency *model.TaskIdempotency, fingerprint string, authorize func() (repository.TaskControlGrant, error)) (string, bool, error)
	TaskForControlOwner(ownerKind, ownerID, taskID string) (*model.Task, error)
	TasksForControlOwner(ownerKind, ownerID string, filter repository.TaskControlFilter) ([]model.Task, error)
	CancelTaskForControlOwner(ownerKind, ownerID, taskID string, now time.Time) (bool, error)
	RetryTaskForControlOwner(ownerKind, ownerID, taskID string, authorize func() (repository.TaskControlGrant, error), now time.Time) (bool, error)
	ClaimNextControlTask(owner string, consumers []string, leaseDuration time.Duration) (*repository.TaskControlRecord, error)
	TaskForControlLease(ownerKind, ownerID, taskID, targetKind, targetID string, epoch int64, workerID string, now time.Time) (*repository.TaskControlRecord, error)
}

// TargetResolver resolves the registered authorizer for a target kind. It is
// the narrow slice of authz.TargetRegistry used here; an empty registry or
// unregistered kind denies the submission.
type TargetResolver interface {
	Authorize(ctx context.Context, principal identity.Principal, capability identity.Capability, target identity.ResourceRef) (identity.Grant, error)
}

// ControlOptions wires the control plane. Repository and Targets are mandatory;
// Workers is optional and only gates ClaimNext. A nil task-worker authorizer
// leaves Submit/Get/List/Cancel/Retry unchanged but makes every claim fail
// closed with ErrWorkerGrantRequired.
type ControlOptions struct {
	Repository ControlPlaneRepository
	Targets    TargetResolver
	Workers    TaskWorkerAuthorizer
	Now        func() time.Time
	LeaseTTL   time.Duration
}

// ControlService is the minimal Principal-driven task control plane.
type ControlService struct {
	repo     ControlPlaneRepository
	targets  TargetResolver
	workers  TaskWorkerAuthorizer
	now      func() time.Time
	leaseTTL time.Duration
}

// NewControlService validates every dependency and returns a fail-closed
// service. A nil repository, target resolver, or clock is a construction error.
func NewControlService(options ControlOptions) (*ControlService, error) {
	if options.Repository == nil || options.Targets == nil {
		return nil, ErrControlUnavailable
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	ttl := options.LeaseTTL
	if ttl <= 0 {
		ttl = 2 * time.Minute
	}
	return &ControlService{repo: options.Repository, targets: options.Targets, workers: options.Workers, now: now, leaseTTL: ttl}, nil
}

var (
	_ ControlPlane     = (*ControlService)(nil)
	_ ExecutionControl = (*ControlService)(nil)
)

// Submit authorizes the target, resolves idempotency, and persists the task,
// binding, and idempotency row in one transaction. Owner comes only from the
// principal; a replay returns the original task with Replayed=true.
func (s *ControlService) Submit(ctx context.Context, principal identity.Principal, submission Submission) (Handle, error) {
	if err := s.ready(ctx); err != nil {
		return Handle{}, err
	}
	if err := validatePrincipal(principal); err != nil {
		return Handle{}, err
	}
	if err := submission.Validate(); err != nil {
		return Handle{}, err
	}
	if principal.Owner.Kind != identity.OwnerUser {
		return Handle{}, ErrOwnerKindUnsupported
	}
	submission = normalizeSubmission(submission)
	fingerprint, err := submissionFingerprint(principal, submission)
	if err != nil {
		return Handle{}, err
	}
	keyHash := idempotencyHash(principal, submission)
	now := s.now().UTC()
	task := &model.Task{
		ID: newControlTaskID(), UserID: principal.Owner.ID, OwnerKind: string(principal.Owner.Kind),
		TargetKind: string(submission.Target.Kind), TargetID: submission.Target.ID, ConsumerKind: string(submission.Consumer),
		Type: string(submission.Kind), Operation: submission.Spec.Operation, Prompt: submission.Spec.Prompt, Model: submission.Spec.Model,
		Status: model.TaskStatusQueued, CreatedAt: now, UpdatedAt: now,
	}
	if len(submission.Spec.Payload) > 0 {
		task.InputJSON = string(submission.Spec.Payload)
	}
	binding := &model.TaskControlBinding{
		TaskID: task.ID, OwnerKind: task.OwnerKind, OwnerID: task.UserID,
		TargetKind: task.TargetKind, TargetID: task.TargetID, ConsumerKind: task.ConsumerKind,
		IdempotencyKeyHash: keyHash, ResolutionVersion: 1, CreatedAt: now, UpdatedAt: now,
	}
	idempotency := &model.TaskIdempotency{
		ID: newControlTaskID(), KeyHash: keyHash, Fingerprint: fingerprint, TaskID: task.ID,
		OwnerKind: task.OwnerKind, OwnerID: task.UserID, ConsumerKind: task.ConsumerKind,
		TargetKind: task.TargetKind, TargetID: task.TargetID, Actor: principal.Subject(),
		ClientID: submission.Idempotency.ClientID, OperationID: submission.Idempotency.OperationID, CreatedAt: now,
	}
	authorize := func() (repository.TaskControlGrant, error) {
		return s.authorizeTarget(ctx, principal, submission.Target)
	}
	replayedID, replayed, err := s.repo.SubmitTaskControlPlane(task, binding, idempotency, fingerprint, authorize)
	if err != nil {
		if errors.Is(err, repository.ErrTaskControlIdempotencyExists) {
			return s.replayAfterRace(principal, keyHash, fingerprint)
		}
		if errors.Is(err, repository.ErrTaskControlFingerprintMismatch) {
			return Handle{}, fmt.Errorf("%w: idempotency key reused with a different request", ErrSubmissionRejected)
		}
		return Handle{}, err
	}
	if replayed {
		return s.replayedHandle(principal, replayedID, fingerprint)
	}
	return Handle{TaskID: TaskID(task.ID), Status: StatusQueued}, nil
}

// Get reads one task within the derived owner scope. A cross-owner ID returns
// the same not-found error as a missing task, so existence never leaks.
func (s *ControlService) Get(ctx context.Context, principal identity.Principal, id TaskID) (View, error) {
	if err := s.ready(ctx); err != nil {
		return View{}, err
	}
	if err := validatePrincipal(principal); err != nil {
		return View{}, err
	}
	task, err := s.repo.TaskForControlOwner(string(principal.Owner.Kind), principal.Owner.ID, string(id))
	if err != nil {
		return View{}, ownerScopedError(err)
	}
	return viewOf(task), nil
}

// List returns one owner-scoped page.
func (s *ControlService) List(ctx context.Context, principal identity.Principal, filter Filter) (Page, error) {
	if err := s.ready(ctx); err != nil {
		return Page{}, err
	}
	if err := validatePrincipal(principal); err != nil {
		return Page{}, err
	}
	query := repository.TaskControlFilter{
		Kinds: filterStrings(filter.Kinds), Statuses: filterStrings(filter.Statuses),
		Consumers: filterStrings(filter.Consumers), Limit: filter.Limit, After: filter.After,
	}
	if query.Limit <= 0 || query.Limit > 100 {
		query.Limit = 50
	}
	if filter.Target != nil {
		query.TargetKind, query.TargetID = string(filter.Target.Kind), filter.Target.ID
	}
	tasks, err := s.repo.TasksForControlOwner(string(principal.Owner.Kind), principal.Owner.ID, query)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: make([]View, 0, len(tasks))}
	for index := range tasks {
		page.Items = append(page.Items, viewOf(&tasks[index]))
	}
	if len(tasks) == query.Limit && query.Limit > 0 {
		page.NextCursor = tasks[len(tasks)-1].ID
	}
	return page, nil
}

// Cancel cancels a queued/running task within the derived owner scope.
func (s *ControlService) Cancel(ctx context.Context, principal identity.Principal, id TaskID) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	if err := validatePrincipal(principal); err != nil {
		return err
	}
	changed, err := s.repo.CancelTaskForControlOwner(string(principal.Owner.Kind), principal.Owner.ID, string(id), s.now().UTC())
	if err != nil {
		return err
	}
	if changed {
		return nil
	}
	return s.classifyWriteMiss(principal, string(id), ErrTaskNotCancellable)
}

// Retry re-queues a failed/cancelled task, re-authorizing the stored target
// with the current principal before replacing the grant.
func (s *ControlService) Retry(ctx context.Context, principal identity.Principal, id TaskID) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	if err := validatePrincipal(principal); err != nil {
		return err
	}
	task, err := s.repo.TaskForControlOwner(string(principal.Owner.Kind), principal.Owner.ID, string(id))
	if err != nil {
		return ownerScopedError(err)
	}
	target := TargetRef{Kind: identity.ResourceKind(task.TargetKind), ID: task.TargetID}
	if !target.Valid() {
		return ErrTargetUnauthorized
	}
	authorize := func() (repository.TaskControlGrant, error) {
		return s.authorizeTarget(ctx, principal, target)
	}
	changed, err := s.repo.RetryTaskForControlOwner(string(principal.Owner.Kind), principal.Owner.ID, string(id), authorize, s.now().UTC())
	if err != nil {
		return err
	}
	if !changed {
		return ErrTaskNotRetryable
	}
	return nil
}

// Subscribe is not implemented in this slice. It returns a stable error instead
// of an empty channel so callers cannot mistake it for success (debt CONTROL-01).
func (s *ControlService) Subscribe(ctx context.Context, principal identity.Principal, filter Filter) (<-chan Event, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	if err := validatePrincipal(principal); err != nil {
		return nil, err
	}
	return nil, ErrSubscribeUnavailable
}

// ClaimNext verifies a signed task-worker grant, then claims one task whose
// durable binding selects one of the grant's consumer kinds. A missing token,
// missing authorizer, invalid or expired grant, empty worker, or empty consumer
// set fails closed. The returned lease is always bound to the grant's worker.
func (s *ControlService) ClaimNext(ctx context.Context, token string) (*ExecutionLease, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	if s.workers == nil || strings.TrimSpace(token) == "" {
		return nil, ErrWorkerGrantRequired
	}
	grant, err := s.workers.VerifyTaskWorkerGrant(token, s.now().UTC())
	if err != nil {
		return nil, err
	}
	workerID := strings.TrimSpace(grant.WorkerID)
	consumers := make([]string, 0, len(grant.Consumers))
	for _, consumer := range grant.Consumers {
		trimmed := strings.TrimSpace(string(consumer))
		if trimmed == "" {
			return nil, ErrWorkerGrantRequired
		}
		consumers = append(consumers, trimmed)
	}
	if workerID == "" || len(consumers) == 0 {
		return nil, ErrWorkerGrantRequired
	}
	record, err := s.repo.ClaimNextControlTask(workerID, consumers, s.leaseTTL)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, ErrNoTaskAvailable
	}
	lease, err := leaseFromRecord(record)
	if err != nil {
		return nil, err
	}
	if lease.WorkerID != workerID {
		return nil, ErrLeaseNotHeld
	}
	if err := lease.Validate(s.now().UTC()); err != nil {
		return nil, err
	}
	return lease, nil
}

// TaskForExecution reads a task only through a validated lease.
func (s *ControlService) TaskForExecution(ctx context.Context, lease ExecutionLease) (ExecutionTask, error) {
	if err := s.ready(ctx); err != nil {
		return ExecutionTask{}, err
	}
	now := s.now().UTC()
	if err := lease.Validate(now); err != nil {
		return ExecutionTask{}, err
	}
	record, err := s.repo.TaskForControlLease(
		string(lease.Owner.Kind), lease.Owner.ID, string(lease.TaskID),
		string(lease.Target.Kind), lease.Target.ID, lease.Epoch, lease.WorkerID, now,
	)
	if err != nil {
		if errors.Is(err, repository.ErrTaskControlLeaseMismatch) {
			return ExecutionTask{}, ErrLeaseNotHeld
		}
		return ExecutionTask{}, ErrLeaseNotHeld
	}
	if record.Binding.GrantID != lease.GrantID || !sameCapabilities(record.Binding.CapabilitiesJSON, lease.Capabilities) {
		return ExecutionTask{}, ErrLeaseNotHeld
	}
	return executionTaskOf(&record.Task), nil
}

func (s *ControlService) ready(ctx context.Context) error {
	if s == nil || s.repo == nil || s.targets == nil || s.now == nil {
		return ErrControlUnavailable
	}
	if ctx == nil {
		return ErrControlUnavailable
	}
	return ctx.Err()
}

func (s *ControlService) authorizeTarget(ctx context.Context, principal identity.Principal, target TargetRef) (repository.TaskControlGrant, error) {
	grant, err := s.authorizeIdentityTarget(ctx, principal, target)
	if err != nil {
		return repository.TaskControlGrant{}, err
	}
	capabilities, err := json.Marshal(grant.Capabilities)
	if err != nil {
		return repository.TaskControlGrant{}, err
	}
	return repository.TaskControlGrant{
		ID: grant.ID, Subject: grant.Subject, CapabilitiesJSON: string(capabilities),
		Epoch: grant.Epoch, ExpiresAt: grant.ExpiresAt,
	}, nil
}

// authorizeIdentityTarget is the shared authorization path: it asks the
// registered authorizer and re-verifies the full authority tuple before
// returning the identity grant unchanged.
func (s *ControlService) authorizeIdentityTarget(ctx context.Context, principal identity.Principal, target TargetRef) (identity.Grant, error) {
	grant, err := s.targets.Authorize(ctx, principal, identity.CapabilityWrite, target)
	if err != nil {
		return identity.Grant{}, fmt.Errorf("%w: %v", ErrTargetUnauthorized, err)
	}
	if err := s.verifyGrant(principal, target, grant); err != nil {
		return identity.Grant{}, err
	}
	return grant, nil
}

// verifyGrant re-checks the full authority tuple even though the registry
// already validated it, so a swapped resolver cannot widen the grant.
func (s *ControlService) verifyGrant(principal identity.Principal, target TargetRef, grant identity.Grant) error {
	if err := authz.ValidateGrant(grant, s.now()); err != nil {
		return fmt.Errorf("%w: %v", ErrTargetUnauthorized, err)
	}
	if grant.Subject != principal.Subject() || grant.Owner != principal.Owner || grant.Target != target {
		return ErrTargetUnauthorized
	}
	if !grant.Capabilities.Has(identity.CapabilityWrite) || !grant.Capabilities.Has(identity.CapabilityRead) {
		return ErrTargetUnauthorized
	}
	return nil
}

func (s *ControlService) replayedHandle(principal identity.Principal, taskID, fingerprint string) (Handle, error) {
	task, err := s.repo.TaskForControlOwner(string(principal.Owner.Kind), principal.Owner.ID, taskID)
	if err != nil {
		return Handle{}, ownerScopedError(err)
	}
	_ = fingerprint
	return Handle{TaskID: TaskID(task.ID), Status: statusOf(task.Status), Replayed: true}, nil
}

// replayAfterRace handles a concurrent submit that won the idempotency insert:
// the stored row decides replay vs conflict, never the losing writer.
func (s *ControlService) replayAfterRace(principal identity.Principal, keyHash, fingerprint string) (Handle, error) {
	stored, err := s.repo.TaskIdempotencyByKey(keyHash)
	if err != nil {
		return Handle{}, err
	}
	if stored == nil {
		return Handle{}, ErrSubmissionRejected
	}
	if stored.Fingerprint != fingerprint {
		return Handle{}, fmt.Errorf("%w: idempotency key reused with a different request", ErrSubmissionRejected)
	}
	return s.replayedHandle(principal, stored.TaskID, fingerprint)
}

// classifyWriteMiss distinguishes "not visible to this owner" from "visible but
// not in a writable state" without leaking existence to a cross-owner caller.
func (s *ControlService) classifyWriteMiss(principal identity.Principal, taskID string, stateErr error) error {
	if _, err := s.repo.TaskForControlOwner(string(principal.Owner.Kind), principal.Owner.ID, taskID); err != nil {
		return ownerScopedError(err)
	}
	return stateErr
}

func validatePrincipal(principal identity.Principal) error {
	if strings.TrimSpace(principal.ID) == "" && strings.TrimSpace(principal.Subject()) == "" {
		return ErrPrincipalRequired
	}
	if !principal.Owner.Valid() || !principal.Actor.Valid() {
		return ErrPrincipalRequired
	}
	return nil
}

func normalizeSubmission(submission Submission) Submission {
	submission.Kind = TaskKind(strings.TrimSpace(string(submission.Kind)))
	submission.Target.Kind = identity.ResourceKind(strings.TrimSpace(string(submission.Target.Kind)))
	submission.Target.ID = strings.TrimSpace(submission.Target.ID)
	submission.Consumer = normalizeConsumer(submission.Consumer)
	submission.Idempotency.OperationID = strings.TrimSpace(submission.Idempotency.OperationID)
	submission.Idempotency.ClientID = strings.TrimSpace(submission.Idempotency.ClientID)
	return submission
}

// idempotencyHash scopes the key to owner + consumer + target + actor + client
// + operation. The same operation from another account hashes differently.
func idempotencyHash(principal identity.Principal, submission Submission) string {
	parts := []string{
		string(principal.Owner.Kind), principal.Owner.ID, string(submission.Consumer),
		string(submission.Target.Kind), submission.Target.ID, principal.Subject(),
		submission.Idempotency.ClientID, submission.Idempotency.OperationID,
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func submissionFingerprint(principal identity.Principal, submission Submission) (string, error) {
	encoded, err := json.Marshal([]any{
		string(principal.Owner.Kind), principal.Owner.ID, principal.Subject(),
		string(submission.Kind), string(submission.Target.Kind), submission.Target.ID,
		string(submission.Consumer), submission.Spec.Operation, submission.Spec.Prompt, submission.Spec.Model, submission.Spec.Payload,
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func ownerScopedError(err error) error {
	if errors.Is(err, repository.ErrTaskControlBindingMissing) {
		return err
	}
	return ErrTaskNotFound
}

func newControlTaskID() string {
	return kernel.NewID()
}

func filterStrings[T ~string](values []T) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(string(value)); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func viewOf(task *model.Task) View {
	return View{
		ID: TaskID(task.ID), Kind: TaskKind(task.Type), Status: statusOf(task.Status), Stage: task.Stage,
		Progress: task.Progress, Target: TargetRef{Kind: identity.ResourceKind(task.TargetKind), ID: task.TargetID},
		Consumer: ConsumerKind(task.ConsumerKind), CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt,
	}
}

func executionTaskOf(task *model.Task) ExecutionTask {
	value := ExecutionTask{
		ID: TaskID(task.ID), Kind: TaskKind(task.Type), Status: statusOf(task.Status),
		Target:   TargetRef{Kind: identity.ResourceKind(task.TargetKind), ID: task.TargetID},
		Consumer: ConsumerKind(task.ConsumerKind), CreatedAt: task.CreatedAt,
	}
	if task.InputJSON != "" {
		value.Spec.Operation, value.Spec.Prompt, value.Spec.Model = task.Operation, task.Prompt, task.Model
		value.Spec.Payload = json.RawMessage(task.InputJSON)
	}
	return value
}

func statusOf(status model.TaskStatus) Status {
	return Status(status)
}

func leaseFromRecord(record *repository.TaskControlRecord) (*ExecutionLease, error) {
	binding := record.Binding
	var capabilities identity.CapabilitySet
	if strings.TrimSpace(binding.CapabilitiesJSON) != "" {
		if err := json.Unmarshal([]byte(binding.CapabilitiesJSON), &capabilities); err != nil {
			return nil, ErrLeaseCapabilities
		}
	}
	lease := &ExecutionLease{
		TaskID: TaskID(record.Task.ID), Owner: identity.OwnerScope{Kind: identity.OwnerKind(binding.OwnerKind), ID: binding.OwnerID},
		WorkerID: record.Task.LeaseOwner, Target: TargetRef{Kind: identity.ResourceKind(binding.TargetKind), ID: binding.TargetID},
		GrantID: binding.GrantID, Capabilities: capabilities, Epoch: binding.Epoch, ExpiresAt: binding.GrantExpiresAt,
	}
	if record.Task.LeaseExpiresAt != nil && !record.Task.LeaseExpiresAt.IsZero() && record.Task.LeaseExpiresAt.Before(lease.ExpiresAt) {
		lease.ExpiresAt = *record.Task.LeaseExpiresAt
	}
	return lease, nil
}

func sameCapabilities(raw string, expected identity.CapabilitySet) bool {
	var stored identity.CapabilitySet
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return false
	}
	if len(stored) != len(expected) {
		return false
	}
	for _, capability := range expected {
		if !stored.Has(capability) {
			return false
		}
	}
	return true
}
