// axis: task.intake | root: T

// Package intake runs the single consumer submission gate. Its invariant is the
// order of decisions: validate principal, authorize/mint the control grant,
// answer an idempotent replay, check the per-account active task ceiling, then
// preflight (routing and pricing), protect secrets, and only then commit.
package intake

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/capability/task/intake/internal"
	"bashart/backend/foundation/tx"
)

type store interface {
	CheckIdempotency(ctx context.Context, keyHash, fingerprint string) (api.Handle, bool, error)
	InsertSubmitted(ctx context.Context, txn tx.Tx, draft api.Draft) error
	InsertControlTask(ctx context.Context, draft api.Draft) error
	ActiveCount(ctx context.Context, userID string) (int, error)
}

// activeLimits is the per-account active task ceiling source (task policy
// active_task_limit). The policy facade is injected; intake never reads a
// settings key and never keeps a second default.
type activeLimits interface {
	ActiveTaskLimit(ctx context.Context) (int, error)
}

type authorizer interface {
	Authorize(ctx context.Context, principal api.Principal, taskID string, target api.Target, consumerKind, workbenchKind, capability string) (api.TaskControlGrant, error)
}

// identityWriteCapability is the identity permission this gate asks for: every
// submission and quote is a write-side decision on the target. A submission's
// Intent.Capability ("image", "video", "agent.run"…) is the semantic work kind
// used for task naming and pricing, never an identity permission.
const identityWriteCapability = "write"

type preparer interface {
	Prepare(ctx context.Context, request api.PrepareRequest) (api.Prepared, error)
}

type billing interface {
	Reserve(ctx context.Context, request api.OrderReserveRequest, then func(tx.Tx) error) (orderID string, wrote bool, err error)
}

type wake interface {
	Wake(ctx context.Context, taskID string) error
}

// Deps is the intake's own narrow dependency statement.
type Deps struct {
	Store      store
	Authorizer authorizer
	Preparer   preparer
	Billing    billing
	Wake       wake
	// Limits is the per-account active task ceiling source. It is required: a
	// missing source fails closed instead of silently admitting unbounded
	// concurrent tasks.
	Limits activeLimits
	Now    func() time.Time
	NewID  func() (string, error)
}

// T is the submission gate facade.
type T struct {
	store      store
	authorizer authorizer
	preparer   preparer
	billing    billing
	wake       wake
	limits     activeLimits
	now        func() time.Time
	newID      func() (string, error)
}

// New validates and freezes the gate dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Authorizer == nil || deps.Preparer == nil || deps.Billing == nil || deps.Wake == nil {
		return nil, fmt.Errorf("%w: intake Store, Authorizer, Preparer, Billing and Wake are required", api.ErrInvalid)
	}
	if deps.Limits == nil {
		return nil, fmt.Errorf("%w: intake Limits is required", api.ErrInvalid)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: intake Now and NewID are required", api.ErrInvalid)
	}
	return &T{store: deps.Store, authorizer: deps.Authorizer, preparer: deps.Preparer, billing: deps.Billing, wake: deps.Wake,
		limits: deps.Limits, now: deps.Now, newID: deps.NewID}, nil
}

