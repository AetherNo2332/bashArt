package ecommerce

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
	binding *model.TaskControlBinding
	project *model.EcommerceProject
	user    *model.User
}

func (f *fakeSinkRepository) TaskControlBindingForTask(string) (*model.TaskControlBinding, error) {
	if f.binding == nil {
		return nil, errors.New("missing")
	}
	return f.binding, nil
}

func (f *fakeSinkRepository) EcommerceProject(userID, id string) (*model.EcommerceProject, error) {
	if f.project == nil || f.project.UserID != userID || f.project.ID != id {
		return nil, errors.New("not found")
	}
	return f.project, nil
}

func (f *fakeSinkRepository) User(id string) (*model.User, error) {
	if f.user == nil || f.user.ID != id {
		return nil, errors.New("not found")
	}
	return f.user, nil
}

type fakeMaterializer struct {
	calls  int
	taskID string
	err    error
}

func (f *fakeMaterializer) Materialize(_ context.Context, taskID string) error {
	f.calls++
	f.taskID = taskID
	return f.err
}

func ecommerceSinkFixture(t *testing.T) (*ResultSink, *fakeMaterializer, *fakeSinkRepository, task.ExecutionLease, task.ResultEnvelope, time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	lease := task.ExecutionLease{
		TaskID:       "task-1",
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"},
		WorkerID:     "worker-1",
		Target:       identity.ResourceRef{Kind: KindEcommerceProject, ID: "project-1"},
		GrantID:      "grant-1",
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        3,
		ExpiresAt:    now.Add(time.Hour),
	}
	envelope := task.ResultEnvelope{
		TaskID:            lease.TaskID,
		Consumer:          ConsumerEcommerce,
		Result:            task.ResultRef{Target: lease.Target, Version: 3},
		ResolutionVersion: 7,
		ProducedAt:        now,
	}
	repo := &fakeSinkRepository{
		binding: &model.TaskControlBinding{
			TaskID: string(lease.TaskID), OwnerKind: string(lease.Owner.Kind), OwnerID: lease.Owner.ID,
			TargetKind: string(lease.Target.Kind), TargetID: lease.Target.ID, ConsumerKind: string(ConsumerEcommerce),
			GrantID: lease.GrantID, Epoch: lease.Epoch, GrantExpiresAt: now.Add(time.Hour), ResolutionVersion: 7,
		},
		project: &model.EcommerceProject{ID: lease.Target.ID, UserID: lease.Owner.ID, Revision: 3},
		user:    &model.User{ID: lease.Owner.ID, Status: model.UserStatusActive},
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
	repo := &fakeSinkRepository{}
	if _, err := NewResultSink(SinkOptions{Repository: repo}); !errors.Is(err, ErrMaterializerMissing) {
		t.Fatalf("want ErrMaterializerMissing, got %v", err)
	}
}

func TestResultSinkDeliversOnce(t *testing.T) {
	sink, materializer, _, lease, envelope, _ := ecommerceSinkFixture(t)
	if err := sink.Deliver(context.Background(), lease, envelope); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if materializer.calls != 1 || materializer.taskID != string(lease.TaskID) {
		t.Fatalf("materializer calls=%d taskID=%q", materializer.calls, materializer.taskID)
	}
}

func TestResultSinkRejectsExpiredLease(t *testing.T) {
	sink, materializer, _, lease, envelope, now := ecommerceSinkFixture(t)
	lease.ExpiresAt = now.Add(-time.Second)
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("want ErrLeaseInvalid, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsExpiredBindingGrant(t *testing.T) {
	sink, materializer, repo, lease, envelope, now := ecommerceSinkFixture(t)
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
		{"owner", func(b *model.TaskControlBinding) { b.OwnerID = "user-b" }},
		{"target", func(b *model.TaskControlBinding) { b.TargetID = "project-other" }},
		{"epoch", func(b *model.TaskControlBinding) { b.Epoch++ }},
		{"grant", func(b *model.TaskControlBinding) { b.GrantID = "grant-other" }},
		{"consumer", func(b *model.TaskControlBinding) { b.ConsumerKind = "canvas" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sink, materializer, repo, lease, envelope, _ := ecommerceSinkFixture(t)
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

func TestResultSinkRejectsResolutionMismatch(t *testing.T) {
	sink, materializer, _, lease, envelope, _ := ecommerceSinkFixture(t)
	envelope.ResolutionVersion++
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrResolutionMismatch) {
		t.Fatalf("want ErrResolutionMismatch, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsEnvelopeMismatch(t *testing.T) {
	sink, materializer, _, lease, envelope, _ := ecommerceSinkFixture(t)
	envelope.Consumer = "canvas"
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrEnvelopeMismatch) {
		t.Fatalf("want ErrEnvelopeMismatch, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsCrossAccountProject(t *testing.T) {
	sink, materializer, repo, lease, envelope, _ := ecommerceSinkFixture(t)
	repo.project.UserID = "user-b"
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseMismatch) {
		t.Fatalf("want ErrLeaseMismatch, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsDisabledAccount(t *testing.T) {
	sink, materializer, repo, lease, envelope, _ := ecommerceSinkFixture(t)
	repo.user.Status = model.UserStatusDisabled
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseMismatch) {
		t.Fatalf("want ErrLeaseMismatch, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRejectsMissingBinding(t *testing.T) {
	sink, materializer, repo, lease, envelope, _ := ecommerceSinkFixture(t)
	repo.binding = nil
	if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, ErrLeaseMismatch) {
		t.Fatalf("want ErrLeaseMismatch, got %v", err)
	}
	if materializer.calls != 0 {
		t.Fatalf("materializer must not run")
	}
}

func TestResultSinkRegisterIsFailClosed(t *testing.T) {
	sink, _, _, _, _, _ := ecommerceSinkFixture(t)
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
