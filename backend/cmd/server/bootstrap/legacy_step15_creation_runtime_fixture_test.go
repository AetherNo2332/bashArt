package bootstrap

import (
	"context"
	"errors"
	"time"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

type legacyFixtureStep15GenerationStore struct{ *repository.Repository }

func (s legacyFixtureStep15GenerationStore) PlatformSubmissionForTask(user, id string) (*model.PlatformSubmission, error) {
	v, e := s.Repository.PlatformSubmissionForTask(user, id)
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, cp.ErrReferenceNotFound
	}
	return v, legacyFixtureStep15CreationError(e)
}

type legacyFixtureStep15GenerationSlot struct{ cp.GenerationGateway }
type legacyFixtureStep15CreationRuntime struct {
	Platform *cp.Service
	Gateway  *cpapp.GenerationRuntime
	Run      *cpapp.Application
	start    func()
}

func legacyFixtureNewStep15CreationRuntime(repo *repository.Repository, svc *Host, run *cpapp.Application) (*legacyFixtureStep15CreationRuntime, error) {
	if repo == nil || svc == nil || run == nil {
		return nil, cpapp.ErrApplicationUnavailable
	}
	slot := &legacyFixtureStep15GenerationSlot{}
	core := cp.NewService(legacyFixturePlatformSubmissions{repo, svc}, legacyFixturePlatformTasks{repo, svc}, legacyFixturePlatformEventStore{repo, svc}, legacyFixturePlatformControl{repo, svc}, legacyFixturePlatformAccounts{repo, svc}, slot)
	ports := legacyFixtureStep16CreationTasks{svc: svc}
	gen, e := cpapp.NewGenerationRuntime(cpapp.GenerationOptions{Store: legacyFixtureStep15GenerationStore{repo}, Prepare: ports, Commit: ports, Catalog: legacyFixtureStep16CreationCatalog{svc}, References: cp.NewReferenceService(legacyFixtureStep15PlatformResources{repo}), Secrets: svc, Core: core, Workbench: legacyFixtureStep15Workbench{svc, repo}})
	if e != nil {
		return nil, e
	}
	slot.GenerationGateway = gen
	svc.CreationCatalog = legacyFixtureStep16CreationCatalog{svc}
	start := func() {
		svc.Process.Worker().GoLoop(func(ctx context.Context) {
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
	return &legacyFixtureStep15CreationRuntime{Platform: core, Gateway: gen, Run: run, start: start}, nil
}
func (r *legacyFixtureStep15CreationRuntime) StartWorkers() {
	if r != nil && r.start != nil {
		r.start()
	}
}
