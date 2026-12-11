package bootstrap

import (
	"context"
	"yingce/backend/internal/model"
	projectadapters "yingce/backend/internal/project/adapters"
	projectapp "yingce/backend/internal/project/application"
	projectstore "yingce/backend/internal/project/store"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

func composeProjectRuntime(store projectapp.Store, ports projectapp.Host) (*projectapp.Runtime, error) {
	if store == nil || ports == nil {
		return nil, projectapp.ErrUnavailable
	}
	return projectapp.NewRuntime(store, ports)
}

func newProjectRuntime(repo *repository.Repository, svc *Host) (*projectapp.Runtime, error) {
	if repo == nil || svc == nil {
		return nil, projectapp.ErrUnavailable
	}
	options := projectadapters.Options{
		Origin: repo,
		Tasks: func(userID string, query projectapp.TaskQuery) ([]taskmod.Summary, error) {
			return projectadapters.TaskSummaries(svc.TaskApplication, userID, query)
		},
		Decrypt: svc.SettingsSecrets.DecryptTaskInputJSON,
		EnsureDramaBudget: func(projectID string) error {
			return projectadapters.EnsureDramaBudget(svc.DramaApplication, projectID)
		},
		CharacterLocker: svc.ProjectCharacterTaskLocker(),
		Repair: func(ctx context.Context, resource *model.Resource) bool {
			return projectadapters.RepairResource(svc.ResourceService, ctx, resource)
		},
	}
	// Project logs keep the process-wide root repository; the scoped repository
	// only owns project transactions.
	if root := svc.HostRepository(); root != nil {
		options.LogPorts = taskapp.ProjectLogPorts{
			Task:   root.Task,
			Append: func(row *model.TaskLog) error { return root.Create(row) },
		}
	}
	host := projectadapters.New(options)
	return composeProjectRuntime(projectstore.New(repo), host)
}

// The transaction store changes; the process-wide host authorities remain shared.
func newProjectWriterForStore(svc *Host) func(*repository.Repository) (*projectapp.Runtime, error) {
	return func(scoped *repository.Repository) (*projectapp.Runtime, error) {
		return newProjectRuntime(scoped, svc)
	}
}
