package main

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"time"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
)

type step15GenerationStore struct{ *repository.Repository }

func (s step15GenerationStore) PlatformSubmissionForTask(user, id string) (*model.PlatformSubmission, error) {
	v, e := s.Repository.PlatformSubmissionForTask(user, id)
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, cp.ErrReferenceNotFound
	}
	return v, step15CreationError(e)
}

type step15GenerationSlot struct{ cp.GenerationGateway }
type step15CreationRuntime struct {
	Platform *cp.Service
	Gateway  *cpapp.GenerationRuntime
	Run      *cpapp.Application
	start    func()
}

func newStep15CreationRuntime(repo *repository.Repository, svc *service.Service, run *cpapp.Application) (*step15CreationRuntime, error) {
	if repo == nil || svc == nil || run == nil {
		return nil, cpapp.ErrApplicationUnavailable
	}
	slot := &step15GenerationSlot{}
	core := cp.NewService(platformSubmissions{repo, svc}, platformTasks{repo, svc}, platformEventStore{repo, svc}, platformControl{repo, svc}, platformAccounts{repo, svc}, slot)
	taskPorts := step16CreationTasks{svc: svc, Runtime: func() *taskapp.Runtime { return svc.TaskApplication }}
	gen, e := cpapp.NewGenerationRuntime(cpapp.GenerationOptions{Store: step15GenerationStore{repo}, Prepare: taskPorts, Commit: taskPorts, Catalog: step16CreationCatalog{svc}, References: cp.NewReferenceService(step15PlatformResources{repo}), Secrets: svc, Core: core, Workbench: step15Workbench{svc, repo}})
	if e != nil {
		return nil, e
	}
	slot.GenerationGateway = gen
	svc.CreationCatalog = step16CreationCatalog{svc}
	start := func() {
		svc.WorkerRuntime().GoLoop(func(ctx context.Context) {
			ticker := time.NewTicker(time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					_, _ = repo.PrunePlatformTaskEvents(time.Now().Add(-cp.EventRetention))
				}
			}
		})
	}
	return &step15CreationRuntime{Platform: core, Gateway: gen, Run: run, start: start}, nil
}
func (r *step15CreationRuntime) StartWorkers() {
	if r != nil && r.start != nil {
		r.start()
	}
}
