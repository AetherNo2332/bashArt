package bootstrap

import (
	"context"
	"encoding/json"
	"time"

	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	cpstore "yingce/backend/internal/creationplatform/store"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

type generationSlot struct{ cp.GenerationGateway }
type creationRuntime struct {
	Platform *cp.Service
	Gateway  *cpapp.GenerationRuntime
	Run      *cpapp.Application
	start    func()
}

func newCreationRuntime(repo *repository.Repository, svc *Host, run *cpapp.Application) (*creationRuntime, error) {
	if repo == nil || svc == nil || run == nil {
		return nil, cpapp.ErrApplicationUnavailable
	}
	control, err := cpstore.NewControl(svc)
	if err != nil {
		return nil, err
	}
	slot := &generationSlot{}
	core := cp.NewService(
		cpstore.NewSubmissions(repo), cpstore.NewTasks(repo), cpstore.NewEvents(repo),
		control, cpstore.NewAccounts(repo), slot,
	)
	taskPorts := creationTasks{svc: svc, Runtime: func() *taskapp.Runtime { return svc.TaskApplication }}
	catalog, err := cpapp.NewModelCatalog(cpapp.ModelCatalogSource{
		UserAccess: func(userID string) (*logicalmodel.Access, error) {
			if svc.ModelAccessPort == nil {
				return nil, cpapp.ErrApplicationUnavailable
			}
			return svc.ModelUserAccess(userID)
		},
		SystemChannelCatalogStateRaw: func(access *logicalmodel.Access, intent json.RawMessage) (json.RawMessage, error) {
			if svc.ModelRuntime == nil {
				return nil, cpapp.ErrApplicationUnavailable
			}
			return svc.ModelRuntime.PublicSystemChannelCatalogStateRaw(access, intent)
		},
		LogicalModelsStateRaw: func(access *logicalmodel.Access, intent json.RawMessage) (json.RawMessage, error) {
			if svc.ModelRuntime == nil {
				return nil, cpapp.ErrApplicationUnavailable
			}
			return svc.ModelRuntime.PublicLogicalModelsStateRaw(access, intent)
		},
		FeatureEnabled: func(feature string) (bool, error) {
			return svc.Platform().FeatureEnabled(feature)
		},
	})
	if err != nil {
		return nil, err
	}
	workbench, err := cpapp.NewWorkbench(cpapp.WorkbenchOptions{
		Repository: repo,
		Ecommerce:  func() cpapp.EcommerceGate { return svc.EcommerceAgentRuntime },
		Tasks:      func() cpapp.TaskSummaryOwner { return svc.TaskApplication },
	})
	if err != nil {
		return nil, err
	}
	gen, err := cpapp.NewGenerationRuntime(cpapp.GenerationOptions{
		Store: cpstore.NewGeneration(repo), Prepare: taskPorts, Commit: taskPorts, Catalog: catalog,
		References: cp.NewReferenceService(cpstore.NewResources(repo)), Secrets: svc, Core: core, Workbench: workbench,
	})
	if err != nil {
		return nil, err
	}
	slot.GenerationGateway = gen
	svc.CreationCatalog = catalog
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
	return &creationRuntime{Platform: core, Gateway: gen, Run: run, start: start}, nil
}

func (r *creationRuntime) StartWorkers() {
	if r != nil && r.start != nil {
		r.start()
	}
}
