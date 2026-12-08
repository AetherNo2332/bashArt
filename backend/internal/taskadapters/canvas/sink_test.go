package canvas

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

type fakeSinkMaterializer struct {
	calls int
	err   error
	lease task.ExecutionLease
}

func (f *fakeSinkMaterializer) MaterializeLeased(_ context.Context, lease task.ExecutionLease) error {
	f.calls++
	f.lease = lease
	return f.err
}

type fakeSinkRepository struct {
	binding *model.TaskControlBinding
	canvas  *model.CanvasProject
	user    *model.User
	err     error
}

func (f *fakeSinkRepository) TaskControlBindingForTask(string) (*model.TaskControlBinding, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.binding, nil
}

func (f *fakeSinkRepository) CanvasProjectForUser(userID, id string) (*model.CanvasProject, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.canvas == nil || f.canvas.UserID != userID || f.canvas.ID != id {
		return nil, errors.New("not found")
	}
	return f.canvas, nil
}

func (f *fakeSinkRepository) User(string) (*model.User, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.user, nil
}

func canvasSinkFixture() (*ResultSink, *fakeSinkMaterializer, *fakeSinkRepository, task.ExecutionLease, task.ResultEnvelope, time.Time) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	lease := task.ExecutionLease{
		TaskID:       "task-1",
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"},
		WorkerID:     "worker-1",
		Target:       identity.ResourceRef{Kind: KindCanvas, ID: "canvas-a"},
		GrantID:      "grant-1",
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        4,
		ExpiresAt:    now.Add(time.Hour),
	}
	repo := &fakeSinkRepository{
		binding: &model.TaskControlBinding{
			TaskID: "task-1", OwnerKind: "user", OwnerID: "user-a",
			TargetKind: string(KindCanvas), TargetID: "canvas-a", ConsumerKind: string(ConsumerCanvas),
			GrantID: "grant-1", Epoch: 4, GrantExpiresAt: now.Add(time.Hour), ResolutionVersion: 2,
		},
		canvas: &model.CanvasProject{ID: "canvas-a", UserID: "user-a"},
		user:   &model.User{ID: "user-a", Status: model.UserStatusActive},
	}
	materializer := &fakeSinkMaterializer{}
	sink, err := NewResultSink(SinkOptions{Repository: repo, Materializer: materializer, Now: func() time.Time { return now }})
	if err != nil {
		panic(err)
	}
	envelope := task.ResultEnvelope{
		TaskID: "task-1", Consumer: ConsumerCanvas,
		Result:            task.ResultRef{Target: lease.Target},
		ResolutionVersion: 2,
	}
	return sink, materializer, repo, lease, envelope, now
}

func TestCanvasSinkDeliversValidatedLease(t *testing.T) {
	sink, materializer, _, lease, envelope, _ := canvasSinkFixture()
	if err := sink.Deliver(context.Background(), lease, envelope); err != nil {
		t.Fatal(err)
	}
	if materializer.calls != 1 || materializer.lease.TaskID != lease.TaskID {
		t.Fatalf("materializer = %+v", materializer)
	}
}

func TestCanvasSinkRejectsBadAuthority(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*task.ExecutionLease, *task.ResultEnvelope, *fakeSinkRepository)
		want   error
	}{
		{name: "expired lease", mutate: func(l *task.ExecutionLease, _ *task.ResultEnvelope, _ *fakeSinkRepository) {
			l.ExpiresAt = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		}, want: ErrLeaseInvalid},
		{name: "cross-account canvas", mutate: func(_ *task.ExecutionLease, _ *task.ResultEnvelope, r *fakeSinkRepository) {
			r.canvas.UserID = "user-b"
		}, want: ErrLeaseMismatch},
		{name: "inactive owner", mutate: func(_ *task.ExecutionLease, _ *task.ResultEnvelope, r *fakeSinkRepository) {
			r.user.Status = model.UserStatusDisabled
		}, want: ErrLeaseMismatch},
		{name: "binding epoch mismatch", mutate: func(_ *task.ExecutionLease, _ *task.ResultEnvelope, r *fakeSinkRepository) {
			r.binding.Epoch = 9
		}, want: ErrLeaseMismatch},
		{name: "grant mismatch", mutate: func(_ *task.ExecutionLease, _ *task.ResultEnvelope, r *fakeSinkRepository) {
			r.binding.GrantID = "other"
		}, want: ErrLeaseMismatch},
		{name: "consumer mismatch", mutate: func(_ *task.ExecutionLease, _ *task.ResultEnvelope, r *fakeSinkRepository) {
			r.binding.ConsumerKind = "ecommerce"
		}, want: ErrLeaseMismatch},
		{name: "expired binding grant", mutate: func(_ *task.ExecutionLease, _ *task.ResultEnvelope, r *fakeSinkRepository) {
			r.binding.GrantExpiresAt = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		}, want: ErrLeaseInvalid},
		{name: "resolution mismatch", mutate: func(_ *task.ExecutionLease, e *task.ResultEnvelope, _ *fakeSinkRepository) {
			e.ResolutionVersion = 99
		}, want: ErrResolutionMismatch},
		{name: "wrong consumer", mutate: func(_ *task.ExecutionLease, e *task.ResultEnvelope, _ *fakeSinkRepository) {
			e.Consumer = "ecommerce"
		}, want: ErrEnvelopeMismatch},
		{name: "wrong target", mutate: func(l *task.ExecutionLease, e *task.ResultEnvelope, _ *fakeSinkRepository) {
			e.Result.Target = identity.ResourceRef{Kind: KindCanvas, ID: "canvas-b"}
			l.Target = identity.ResourceRef{Kind: KindCanvas, ID: "canvas-a"}
		}, want: ErrEnvelopeMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sink, materializer, repo, lease, envelope, _ := canvasSinkFixture()
			tc.mutate(&lease, &envelope, repo)
			if err := sink.Deliver(context.Background(), lease, envelope); !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if materializer.calls != 0 {
				t.Fatalf("materializer called %d times after rejection", materializer.calls)
			}
		})
	}
}

func TestCanvasSinkRegisterRejectsDuplicates(t *testing.T) {
	sink, _, _, _, _, _ := canvasSinkFixture()
	router := task.NewSinkRouter()
	if err := sink.Register(router); err != nil {
		t.Fatal(err)
	}
	if err := sink.Register(router); !errors.Is(err, task.ErrSinkAlreadyRegistered) {
		t.Fatalf("duplicate register error = %v", err)
	}
}
