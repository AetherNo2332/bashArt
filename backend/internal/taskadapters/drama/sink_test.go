package drama

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

type fakeSinkRepository struct {
	binding    *model.TaskControlBinding
	production *model.DramaProduction
	user       *model.User
}

func (f *fakeSinkRepository) TaskControlBindingForTask(string) (*model.TaskControlBinding, error) {
	if f.binding == nil {
		return nil, errors.New("missing")
	}
	return f.binding, nil
}

func (f *fakeSinkRepository) DramaProduction(string) (*model.DramaProduction, error) {
	if f.production == nil {
		return nil, errors.New("missing")
	}
	return f.production, nil
}

func (f *fakeSinkRepository) User(string) (*model.User, error) {
	if f.user == nil {
		return nil, errors.New("missing")
	}
	return f.user, nil
}

type fakeMaterializer struct {
	calls int
	lease task.ExecutionLease
	err   error
}

func (f *fakeMaterializer) MaterializeLeased(_ context.Context, lease task.ExecutionLease) error {
	f.calls++
	f.lease = lease
	return f.err
}

func dramaSinkFixture(t *testing.T) (*ResultSink, *fakeMaterializer, *fakeSinkRepository, task.ExecutionLease, task.ResultEnvelope, time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	lease := task.ExecutionLease{
		TaskID:       "task-1",
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"},
		WorkerID:     "worker-1",
		Target:       identity.ResourceRef{Kind: KindDramaProject, ID: "project-a"},
		GrantID:      "grant-1",
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        4,
		ExpiresAt:    now.Add(time.Hour),
	}
	envelope := task.ResultEnvelope{
		TaskID:            lease.TaskID,
		Consumer:          ConsumerDrama,
		Result:            task.ResultRef{Target: lease.Target, Version: 3},
		ResolutionVersion: 2,
		ProducedAt:        now,
	}
	repo := &fakeSinkRepository{
		binding: &model.TaskControlBinding{
			TaskID: string(lease.TaskID), OwnerKind: string(lease.Owner.Kind), OwnerID: lease.Owner.ID,
			TargetKind: string(lease.Target.Kind), TargetID: lease.Target.ID, ConsumerKind: string(ConsumerDrama),
			GrantID: lease.GrantID, Epoch: lease.Epoch, GrantExpiresAt: now.Add(time.Hour), ResolutionVersion: 2,
		},
		production: &model.DramaProduction{ProjectID: lease.Target.ID, UserID: lease.Owner.ID, Revision: 7},
		user:       &model.User{ID: lease.Owner.ID, Status: model.UserStatusActive},
	}
	materializer := &fakeMaterializer{}
	sink, err := NewResultSink(SinkOptions{Repository: repo, Materializer: materializer, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("sink: %v", err)
	}
	return sink, materializer, repo, lease, envelope, now
}

func TestNewResultSinkRequiresDependencies(t *testing.T) {
	if _, err := NewResultSink(SinkOptions{Materializer: &fakeMaterializer{}}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
	if _, err := NewResultSink(SinkOptions{Repository: &fakeSinkRepository{}}); !errors.Is(err, ErrMaterializerMissing) {
		t.Fatalf("want ErrMaterializerMissing, got %v", err)
	}
}

func TestResultSinkDeliversOnce(t *testing.T) {
	sink, materializer, _, lease, envelope, _ := dramaSinkFixture(t)
	if err := sink.Deliver(context.Background(), lease, envelope); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if materializer.calls != 1 || materializer.lease.TaskID != lease.TaskID {
		t.Fatalf("materializer calls=%d lease=%+v", materializer.calls, materializer.lease)
	}
}

func TestResultSinkRejectsExpiredLease(t *testing.T) {
	sink, materializer, _, lease, envelope, now := dramaSinkFixture(t)
	lease.ExpiresAt = now.Add(-time.Second)
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("want ErrLeaseInvalid, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsExpiredBindingGrant(t *testing.T) {
	sink, materializer, repo, lease, envelope, now := dramaSinkFixture(t)
	repo.binding.GrantExpiresAt = now.Add(-time.Second)
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("want ErrLeaseInvalid, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsBindingMismatches(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*model.TaskControlBinding)
	}{
		{"owner kind", func(b *model.TaskControlBinding) { b.OwnerKind = "workspace" }},
		{"owner", func(b *model.TaskControlBinding) { b.OwnerID = "user-b" }},
		{"target kind", func(b *model.TaskControlBinding) { b.TargetKind = "canvas" }},
		{"target", func(b *model.TaskControlBinding) { b.TargetID = "project-other" }},
		{"consumer", func(b *model.TaskControlBinding) { b.ConsumerKind = "canvas" }},
		{"epoch", func(b *model.TaskControlBinding) { b.Epoch++ }},
		{"grant", func(b *model.TaskControlBinding) { b.GrantID = "grant-other" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sink, materializer, repo, lease, envelope, _ := dramaSinkFixture(t)
			tc.mutate(repo.binding)
			if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseMismatch) {
				t.Fatalf("want ErrLeaseMismatch, got %v", err)
			}
			if materializer.calls != 0 {
				t.Fatalf("materializer must not run")
			}
		})
	}
}

func TestResultSinkRejectsEnvelopeMismatches(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*task.ResultEnvelope)
	}{
		{"task", func(e *task.ResultEnvelope) { e.TaskID = "task-other" }},
		{"consumer", func(e *task.ResultEnvelope) { e.Consumer = "canvas" }},
		{"target", func(e *task.ResultEnvelope) {
			e.Result.Target = identity.ResourceRef{Kind: KindDramaProject, ID: "project-other"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sink, materializer, _, lease, envelope, _ := dramaSinkFixture(t)
			tc.mutate(&envelope)
			if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrEnvelopeMismatch) {
				t.Fatalf("want ErrEnvelopeMismatch, got %v", err)
			}
			if materializer.calls != 0 {
				t.Fatalf("materializer must not run")
			}
		})
	}
}

