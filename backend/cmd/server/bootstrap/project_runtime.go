package bootstrap

import (
	projectadapters "yingce/backend/internal/project/adapters"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
)

func newProjectRuntime(repo *repository.Repository, svc *Host) (*projectapp.Runtime, error) {
	if repo == nil || svc == nil {
		return nil, projectapp.ErrUnavailable
	}
	return projectadapters.NewRuntime(repo, projectadapters.RuntimeOptions{
		Tasks:             svc.TaskApplication,
		Decrypt:           svc.SettingsSecrets.DecryptTaskInputJSON,
		EnsureDramaBudget: svc.DramaApplication,
		CharacterLocker:   svc.ProjectCharacterTaskLocker(),
		Root:              svc.HostRepository(),
		Repair:            svc.ResourceService,
	})
}

// The transaction store changes; the process-wide host authorities remain shared.
func newProjectWriterForStore(svc *Host) func(*repository.Repository) (*projectapp.Runtime, error) {
	if svc == nil {
		return func(*repository.Repository) (*projectapp.Runtime, error) {
			return nil, projectapp.ErrUnavailable
		}
	}
	return projectadapters.WriterForStore(projectadapters.RuntimeOptions{
		Tasks:             svc.TaskApplication,
		Decrypt:           svc.SettingsSecrets.DecryptTaskInputJSON,
		EnsureDramaBudget: svc.DramaApplication,
		CharacterLocker:   svc.ProjectCharacterTaskLocker(),
		Root:              svc.HostRepository(),
		Repair:            svc.ResourceService,
	})
}
