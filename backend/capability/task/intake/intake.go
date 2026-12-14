// Package intake owns the single consumer submission gate. Its invariant is the
// order of decisions: validate principal, authorize/mint the control grant, then
// preflight (routing and pricing), protect secrets, and only then commit.
package intake

import (
	"context"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/capability/task/intake/internal"
)

type store interface {
	CheckIdempotency(ctx context.Context, keyHash, fingerprint string) (api.Handle, bool, error)
	Submit(ctx context.Context, draft api.Draft) (api.Handle, bool, error)
}

type authorizer interface {
	Authorize(ctx context.Context, principal api.Principal, taskID string, target api.Target, consumerKind, workbenchKind, capability string) (api.Grant, error)
}

type preparer interface {
	Prepare(ctx context.Context, request api.PrepareRequest) (api.Prepared, error)
}

type wake interface {
	Wake(ctx context.Context, taskID string) error
}

// Deps is the intake's own narrow dependency statement.
type Deps struct {
	Store      store
	Authorizer authorizer
	Preparer   preparer
	Wake       wake
	Now        func() time.Time
	NewID      func() (string, error)
}

// T is the submission gate facade.
type T struct {
	store      store
	authorizer authorizer
	preparer   preparer
	wake       wake
	now        func() time.Time
	newID      func() (string, error)
}

// New validates and freezes the gate dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Authorizer == nil || deps.Preparer == nil || deps.Wake == nil {
		return nil, fmt.Errorf("%w: intake Store, Authorizer, Preparer and Wake are required", api.ErrInvalid)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: intake Now and NewID are required", api.ErrInvalid)
	}
	return &T{store: deps.Store, authorizer: deps.Authorizer, preparer: deps.Preparer, wake: deps.Wake, now: deps.Now, newID: deps.NewID}, nil
}

// Submit runs the fixed TSK-01 decision sequence and commits one task.
func (t *T) Submit(ctx context.Context, principal api.Principal, submission api.Submission) (api.Handle, error) {
	// 1. Principal validation is first: nothing else may run for a non-user subject.
	if err := internal.ValidatePrincipal(principal); err != nil {
		return api.Handle{}, err
	}
	if err := internal.ValidateSubmission(submission); err != nil {
		return api.Handle{}, err
	}
	taskID, err := t.newID()
	if err != nil {
		return api.Handle{}, fmt.Errorf("%w: cannot mint task id", api.ErrInvalid)
	}
	keyHash := internal.KeyHash(principal.UserID, submission.IdempotencyKey)
	fingerprint, err := internal.Fingerprint(submission)
	if err != nil {
		return api.Handle{}, err
	}

	// 2. Target authorization and control Grant happen before route or pricing.
	grant, err := t.authorizer.Authorize(ctx, principal, taskID, submission.Target,
		submission.ConsumerKind, submission.WorkbenchKind, submission.Intent.Capability)
	if err != nil {
		return api.Handle{}, fmt.Errorf("%w: %w", api.ErrDenied, err)
	}
	if strings.TrimSpace(grant.ID) == "" || !grant.ExpiresAt.After(t.now()) {
		return api.Handle{}, fmt.Errorf("%w: control grant is missing or expired", api.ErrDenied)
	}

	// A replay is answered after authorization, before any price probe.
	if existing, ok, err := t.store.CheckIdempotency(ctx, keyHash, fingerprint); err != nil {
		return api.Handle{}, err
	} else if ok {
		existing.Replayed = true
		return existing, nil
	}

	// 3. Preflight is the only route/price resolution point.
	prepared, err := t.preparer.Prepare(ctx, api.PrepareRequest{
		TaskID: taskID, UserID: principal.UserID,
		Capability: submission.Intent.Capability, Operation: submission.Intent.Operation,
		Model: submission.Intent.Model, Prompt: submission.Intent.Prompt,
		Width: submission.Intent.Width, Height: submission.Intent.Height,
		Resolution: submission.Intent.Resolution, References: submission.Intent.References,
		Options: submission.Intent.Options, MaxChargeMicrocredits: submission.Intent.MaxChargeMicrocredits,
	})
	if err != nil {
		return api.Handle{}, err
	}
	if prepared.ChargeMicrocredits <= 0 {
		return api.Handle{}, fmt.Errorf("%w: preflight returned a non-positive price", api.ErrBillingUnavailable)
	}
	if submission.Intent.MaxChargeMicrocredits > 0 && prepared.ChargeMicrocredits > submission.Intent.MaxChargeMicrocredits {
		return api.Handle{}, fmt.Errorf("%w: quoted %d exceeds authorized %d", api.ErrChargeLimitExceeded,
			prepared.ChargeMicrocredits, submission.Intent.MaxChargeMicrocredits)
	}
	if prepared.TaskType == "" {
		prepared.TaskType = TypeForCapability(submission.Intent.Capability)
	}
	if strings.TrimSpace(prepared.Capability) == "" {
		prepared.Capability = strings.ToLower(strings.TrimSpace(submission.Intent.Capability))
	}

	// 4. ProtectTaskSecrets before any text can reach the durable task row.
	prepared.InputJSON = internal.ProtectJSON(prepared.InputJSON)
	prepared.PlanJSON = internal.ProtectJSON(prepared.PlanJSON)

	// 5. The store commits Reserve + tasks + binding + idempotency atomically.
	handle, replayed, err := t.store.Submit(ctx, api.Draft{
		TaskID: taskID, Principal: principal, Submission: submission, Prepared: prepared,
		Grant: grant, KeyHash: keyHash, Fingerprint: fingerprint, Now: t.now().UTC(),
	})
	if err != nil {
		return api.Handle{}, err
	}
	handle.Replayed = handle.Replayed || replayed
	if !replayed {
		// Wake is a latency hint, not a second source of truth. The worker reads
		// the committed task row even if the wake transport is temporarily down.
		_ = t.wake.Wake(ctx, handle.TaskID)
	}
	return handle, nil
}

