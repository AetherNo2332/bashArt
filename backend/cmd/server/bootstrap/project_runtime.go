package bootstrap

import (
	projectadapters "yingce/backend/internal/project/adapters"
	projectapp "yingce/backend/internal/project/application"
	projectstore "yingce/backend/internal/project/store"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskmod "yingce/backend/internal/task"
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
	host := projectadapters.New(projectadapters.Options{
		Origin: repo,
		Tasks: func(userID string, query projectapp.TaskQuery) ([]taskmod.Summary, error) {
			return svc.TasksWithOptions(userID, service.TaskListOptions{Limit: query.Limit, ProjectID: query.ProjectID, ActiveOnly: query.ActiveOnly, WorkbenchKind: query.WorkbenchKind})
		},
		Decrypt:           svc.ProjectDecryptTaskInputJSON,
		EnsureDramaBudget: svc.ProjectEnsureDramaCanvasBudget,
		CharacterLocker:   svc.ProjectCharacterTaskLocker(),
		Log:               svc.ProjectLog,
		Repair:            svc.RepairResourceDimensions,
	})
	return composeProjectRuntime(projectstore.New(repo), host)
}

// The transaction store changes; the process-wide host authorities remain shared.
func newProjectWriterForStore(svc *Host) func(*repository.Repository) (*projectapp.Runtime, error) {
	return func(scoped *repository.Repository) (*projectapp.Runtime, error) {
		return newProjectRuntime(scoped, svc)
	}
}
