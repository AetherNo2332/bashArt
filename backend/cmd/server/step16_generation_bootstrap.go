package main

import (
	"context"
	"net/http"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

type step16LateWorkflowTransport struct {
	get func() *step16GenerationRuntime
}

func (p step16LateWorkflowTransport) Do(ctx context.Context, req *http.Request) ([]byte, string, error) {
	if p.get == nil || p.get() == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	return p.get().Transport().Do(ctx, req)
}

func (p step16LateWorkflowTransport) DownloadExternal(ctx context.Context, config generation.Config, url string) ([]byte, string, error) {
	if p.get == nil || p.get() == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	return p.get().Transport().DownloadExternal(ctx, config, url)
}

// prepareStep16Execution constructs each execution authority exactly once. Task
// core is installed afterwards; lifecycle callbacks resolve it on invocation.
func prepareStep16Execution(repo *repository.Repository, svc *service.Service, dataDir string) error {
	if repo == nil || svc == nil || svc.PluginApplication == nil || svc.StorageApplication == nil {
		return generation.ErrExecutionUnavailable
	}
	var execution *step16GenerationRuntime
	get := func() *step16GenerationRuntime { return execution }
	gemini, err := newStep16GeminiCache(repo, svc.PlatformCoordinator())
	if err != nil {
		return err
	}
	var cached func(context.Context, generation.Input, protocol.RequestSpec) ([]byte, error)
	cachedLate := func(ctx context.Context, input generation.Input, spec protocol.RequestSpec) ([]byte, error) {
		if cached == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		return cached(ctx, input, spec)
	}
	runner := newStep16GenerationTextRunner(get, svc.AgentTextHooks(), cachedLate)
	workflow, err := newStep16WorkflowRuntime(repo, svc, svc.PluginApplication, step16LateWorkflowTransport{get}, defaultVideoPollPolicy)
	if err != nil {
		return err
	}
	media, fallback, err := newStep16TaskMediaRuntime(step16TaskMediaOptions{
		DataDir: dataDir, Service: svc, Repository: repo, Ingestor: svc.MediaIngestor,
		Lifecycle:     step16MediaLifecycle{Runtime: func() *taskapp.Runtime { return svc.TaskApplication }},
		ResolveConfig: step16MediaResolveConfig(get), PrepareVideoQuery: step16MediaPrepareVideoQuery(get),
		HydrateProviderRequestID: func(t *model.Task) { taskmod.HydrateProviderRequestID(repo, t) },
	})
	if err != nil {
		return err
	}
	execution, err = newStep16GenerationRuntime(svc, runner, media, workflow)
	if err != nil {
		return err
	}
	cached = newStep16GeminiExecution(gemini, execution.Transport(), execution.Engine())
	svc.TaskMediaRuntime = media
	svc.GeneratedMediaFallback = fallback
	svc.GenerationExecution = execution
	svc.WorkflowApplication = workflow
	return nil
}