func TestResultSinkRejectsResolutionMismatch(t *testing.T) {
	sink, materializer, _, lease, envelope, _ := dramaSinkFixture(t)
	envelope.ResolutionVersion++
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrResolutionMismatch) {
		t.Fatalf("want ErrResolutionMismatch, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsCrossAccountProduction(t *testing.T) {
	sink, materializer, repo, lease, envelope, _ := dramaSinkFixture(t)
	repo.production.UserID = "user-b"
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseMismatch) {
		t.Fatalf("want ErrLeaseMismatch, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsSubstitutedProduction(t *testing.T) {
	sink, materializer, repo, lease, envelope, _ := dramaSinkFixture(t)
	repo.production.ProjectID = "project-other"
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseMismatch) {
		t.Fatalf("want ErrLeaseMismatch, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsDisabledAccount(t *testing.T) {
	sink, materializer, repo, lease, envelope, _ := dramaSinkFixture(t)
	repo.user.Status = model.UserStatusDisabled
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseMismatch) {
		t.Fatalf("want ErrLeaseMismatch, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsMissingBinding(t *testing.T) {
	sink, materializer, repo, lease, envelope, _ := dramaSinkFixture(t)
	repo.binding = nil
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseMismatch) {
		t.Fatalf("want ErrLeaseMismatch, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsWrongLeaseTarget(t *testing.T) {
	sink, materializer, _, lease, envelope, _ := dramaSinkFixture(t)
	lease.Target = identity.ResourceRef{Kind: "canvas", ID: "project-a"}
	envelope.Result.Target = lease.Target
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseMismatch) {
		t.Fatalf("want ErrLeaseMismatch, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkPropagatesMaterializerError(t *testing.T) {
	sink, materializer, _, lease, envelope, _ := dramaSinkFixture(t)
	want := errors.New("materialize failed")
	materializer.err = want
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, want) {
		t.Fatalf("want %v, got %v", want, err)
	}
	if materializer.calls != 1 {
		t.Fatalf("materializer calls = %d, want 1", materializer.calls)
	}
}

func TestResultSinkRegisterIsFailClosed(t *testing.T) {
	sink, _, _, _, _, _ := dramaSinkFixture(t)
	if err := sink.Register(nil); !errors.Is(err, task.ErrSinkRouterUnavailable) {
		t.Fatalf("want ErrSinkRouterUnavailable, got %v", err)
	}
	router := task.NewSinkRouter()
	if err := sink.Register(router); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := sink.Register(router); !errors.Is(err, task.ErrSinkAlreadyRegistered) {
		t.Fatalf("want ErrSinkAlreadyRegistered, got %v", err)
	}
}

func TestSinkRouterRejectsEmptyConsumerAndUnregisteredRoute(t *testing.T) {
	sink, _, _, lease, envelope, _ := dramaSinkFixture(t)
	router := task.NewSinkRouter()
	if err := router.Register("", sink); !errors.Is(err, task.ErrSinkConsumerRequired) {
		t.Fatalf("want ErrSinkConsumerRequired, got %v", err)
	}
	if err := router.Route(context.Background(), lease, envelope); !errors.Is(err, task.ErrSinkNotRegistered) {
		t.Fatalf("want ErrSinkNotRegistered, got %v", err)
	}
	if err := sink.Register(router); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := router.Route(context.Background(), lease, envelope); err != nil {
		t.Fatalf("route registered sink: %v", err)
	}
}