// Submit runs the fixed decision sequence and commits one task together with
// the billing reservation owned by Orders.Reserve.
func (t *T) Submit(ctx context.Context, principal api.Principal, submission api.Submission) (api.Handle, error) {
	// 1. Principal validation is first: nothing else may run for a non-user subject.
	if err := internal.ValidatePrincipal(principal); err != nil {
		return api.Handle{}, err
	}
	if err := internal.ValidateSubmission(submission); err != nil {
		return api.Handle{}, err
	}
	if err := internal.ValidateSnapshotOwner(submission, principal.UserID); err != nil {
		return api.Handle{}, err
	}
	taskID, err := t.newID()
	if err != nil || strings.TrimSpace(taskID) == "" {
		return api.Handle{}, fmt.Errorf("%w: cannot mint task id", api.ErrInvalid)
	}
	keyHash := internal.KeyHash(principal.UserID, submission.IdempotencyKey)
	fingerprint, err := internal.Fingerprint(submission)
	if err != nil {
		return api.Handle{}, err
	}

	// 2. Target authorization and control TaskControlGrant happen before route or pricing.
	grant, err := t.authorizer.Authorize(ctx, principal, taskID, submission.Target,
		submission.ConsumerKind, submission.WorkbenchKind, identityWriteCapability)
	if err != nil {
		if errors.Is(err, api.ErrDenied) {
			return api.Handle{}, fmt.Errorf("%w: %w", api.ErrDenied, err)
		}
		return api.Handle{}, err
	}
	if err := internal.ValidateGrant(grant, t.now()); err != nil {
		return api.Handle{}, err
	}

	// A replay is answered after authorization, before any price probe.
	if existing, ok, err := t.store.CheckIdempotency(ctx, keyHash, fingerprint); err != nil {
		return api.Handle{}, err
	} else if ok {
		existing.Replayed = true
		return existing, nil
	}

	// 3. The per-account active task ceiling runs after the replay answer and
	// before preflight: an already committed task is never refused because of
	// its own occupancy, and a refused submission resolves no route, prices
	// nothing, reserves no credit and writes no task row.
	if err := t.enforceActiveTaskLimit(ctx, principal.UserID); err != nil {
		return api.Handle{}, err
	}

	// 4. Preflight is the only route/price resolution point.
	prepared, err := t.preparer.Prepare(ctx, prepareRequestOf(taskID, principal.UserID, submission))
	if err != nil {
		return api.Handle{}, err
	}
	if prepared.Unbilled {
		return api.Handle{}, fmt.Errorf("%w: an unbilled control lease plan requires SubmitControlLease", api.ErrInvalid)
	}
	if err := normalizePrepared(&prepared, submission.Intent.Capability); err != nil {
		return api.Handle{}, err
	}
	if submission.Intent.MaxChargeMicrocredits > 0 && prepared.Reserve.Microcredits > submission.Intent.MaxChargeMicrocredits {
		return api.Handle{}, fmt.Errorf("%w: quoted %d exceeds authorized %d", api.ErrChargeLimitExceeded,
			prepared.Reserve.Microcredits, submission.Intent.MaxChargeMicrocredits)
	}

	// 5. ProtectTaskSecrets before any text can reach the durable task row.
	prepared.InputJSON = internal.ProtectJSON(prepared.InputJSON)
	prepared.PlanJSON = internal.ProtectJSON(prepared.PlanJSON)

	// 6. Mint the billing order id, then commit Reserve(order+hold) + task +
	// binding + idempotency atomically. Billing owns the transaction and runs
	// InsertSubmitted inside its Then callback.
	orderID, err := t.newID()
	if err != nil || strings.TrimSpace(orderID) == "" {
		return api.Handle{}, fmt.Errorf("%w: cannot mint order id", api.ErrInvalid)
	}
	draft := api.Draft{
		TaskID: taskID, OrderID: orderID, Principal: principal, Submission: submission,
		Prepared: prepared, Grant: grant, KeyHash: keyHash, Fingerprint: fingerprint,
		Now: t.now().UTC(),
	}
	request := reserveRequestOf(principal.UserID, taskID, orderID, prepared)

	wroteLocally := false
	reservedOrderID, billingWrote, reserveErr := t.billing.Reserve(ctx, request, func(txn tx.Tx) error {
		wroteLocally = true
		return t.store.InsertSubmitted(ctx, txn, draft)
	})
	if reserveErr != nil || !wroteLocally || !billingWrote {
		// A concurrent winner / replay, or a callback unique conflict, is
		// resolved by re-reading the task idempotency record. Never swallow the
		// original failure when no winner exists.
		existing, ok, checkErr := t.store.CheckIdempotency(ctx, keyHash, fingerprint)
		if checkErr != nil {
			if reserveErr != nil {
				return api.Handle{}, fmt.Errorf("%w: %w", checkErr, reserveErr)
			}
			return api.Handle{}, checkErr
		}
		if ok {
			existing.Replayed = true
			return existing, nil
		}
		if reserveErr != nil {
			return api.Handle{}, reserveErr
		}
		return api.Handle{}, fmt.Errorf("%w: reserve replayed without a task record", api.ErrBillingUnavailable)
	}
	if strings.TrimSpace(reservedOrderID) == "" {
		return api.Handle{}, fmt.Errorf("%w: reserve returned an empty order id", api.ErrBillingUnavailable)
	}
	if reservedOrderID != orderID {
		return api.Handle{}, fmt.Errorf("%w: reserve returned order %q, expected %q", api.ErrBillingUnavailable, reservedOrderID, orderID)
	}
	handle := api.Handle{TaskID: taskID, OrderID: reservedOrderID, Status: "queued"}
	// Wake is a latency hint, not a second source of truth. It runs only for a
	// genuinely new commit, and its failure never changes the durable outcome.
	_ = t.wake.Wake(ctx, handle.TaskID)
	return handle, nil
}

