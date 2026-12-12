package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	libraryapp "yingce/backend/internal/assets/library/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
	diagnosticpersist "yingce/backend/internal/observability/persistence"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	shortplaypersist "yingce/backend/internal/shortplay/persistence"
	taskmod "yingce/backend/internal/task"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
)

// supportWorker is the worker lifecycle the support runtime starts on; the
// platform worker is passed in without being imported by this composition.
type supportWorker interface {
	GoLoop(func(context.Context)) bool
	IsDraining() bool
}

// supportHost is the union of the consumer interfaces the support runtime
// consumes; the same host owner satisfies all three.
type supportHost interface {
	shortplay.Host
	shortplayadapter.AdmissionHost
	observability.BrandSource
}

type supportRuntime struct {
	Shortplay   *shortplay.Service
	Diagnostics *observability.DiagnosticService
}

func newSupportRuntime(repo *repository.Repository, cmds *commands.Service, worker supportWorker, host supportHost) (*supportRuntime, error) {
	if repo == nil || cmds == nil || worker == nil || host == nil {
		return nil, errors.New("support runtime: repository, canvas commands, worker and host are required")
	}
	runtime := shortplay.NewRuntimeAdapter(shortplay.RuntimeOptions{
		Canvas: shortplaypersist.Canvas{Commands: cmds, Repository: repo},
		Host:   host,
		Submit: func(userID, shortplayID string, req shortplay.TaskRequest, effect shortplay.TaskCreatedEffect) (*model.Task, error) {
			raw, err := json.Marshal(req)
			if err != nil {
				return nil, err
			}
			return (shortplayadapter.Admission{Host: host}).Submit(userID, shortplayID, raw, func(tx shortplayadapter.CreationTxPort, task *model.Task) error {
				return effect(tx, task)
			})
		},
		RunLoop:  func(fn func(context.Context)) { worker.GoLoop(fn) },
		Draining: worker.IsDraining,
	})
	plays, err := shortplay.NewService(shortplay.ServiceOptions{Store: shortplaypersist.Store{Repository: repo}, Runtime: runtime})
	if err != nil {
		return nil, err
	}
	diagnostics, err := observability.NewDiagnosticService(observability.DiagnosticOptions{Store: diagnosticpersist.Store{Repository: repo}, Brand: observability.BrandAdapter{Source: host}})
	if err != nil {
		return nil, err
	}
	return &supportRuntime{Shortplay: plays, Diagnostics: diagnostics}, nil
}

// shortplayResultApplier keeps the task runtime's existing owner binding. The
// lease shape is validated here because internal/shortplay cannot import task;
// the domain-level validation and write live in shortplay.ResultApplier.
type shortplayResultApplier struct{ domain *shortplay.Service }

func (a shortplayResultApplier) ApplyTaskResult(ctx context.Context, lease taskmod.ExecutionLease) error {
	if lease.Target.Kind != shortplayadapter.KindShortplay || strings.TrimSpace(lease.Target.ID) == "" {
		return errors.New("shortplay applier: execution lease target is not a shortplay work")
	}
	return shortplay.ResultApplier{Service: a.domain}.ApplyTaskResult(ctx, lease.Target.ID, lease.Owner.ID, string(lease.TaskID))
}

// composeSupportRuntime runs after project/channel composition and before routes.
// Build both owners before publishing either; retries retain installed instances.
func composeSupportRuntime(repo *repository.Repository, svc *Host, dataDir string) error {
	if repo == nil || svc == nil || svc.HostRepository() != repo {
		return fmt.Errorf("support bootstrap: %w", libraryapp.ErrUnavailable)
	}
	if svc.ProjectRuntime == nil {
		return fmt.Errorf("support project dependency: %w", libraryapp.ErrUnavailable)
	}
	if svc.ChannelRuntime == nil || svc.ChannelRuntime.Legacy == nil {
		return fmt.Errorf("support channel dependency: %w", channeladmin.ErrRuntimeUnavailable)
	}
	library := svc.LibraryApplication
	if library == nil {
		var err error
		library, err = newLibraryRuntime(repo, svc)
		if err != nil {
			return fmt.Errorf("asset library bootstrap: %w", err)
		}
	}
	catalog := svc.ProviderCatalogApplication
	if catalog == nil {
		var err error
		catalog, err = newProviderCatalog(repo, svc.ChannelRuntime, dataDir)
		if err != nil {
			return fmt.Errorf("provider catalog bootstrap: %w", err)
		}
	}
	svc.LibraryApplication, svc.ProviderCatalogApplication = library, catalog
	return nil
}
