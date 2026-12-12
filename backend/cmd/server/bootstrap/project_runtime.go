package bootstrap

import (
	"sync"

	projectadapters "yingce/backend/internal/project/adapters"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
)

func newProjectRuntime(repo *repository.Repository, svc *Host, characterLocker sync.Locker) (*projectapp.Runtime, error) {
	if repo == nil || svc == nil {
		return nil, projectapp.ErrUnavailable
	}
	return projectadapters.NewRuntime(repo, projectadapters.RuntimeOptions{
		TasksFunc:       func() projectadapters.TaskSummaryOwner { return svc.TaskApplication },
		Decrypt:         svc.SettingsSecrets.DecryptTaskInputJSON,
		DramaBudgetFunc: func() projectadapters.DramaBudgetOwner { return svc.DramaApplication },
		CharacterLocker: characterLocker,
		Root:            svc.HostRepository(),
		RepairFunc:      func() projectadapters.ResourceRepairOwner { return svc.ResourceService },
	})
}

// The transaction store changes; the process-wide host authorities remain shared.
func newProjectWriterForStore(svc *Host, characterLocker sync.Locker) func(*repository.Repository) (*projectapp.Runtime, error) {
	if svc == nil {
		return func(*repository.Repository) (*projectapp.Runtime, error) {
			return nil, projectapp.ErrUnavailable
		}
	}
	return projectadapters.WriterForStore(projectadapters.RuntimeOptions{
		TasksFunc:       func() projectadapters.TaskSummaryOwner { return svc.TaskApplication },
		Decrypt:         svc.SettingsSecrets.DecryptTaskInputJSON,
		DramaBudgetFunc: func() projectadapters.DramaBudgetOwner { return svc.DramaApplication },
		CharacterLocker: characterLocker,
		Root:            svc.HostRepository(),
		RepairFunc:      func() projectadapters.ResourceRepairOwner { return svc.ResourceService },
	})
}
