package bootstrap

import (
	"context"
	"errors"
	"testing"

	"yingce/backend/internal/drama"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func TestDramaJobsRejectsIncompleteWorker(t *testing.T) {
	var typedNil *drama.WorkerAdapter
	for _, worker := range []drama.WorkerPort{
		nil,
		typedNil,
		&drama.WorkerAdapter{},
		drama.NewWorkerAdapter(drama.WorkerOptions{Lifecycle: &platform.Worker{}}),
		drama.NewWorkerAdapter(drama.WorkerOptions{Lifecycle: &platform.Worker{}, Dispatch: func() {}}),
	} {
		if err := validateDramaJobsWorker(worker); !errors.Is(err, drama.ErrTaskControlUnavailable) {
			t.Fatalf("incomplete worker accepted: %T, error=%v", worker, err)
		}
	}
}

func TestDramaJobsRejectsMissingDependenciesBeforeCommit(t *testing.T) {
	svc, db, _ := newDramaExportTestService(t)
	options := dramaExportTestJobOptions(svc, repository.New(db))
	var typedNilWorker *drama.WorkerAdapter
	var typedNilCoordinator *platform.Coordinator
	for _, test := range []struct {
		name   string
		remove func(*dramaJobsOptions)
	}{
		{"service", func(o *dramaJobsOptions) { o.Service = nil }},
		{"repository", func(o *dramaJobsOptions) { o.Repository = nil }},
		{"worker", func(o *dramaJobsOptions) { o.Worker = nil }},
		{"typed nil worker", func(o *dramaJobsOptions) { o.Worker = typedNilWorker }},
		{"empty worker adapter", func(o *dramaJobsOptions) { o.Worker = &drama.WorkerAdapter{} }},
		{"coordinator", func(o *dramaJobsOptions) { o.Coordinator = typedNilCoordinator }},
		{"ffmpeg callback", func(o *dramaJobsOptions) { o.FFmpegBinary = nil }},
		{"probe callback", func(o *dramaJobsOptions) { o.ProbeAudio = nil }},
		{"voice callback", func(o *dramaJobsOptions) { o.ResolveVoiceProfile = nil }},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := options
			test.remove(&candidate)
			if _, err := newDramaJobsHost(candidate); !errors.Is(err, drama.ErrTaskControlUnavailable) {
				t.Fatalf("missing dependency accepted: %v", err)
			}
			if _, err := drama.NewJobTasks(drama.JobTasksOptions{}); !errors.Is(err, drama.ErrTaskControlUnavailable) {
				t.Fatalf("incomplete job task service accepted: %v", err)
			}
		})
	}
	analytics := svc.AnalyticsApplication
	svc.AnalyticsApplication = nil
	if _, err := newDramaJobsHost(options); !errors.Is(err, drama.ErrTaskControlUnavailable) {
		t.Fatalf("missing analytics accepted: %v", err)
	}
	svc.AnalyticsApplication = analytics
	resources := svc.ResourceService
	svc.ResourceService = nil
	if _, err := newDramaJobsHost(options); !errors.Is(err, drama.ErrTaskControlUnavailable) {
		t.Fatalf("missing resources accepted: %v", err)
	}
	svc.ResourceService = resources
	var count int64
	if err := db.Model(&model.Task{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("unavailable host persisted %d tasks", count)
	}
}

func TestDramaJobsNilHostFailsClosed(t *testing.T) {
	var host *dramaJobsHost
	if err := host.Ports().Validate(); !errors.Is(err, drama.ErrTaskControlUnavailable) {
		t.Fatal(err)
	}
}

func TestDramaJobsTailRejectsStoppedLifecycleWithoutLeakingSlot(t *testing.T) {
	svc, db, _ := newDramaExportTestService(t)
	host, err := newDramaJobsHost(dramaExportTestJobOptions(svc, repository.New(db)))
	if err != nil {
		t.Fatal(err)
	}
	tails, ok := host.Ports().Tails.(*drama.TailWorker)
	if !ok {
		t.Fatalf("tail port type = %T", host.Ports().Tails)
	}
	work := func() error { t.Fatal("stopped lifecycle executed tail work"); return nil }
	if tails.StartTail("not-started", work) {
		t.Fatal("worker accepted task before Start")
	}
	if tails.RunningCount() != 0 {
		t.Fatal("rejected task leaked a running slot")
	}
	worker := svc.Process.Worker()
	worker.Start()
	t.Cleanup(func() {
		if err := worker.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	worker.BeginDrain()
	if tails.StartTail("draining", work) {
		t.Fatal("draining worker accepted tail task")
	}
	if tails.RunningCount() != 0 {
		t.Fatal("draining task leaked a running slot")
	}
}