// SubmitControlLease is the explicit generic non-billing control lease path. It
// runs the same principal validation, authorisation, idempotency, preflight and
// secret redaction as Submit, but the injected Preparer must declare the plan
// Unbilled: no Billing order is created or reserved, no money is settled or
// refunded. A priced plan is refused here and an unbilled plan is refused on
// the paid path, so zero-price never masquerades as a billing reservation.
func (t *T) SubmitControlLease(ctx context.Context, principal api.Principal, submission api.Submission) (api.Handle, error) {
	if err := internal.ValidatePrincipal(principal); err != nil {
		return api.Handle{}, err
	}
	if err := internal.ValidateSubmission(submission); err != nil {
		return api.Handle{}, err
	}
	if err := internal.ValidateSnapshotOwner(submission, principal.UserID); err != nil {
		return api.Handle{}, err
	}
	taskID, err := t.newID()
	if err != nil || strings.TrimSpace(taskID) == "" {
		return api.Handle{}, fmt.Errorf("%w: cannot mint task id", api.ErrInvalid)
	}
	keyHash := internal.KeyHash(principal.UserID, submission.IdempotencyKey)
	fingerprint, err := internal.Fingerprint(submission)
	if err != nil {
		return api.Handle{}, err
	}
	grant, err := t.authorizer.Authorize(ctx, principal, taskID, submission.Target,
		submission.ConsumerKind, submission.WorkbenchKind, identityWriteCapability)
	if err != nil {
		if errors.Is(err, api.ErrDenied) {
			return api.Handle{}, fmt.Errorf("%w: %w", api.ErrDenied, err)
		}
		return api.Handle{}, err
	}
	if err := internal.ValidateGrant(grant, t.now()); err != nil {
		return api.Handle{}, err
	}
	if existing, ok, err := t.store.CheckIdempotency(ctx, keyHash, fingerprint); err != nil {
		return api.Handle{}, err
	} else if ok {
		existing.Replayed = true
		return existing, nil
	}
	prepared, err := t.preparer.Prepare(ctx, prepareRequestOf(taskID, principal.UserID, submission))
	if err != nil {
		return api.Handle{}, err
	}
	if err := normalizeControlPrepared(&prepared, submission.Intent.Capability); err != nil {
		return api.Handle{}, err
	}
	prepared.InputJSON = internal.ProtectJSON(prepared.InputJSON)
	prepared.PlanJSON = internal.ProtectJSON(prepared.PlanJSON)
	draft := api.Draft{
		TaskID: taskID, Principal: principal, Submission: submission, Prepared: prepared,
		Grant: grant, KeyHash: keyHash, Fingerprint: fingerprint, Now: t.now().UTC(),
	}
	if err := t.store.InsertControlTask(ctx, draft); err != nil {
		existing, ok, checkErr := t.store.CheckIdempotency(ctx, keyHash, fingerprint)
		if checkErr != nil {
			return api.Handle{}, fmt.Errorf("%w: %w", checkErr, err)
		}
		if ok {
			existing.Replayed = true
			return existing, nil
		}
		return api.Handle{}, err
	}
	handle := api.Handle{TaskID: taskID, Status: "queued"}
	_ = t.wake.Wake(ctx, handle.TaskID)
	return handle, nil
}

// enforceActiveTaskLimit refuses a submission while the owner already holds
// active_task_limit queued or running tasks. The ceiling comes from the task
// policy and the occupancy from the store; both reads happen before preflight,
// so a refused submission creates neither a billing order nor a task row. An
// unreadable ceiling or count fails closed: it is never treated as free.
func (t *T) enforceActiveTaskLimit(ctx context.Context, userID string) error {
	limit, err := t.limits.ActiveTaskLimit(ctx)
	if err != nil {
		return err
	}
	active, err := t.store.ActiveCount(ctx, userID)
	if err != nil {
		return err
	}
	if active >= limit {
		return fmt.Errorf("%w: %d queued or running tasks reached the limit of %d",
			api.ErrActiveTaskLimitExceeded, active, limit)
	}
	return nil
}

func prepareRequestOf(taskID, userID string, submission api.Submission) api.PrepareRequest {
	intent := submission.Intent
	return api.PrepareRequest{
		TaskID: taskID, UserID: userID, Capability: intent.Capability, Operation: intent.Operation,
		Model: intent.Model, Prompt: intent.Prompt, Width: intent.Width, Height: intent.Height,
		Resolution: intent.Resolution, References: intent.References, Options: intent.Options,
		MaxChargeMicrocredits: intent.MaxChargeMicrocredits,
		BusinessRef:           submission.BusinessRef, OperationID: submission.OperationID,
		Snapshot: submission.Snapshot,
	}
}

