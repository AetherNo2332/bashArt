package bootstrap

import (
	"errors"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/skills"
)

// Install content runtimes after model, resources and their host authorities.
func composeContentRuntimes(repo *repository.Repository, svc *Host, dataDir string) error {
	if svc == nil || svc.CanvasService == nil || svc.ResourceService == nil || svc.StorageApplication == nil {
		return errors.New("content dependencies unavailable")
	}
	runApp, err := newCreationApplication(repo, svc, svc.CanvasService.ValidateCanvasMediaAssets)
	if err != nil {
		return err
	}
	creation, err := newCreationRuntime(repo, svc, runApp)
	if err != nil {
		return err
	}
	svc.CreationApplication, svc.CreationGeneration, svc.CreationPlatformRuntime = creation.Run, creation.Gateway, creation.Platform
	if svc.ProjectRuntime == nil {
		return errors.New("project runtime unavailable")
	}
	dramaRuntime, err := newDramaRuntime(dramaOptions{Service: svc, Repository: repo, Coordinator: svc.PlatformCoordinator(), Generation: creation.Gateway, Skills: skills.New(repo, dataDir, nil), Jobs: dramaJobsOptions{FFmpegBinary: service.RenderFFmpegBinary, ProbeAudio: service.ProbeHasAudioStream, ResolveVoiceProfile: svc.ProjectRuntime.ResolveVoiceProfile}})
	if err != nil {
		return err
	}
	svc.DramaApplication = dramaRuntime
	svc.AddDomainWorkerStarters(creation.StartWorkers, dramaRuntime.Start)
	return nil
}
