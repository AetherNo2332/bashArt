package main

import (
	"errors"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/skills"
)

// Install content runtimes after model, resources and their host authorities.
func prepareStep15ContentRuntimes(repo *repository.Repository, svc *service.Service, dataDir string) error {
	if svc == nil || svc.Canvas() == nil || svc.ResourceService == nil || svc.StorageApplication == nil {
		return errors.New("content dependencies unavailable")
	}
	runApp, err := newStep15CreationApplication(repo, svc, svc.Canvas().ValidateCanvasMediaAssets)
	if err != nil {
		return err
	}
	creation, err := newStep15CreationRuntime(repo, svc, runApp)
	if err != nil {
		return err
	}
	svc.CreationApplication, svc.CreationGeneration, svc.CreationPlatformRuntime = creation.Run, creation.Gateway, creation.Platform
	if svc.ProjectRuntime == nil {
		return errors.New("project runtime unavailable")
	}
	dramaRuntime, err := newStep15DramaRuntime(step15DramaOptions{Service: svc, Repository: repo, Coordinator: svc.PlatformCoordinator(), Generation: creation.Gateway, Skills: skills.New(repo, dataDir, nil), Jobs: dramaJobsOptions{FFmpegBinary: service.RenderFFmpegBinary, ProbeAudio: service.ProbeHasAudioStream, ResolveVoiceProfile: svc.ProjectRuntime.ResolveVoiceProfile}})
	if err != nil {
		return err
	}
	svc.DramaApplication = dramaRuntime
	svc.AddDomainWorkerStarters(creation.StartWorkers, dramaRuntime.Start)
	return nil
}