// normalizeControlPrepared validates an explicitly unbilled control lease plan.
// Only an injected preparer can produce one; it must not carry any price,
// reservation or multiplier.
func normalizeControlPrepared(prepared *api.Prepared, capability string) error {
	normalized := strings.ToLower(strings.TrimSpace(capability))
	if !prepared.Unbilled {
		return fmt.Errorf("%w: control lease requires a preparer that declares the plan unbilled", api.ErrInvalid)
	}
	if strings.TrimSpace(prepared.Capability) == "" {
		prepared.Capability = normalized
	}
	if prepared.Capability != normalized {
		return fmt.Errorf("%w: prepared capability %q does not match intent %q", api.ErrInvalid, prepared.Capability, normalized)
	}
	if strings.TrimSpace(prepared.TaskType) == "" {
		prepared.TaskType = TypeForCapability(normalized)
	}
	if prepared.TaskType == "" || prepared.TaskType != TypeForCapability(normalized) {
		return fmt.Errorf("%w: control lease task type %q is not the single naming rule", api.ErrInvalid, prepared.TaskType)
	}
	if prepared.Reserve.Microcredits != 0 || prepared.ChargeMicrocredits != 0 || prepared.MultiplierBPS != 0 {
		return fmt.Errorf("%w: a control lease must not carry a price or a billing reservation", api.ErrInvalid)
	}
	prepared.Reserve = api.ReserveSnapshot{}
	prepared.ChargeMicrocredits = 0
	prepared.MultiplierBPS = 0
	return nil
}

// Quote runs authorization before preflight and never writes a task or an order.
func (t *T) Quote(ctx context.Context, principal api.Principal, target api.Target, intent api.Intent) (api.TaskQuote, error) {
	if err := internal.ValidatePrincipal(principal); err != nil {
		return api.TaskQuote{}, err
	}
	if strings.TrimSpace(target.Kind) == "" || strings.TrimSpace(target.ID) == "" {
		return api.TaskQuote{}, fmt.Errorf("%w: target kind and id are required", api.ErrInvalid)
	}
	if err := internal.ValidateIntent(intent); err != nil {
		return api.TaskQuote{}, err
	}
	taskID, err := t.newID()
	if err != nil || strings.TrimSpace(taskID) == "" {
		return api.TaskQuote{}, fmt.Errorf("%w: cannot mint preview id", api.ErrInvalid)
	}
	grant, err := t.authorizer.Authorize(ctx, principal, taskID, target, "", "", identityWriteCapability)
	if err != nil {
		if errors.Is(err, api.ErrDenied) {
			return api.TaskQuote{}, fmt.Errorf("%w: %w", api.ErrDenied, err)
		}
		return api.TaskQuote{}, err
	}
	if err := internal.ValidateGrant(grant, t.now()); err != nil {
		return api.TaskQuote{}, err
	}
	prepared, err := t.preparer.Prepare(ctx, api.PrepareRequest{
		TaskID: taskID, UserID: principal.UserID, Capability: intent.Capability, Operation: intent.Operation,
		Model: intent.Model, Prompt: intent.Prompt, Width: intent.Width, Height: intent.Height,
		Resolution: intent.Resolution, References: intent.References, Options: intent.Options,
		MaxChargeMicrocredits: intent.MaxChargeMicrocredits,
	})
	if err != nil {
		return api.TaskQuote{}, err
	}
	if err := normalizePrepared(&prepared, intent.Capability); err != nil {
		return api.TaskQuote{}, err
	}
	if intent.MaxChargeMicrocredits > 0 && prepared.Reserve.Microcredits > intent.MaxChargeMicrocredits {
		return api.TaskQuote{}, fmt.Errorf("%w: quoted %d exceeds authorized %d", api.ErrChargeLimitExceeded,
			prepared.Reserve.Microcredits, intent.MaxChargeMicrocredits)
	}
	return api.TaskQuote{
		AmountMicrocredits: prepared.Reserve.Microcredits, MultiplierBPS: prepared.Reserve.MultiplierBPS,
		Lines: []string{}, LogicalModelID: prepared.LogicalModelID,
		LogicalModelRevisionID: prepared.LogicalModelRevisionID, ChannelID: prepared.ChannelID,
	}, nil
}

