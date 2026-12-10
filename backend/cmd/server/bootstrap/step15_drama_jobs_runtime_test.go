package bootstrap

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"yingce/backend/internal/drama"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func TestDramaJobsRejectsIncompleteWorker(t *testing.T) {
	var typedNil *dramaWorker
	for _, worker := range []drama.WorkerPort{
		nil,
		typedNil,
		&dramaWorker{},
		&dramaWorker{worker: &platform.Worker{}, wake: make(chan struct{}, 1)},
		&dramaWorker{worker: &platform.Worker{}, dispatch: func() {}},
	} {
		if err := validateDramaJobsWorker(worker); !errors.Is(err, drama.ErrTaskControlUnavailable) {
			t.Fatalf("incomplete worker accepted: %T, error=%v", worker, err)
		}
	}
}

func TestDramaJobsRejectsMissingDependenciesBeforeCommit(t *testing.T) {
	svc, db, _ := newDramaExportTestService(t)
	options := dramaExportTestJobOptions(svc, repository.New(db))
	var typedNilWorker *dramaWorker
	var typedNilCoordinator *platform.Coordinator
	for _, test := range []struct {
		name   string
		remove func(*dramaJobsOptions)
	}{
		{"service", func(o *dramaJobsOptions) { o.Service = nil }},
		{"repository", func(o *dramaJobsOptions) { o.Repository = nil }},
		{"worker", func(o *dramaJobsOptions) { o.Worker = nil }},
		{"typed nil worker", func(o *dramaJobsOptions) { o.Worker = typedNilWorker }},
		{"empty worker adapter", func(o *dramaJobsOptions) { o.Worker = &dramaWorker{} }},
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
			host := &dramaJobsHost{options: candidate, coordinator: candidate.Coordinator}
			assertDramaJobCommitUnavailable(t, host)
		})
	}
	analytics := svc.AnalyticsApplication
	svc.AnalyticsApplication = nil
	if _, err := newDramaJobsHost(options); !errors.Is(err, drama.ErrTaskControlUnavailable) {
		t.Fatalf("missing analytics accepted: %v", err)
	}
	assertDramaJobCommitUnavailable(t, &dramaJobsHost{options: options, coordinator: options.Coordinator})
	svc.AnalyticsApplication = analytics
	resources := svc.ResourceService
	svc.ResourceService = nil
	if _, err := newDramaJobsHost(options); !errors.Is(err, drama.ErrTaskControlUnavailable) {
		t.Fatalf("missing resources accepted: %v", err)
	}
	assertDramaJobCommitUnavailable(t, &dramaJobsHost{options: options, coordinator: options.Coordinator})
	svc.ResourceService = resources
	var count int64
	if err := db.Model(&model.Task{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("unavailable host persisted %d tasks", count)
	}
}

func assertDramaJobCommitUnavailable(t *testing.T, host *dramaJobsHost) {
	t.Helper()
	job := &model.DramaJob{ID: "unavailable-job", ProjectID: "project", Status: model.DramaJobQueued}
	row := &model.Task{ID: "unavailable-task", UserID: "owner", ProjectID: "project"}
	beforeJob, beforeRow := *job, *row
	result, err := host.CommitJobTask(job, row, nil)
	if result != nil || !errors.Is(err, drama.ErrTaskControlUnavailable) {
		t.Fatalf("commit result=%v, error=%v", result, err)
	}
	if !reflect.DeepEqual(*job, beforeJob) || !reflect.DeepEqual(*row, beforeRow) {
		t.Fatal("rejected commit modified input records")
	}
	if host.StartTail("resource", func() error { t.Fatal("unavailable host started work"); return nil }) {
		t.Fatal("unavailable host accepted tail work")
	}
}

func TestDramaJobsNilHostFailsClosed(t *testing.T) {
	var host *dramaJobsHost
	assertDramaJobCommitUnavailable(t, host)
	if _, _, err := host.OpenResource("owner", "resource"); !errors.Is(err, drama.ErrTaskControlUnavailable) {
		t.Fatal(err)
	}
}

func TestDramaJobsTailRejectsStoppedLifecycleWithoutLeakingSlot(t *testing.T) {
	svc, db, _ := newDramaExportTestService(t)
	host, err := newDramaJobsHost(dramaExportTestJobOptions(svc, repository.New(db)))
	if err != nil {
		t.Fatal(err)
	}
	work := func() error { t.Fatal("stopped lifecycle executed tail work"); return nil }
	if host.StartTail("not-started", work) {
		t.Fatal("worker accepted task before Start")
	}
	if len(host.tails.running) != 0 {
		t.Fatal("rejected task leaked a running slot")
	}
	worker := svc.WorkerRuntime()
	worker.Start()
	t.Cleanup(func() {
		if err := worker.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	worker.BeginDrain()
	if host.StartTail("draining", work) {
		t.Fatal("draining worker accepted tail task")
	}
	if len(host.tails.running) != 0 {
		t.Fatal("draining task leaked a running slot")
	}
}
