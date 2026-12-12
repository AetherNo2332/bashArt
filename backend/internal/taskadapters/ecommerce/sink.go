package ecommerce

import (
	"context"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

// ConsumerEcommerce is the task consumer kind routed to this sink.
const ConsumerEcommerce = task.ConsumerKind("ecommerce")

var (
	ErrLeaseInvalid        = errors.New("ecommerce sink: execution lease is invalid")
	ErrLeaseMismatch       = errors.New("ecommerce sink: execution lease does not match the task binding")
	ErrEnvelopeMismatch    = errors.New("ecommerce sink: result envelope does not match the execution lease")
	ErrResolutionMismatch  = errors.New("ecommerce sink: resolution version does not match the task binding")
	ErrMaterializerMissing = errors.New("ecommerce sink: materializer is unavailable")
)

// SinkRepository is the narrow persistence surface the sink revalidates.
type SinkRepository interface {
	TaskControlBindingForTask(taskID string) (*model.TaskControlBinding, error)
	EcommerceProject(userID string, id string) (*model.EcommerceProject, error)
	User(id string) (*model.User, error)
}

// Materializer is the ecommerce-side result writer. Materialize must be
// idempotent by task identity and resolution version.
type Materializer interface {
	Materialize(ctx context.Context, taskID string) error
}

// SinkOptions wires the ecommerce result sink.
type SinkOptions struct {
	Repository   SinkRepository
	Materializer Materializer
	Now          func() time.Time
}

// ResultSink revalidates the execution lease in the ecommerce domain before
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

// Deliver validates the lease and envelope, then hands the task to the
// ecommerce materializer. Authority comes only from the lease; the envelope
// carries no owner or capability claims.
func (s *ResultSink) Deliver(ctx context.Context, lease task.ExecutionLease, envelope task.ResultEnvelope) error {
	if s == nil || s.repo == nil || s.materializer == nil {
		return ErrMaterializerMissing
	}
	if ctx == nil || ctx.Err() != nil {
		return ErrLeaseInvalid
	}
	now := s.now().UTC()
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
	if err := s.validateProjectOwner(lease); err != nil {
		return err
	}
	return s.materializer.Materialize(ctx, string(lease.TaskID))
}

func validateLeaseTarget(lease task.ExecutionLease) error {
	if lease.Owner.Kind != identity.OwnerUser {
		return ErrLeaseMismatch
	}
	if lease.Target.Kind != KindEcommerceProject || strings.TrimSpace(lease.Target.ID) == "" {
		return ErrLeaseMismatch
	}
	return nil
}

func validateEnvelope(lease task.ExecutionLease, envelope task.ResultEnvelope) error {
	if envelope.TaskID != lease.TaskID || envelope.Consumer != ConsumerEcommerce {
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
		binding.ConsumerKind != string(ConsumerEcommerce) ||
		binding.Epoch != lease.Epoch || binding.GrantID != lease.GrantID {
		return ErrLeaseMismatch
	}
	return nil
}

func (s *ResultSink) validateProjectOwner(lease task.ExecutionLease) error {
	project, err := s.repo.EcommerceProject(lease.Owner.ID, lease.Target.ID)
	if err != nil || project == nil || project.UserID != lease.Owner.ID {
		return ErrLeaseMismatch
	}
	user, err := s.repo.User(lease.Owner.ID)
	if err != nil || user == nil || user.Status != model.UserStatusActive {
		return ErrLeaseMismatch
	}
	return nil
}

// Register registers this sink for the ecommerce consumer. Duplicate or empty
// registration is rejected by the router.
func (s *ResultSink) Register(router *task.SinkRouter) error {
	if router == nil {
		return task.ErrSinkRouterUnavailable
	}
	return router.Register(ConsumerEcommerce, s)
}

var _ task.ResultSink = (*ResultSink)(nil)