// normalizePrepared makes the frozen Reserve snapshot the single pricing view.
// The legacy ChargeMicrocredits/MultiplierBPS projection is filled from it so
// both copies always agree. A missing charge ceiling is defaulted to the quoted
// amount; an explicitly invalid ceiling fails closed.
func normalizePrepared(prepared *api.Prepared, capability string) error {
	if prepared.Unbilled {
		return fmt.Errorf("%w: an unbilled control lease plan cannot be priced", api.ErrInvalid)
	}
	normalized := strings.ToLower(strings.TrimSpace(capability))
	if strings.TrimSpace(prepared.Capability) == "" {
		prepared.Capability = normalized
	}
	if prepared.TaskType == "" {
		prepared.TaskType = TypeForCapability(prepared.Capability)
	}
	prepared.Reserve.Capability = prepared.Capability
	// The model/route facts are copied from the Prepared top-level facts. The
	// Prepared top-level is authoritative: if the pre-filled Reserve already
	// carried a non-empty fact that disagrees with Prepared, the Prepared value
	// overwrites it. These carry key/id only; no display name is projected here.
	prepared.Reserve.Model = prepared.Model
	prepared.Reserve.LogicalModelID = prepared.LogicalModelID
	prepared.Reserve.ChannelID = prepared.ChannelID
	prepared.Reserve.ChannelModelID = prepared.ChannelModelID
	// Quantity is a usage count fact carried from Prepared.Reserve unchanged:
	// normalizePrepared does not default or backfill it, and a 0 stays 0. The
	// non-image fixed quantity=1 rule belongs to the billing side, not intake.
	if prepared.Reserve.Microcredits <= 0 && prepared.ChargeMicrocredits > 0 {
		prepared.Reserve.Microcredits = prepared.ChargeMicrocredits
	}
	if prepared.Reserve.MultiplierBPS == 0 && prepared.MultiplierBPS != 0 {
		prepared.Reserve.MultiplierBPS = prepared.MultiplierBPS
	}
	if prepared.Reserve.Microcredits <= 0 {
		return fmt.Errorf("%w: preflight returned a non-positive price", api.ErrBillingUnavailable)
	}
	if !prepared.Reserve.ChargeLimitSet {
		prepared.Reserve.ChargeLimitSet = true
		prepared.Reserve.ChargeLimitMicrocredits = prepared.Reserve.Microcredits
	}
	if prepared.Reserve.ChargeLimitMicrocredits <= 0 {
		return fmt.Errorf("%w: preflight returned an invalid charge limit", api.ErrBillingUnavailable)
	}
	prepared.ChargeMicrocredits = prepared.Reserve.Microcredits
	prepared.MultiplierBPS = prepared.Reserve.MultiplierBPS
	return nil
}

func reserveRequestOf(userID, taskID, orderID string, prepared api.Prepared) api.OrderReserveRequest {
	snapshot := prepared.Reserve
	return api.OrderReserveRequest{
		UserID: userID, OrderID: orderID, IdempotencyKey: "task:" + taskID,
		Capability: snapshot.Capability, BillingMode: snapshot.BillingMode,
		// Model/route facts were copied from the Prepared top-level by
		// normalizePrepared; they carry key/id only, no display name.
		Model:          snapshot.Model,
		LogicalModelID: snapshot.LogicalModelID,
		ChannelID:      snapshot.ChannelID,
		ChannelModelID: snapshot.ChannelModelID,
		// Quantity is a usage count fact carried through unchanged; intake does
		// not default or rewrite it (0 stays 0).
		Quantity: snapshot.Quantity,
		// Resolution and VideoSeconds are request-side selector facts carried
		// through unchanged; intake neither interprets nor fabricates them.
		Resolution:   snapshot.Resolution,
		VideoSeconds: snapshot.VideoSeconds,
		Microcredits: snapshot.Microcredits, ChargeLimitSet: snapshot.ChargeLimitSet,
		ChargeLimitMicrocredits: snapshot.ChargeLimitMicrocredits, MultiplierBPS: snapshot.MultiplierBPS,
		PriceTierID: snapshot.PriceTierID, PriceTierVersion: snapshot.PriceTierVersion,
		UserGroup: snapshot.UserGroup, PriceCurrency: snapshot.PriceCurrency,
		CurrencyRateMicrocredits: snapshot.CurrencyRateMicrocredits, VideoFormulaTokens: snapshot.VideoFormulaTokens,
		ReferenceVideoDurationMillis:     snapshot.ReferenceVideoDurationMillis,
		ReferenceVideoPixels:             snapshot.ReferenceVideoPixels,
		InputTokenPriceMicrocredits:      snapshot.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:     snapshot.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits:     snapshot.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits: snapshot.CacheWriteTokenPriceMicrocredits,
		UnitPriceMicrocredits:            snapshot.UnitPriceMicrocredits,
	}
}

// TypeForCapability is the single task type naming rule. Keeping it beside the
// intake gate makes an accidental second naming table impossible to introduce.
func TypeForCapability(capability string) string {
	return internal.TypeForCapability(capability)
}