// Quote runs authorization before preflight and never writes a task or an order.
func (t *T) Quote(ctx context.Context, principal api.Principal, target api.Target, intent api.Intent) (api.Quote, error) {
	if err := internal.ValidatePrincipal(principal); err != nil {
		return api.Quote{}, err
	}
	if strings.TrimSpace(target.Kind) == "" || strings.TrimSpace(target.ID) == "" {
		return api.Quote{}, fmt.Errorf("%w: target kind and id are required", api.ErrInvalid)
	}
	if err := internal.ValidateIntent(intent); err != nil {
		return api.Quote{}, err
	}
	taskID, err := t.newID()
	if err != nil {
		return api.Quote{}, fmt.Errorf("%w: cannot mint preview id", api.ErrInvalid)
	}
	if _, err := t.authorizer.Authorize(ctx, principal, taskID, target, "", "", intent.Capability); err != nil {
		return api.Quote{}, fmt.Errorf("%w: %w", api.ErrDenied, err)
	}
	prepared, err := t.preparer.Prepare(ctx, api.PrepareRequest{
		TaskID: taskID, UserID: principal.UserID, Capability: intent.Capability, Operation: intent.Operation,
		Model: intent.Model, Prompt: intent.Prompt, Width: intent.Width, Height: intent.Height,
		Resolution: intent.Resolution, References: intent.References, Options: intent.Options,
		MaxChargeMicrocredits: intent.MaxChargeMicrocredits,
	})
	if err != nil {
		return api.Quote{}, err
	}
	if prepared.ChargeMicrocredits <= 0 {
		return api.Quote{}, fmt.Errorf("%w: preflight returned a non-positive price", api.ErrBillingUnavailable)
	}
	if intent.MaxChargeMicrocredits > 0 && prepared.ChargeMicrocredits > intent.MaxChargeMicrocredits {
		return api.Quote{}, fmt.Errorf("%w: quoted %d exceeds authorized %d", api.ErrChargeLimitExceeded,
			prepared.ChargeMicrocredits, intent.MaxChargeMicrocredits)
	}
	return api.Quote{
		AmountMicrocredits: prepared.ChargeMicrocredits, MultiplierBPS: prepared.MultiplierBPS,
		Lines: []string{}, LogicalModelID: prepared.LogicalModelID,
		LogicalModelRevisionID: prepared.LogicalModelRevisionID, ChannelID: prepared.ChannelID,
	}, nil
}

// TypeForCapability is the single task type naming rule. Keeping it beside the
// intake gate makes an accidental second naming table impossible to introduce.
func TypeForCapability(capability string) string {
	switch strings.ToLower(strings.TrimSpace(capability)) {
	case "text", "image", "video", "audio":
		return "canvas_" + strings.ToLower(strings.TrimSpace(capability))
	default:
		return ""
	}
}
