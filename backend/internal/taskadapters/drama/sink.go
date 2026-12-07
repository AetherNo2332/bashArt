package drama

import (
	"context"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

// ConsumerDrama is the task consumer kind routed to this sink. A capability
// package cannot import the business domain, so the literal is repeated here;
// internal/drama pins the same value in its own test.
const ConsumerDrama = task.ConsumerKind("drama")

var (
	ErrLeaseInvalid        = errors.New("drama sink: execution lease is invalid")
	ErrLeaseMismatch       = errors.New("drama sink: execution lease does not match the task binding")
	ErrEnvelopeMismatch    = errors.New("drama sink: result envelope does not match the execution lease")
	ErrResolutionMismatch  = errors.New("drama sink: resolution version does not match the task binding")
	ErrMaterializerMissing = errors.New("drama sink: materializer is unavailable")
)

// SinkRepository is the narrow persistence surface the sink revalidates.
type SinkRepository interface {
	TaskControlBindingForTask(taskID string) (*model.TaskControlBinding, error)
	DramaProduction(projectID string) (*model.DramaProduction, error)
	User(id string) (*model.User, error)
}

// Materializer is the drama-side result writer. MaterializeLeased must be
// idempotent by task identity and resolution version and must derive authority
// only from the validated execution lease.
type Materializer interface {
	MaterializeLeased(ctx context.Context, lease task.ExecutionLease) error
}

// SinkOptions wires the drama result sink.
type SinkOptions struct {
	Repository   SinkRepository
	Materializer Materializer
	Now          func() time.Time
}

// ResultSink revalidates the execution lease in the drama domain before
// delegating to the materializer. A missing binding, mismatched owner/target,
// stale epoch, expired lease, or resolution mismatch fails closed.
type ResultSink struct {
	repo         SinkRepository
	materializer Materializer
	now          func() time.Time
}

// NewResultSink validates its dependencies.
func NewResultSink(options SinkOptions) (*ResultSink, error) {
	if options.Repository == nil {
		return nil, ErrUnavailable
	}
	if options.Materializer == nil {
		return nil, ErrMaterializerMissing
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	return &ResultSink{repo: options.Repository, materializer: options.Materializer, now: now}, nil
}

// Deliver validates the lease and envelope, then hands the task to the drama
// materializer. Authority comes only from the lease; the envelope carries no
// owner or capability claims.
func (s *ResultSink) Deliver(ctx context.Context, lease task.ExecutionLease, envelope task.ResultEnvelope) error {
	if s == nil || s.repo == nil {
		return ErrUnavailable
	}
	if s.materializer == nil {
		return ErrMaterializerMissing
	}
	if ctx == nil || ctx.Err() != nil {
		return ErrLeaseInvalid
	}
	now := s.currentTime()
	if err := lease.Validate(now); err != nil {
		return ErrLeaseInvalid
	}
	if err := validateLeaseTarget(lease); err != nil {
		return err
	}
	if err := validateEnvelope(lease, envelope); err != nil {
		return err
	}
	binding, err := s.repo.TaskControlBindingForTask(string(lease.TaskID))
	if err != nil || binding == nil {
		return ErrLeaseMismatch
	}
	if err := validateBinding(binding, lease); err != nil {
		return err
	}
	if !now.Before(binding.GrantExpiresAt) {
		return ErrLeaseInvalid
	}
	if envelope.ResolutionVersion != binding.ResolutionVersion {
		return ErrResolutionMismatch
	}
	if err := s.validateProductionOwner(lease); err != nil {
		return err
	}
	return s.materializer.MaterializeLeased(ctx, lease)
}

func (s *ResultSink) currentTime() time.Time {
	if s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

func validateLeaseTarget(lease task.ExecutionLease) error {
	if lease.Owner.Kind != identity.OwnerUser {
		return ErrLeaseMismatch
	}
	if lease.Target.Kind != KindDramaProject || strings.TrimSpace(lease.Target.ID) == "" {
		return ErrLeaseMismatch
	}
	return nil
}

func validateEnvelope(lease task.ExecutionLease, envelope task.ResultEnvelope) error {
	if envelope.TaskID != lease.TaskID || envelope.Consumer != ConsumerDrama {
		return ErrEnvelopeMismatch
	}
	if envelope.Result.Target != lease.Target {
		return ErrEnvelopeMismatch
	}
	return nil
}

func validateBinding(binding *model.TaskControlBinding, lease task.ExecutionLease) error {
	if binding.OwnerKind != string(lease.Owner.Kind) || binding.OwnerID != lease.Owner.ID ||
		binding.TargetKind != string(lease.Target.Kind) || binding.TargetID != lease.Target.ID ||
		binding.ConsumerKind != string(ConsumerDrama) ||
		binding.Epoch != lease.Epoch || binding.GrantID != lease.GrantID {
		return ErrLeaseMismatch
	}
	return nil
}

func (s *ResultSink) validateProductionOwner(lease task.ExecutionLease) error {
	production, err := s.repo.DramaProduction(lease.Target.ID)
	if err != nil || production == nil || production.ProjectID != lease.Target.ID || production.UserID != lease.Owner.ID {
		return ErrLeaseMismatch
	}
	user, err := s.repo.User(lease.Owner.ID)
	if err != nil || user == nil || user.Status != model.UserStatusActive {
		return ErrLeaseMismatch
	}
	return nil
}

// Register registers this sink for the drama consumer. Duplicate or empty
// registration is rejected by the router.
func (s *ResultSink) Register(router *task.SinkRouter) error {
	if router == nil {
		return task.ErrSinkRouterUnavailable
	}
	return router.Register(ConsumerDrama, s)
}

var _ task.ResultSink = (*ResultSink)(nil)
