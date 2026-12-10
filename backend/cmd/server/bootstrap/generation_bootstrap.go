package bootstrap

import (
	"context"
	"net/http"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

type lateWorkflowTransport struct {
	get func() *generationRuntime
}

func (p lateWorkflowTransport) Do(ctx context.Context, req *http.Request) ([]byte, string, error) {
	if p.get == nil || p.get() == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	return p.get().Transport().Do(ctx, req)
}

func (p lateWorkflowTransport) DownloadExternal(ctx context.Context, config generation.Config, url string) ([]byte, string, error) {
	if p.get == nil || p.get() == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	return p.get().Transport().DownloadExternal(ctx, config, url)
}

// composeGenerationExecution constructs each execution authority exactly once. Task
// core is installed afterwards; lifecycle callbacks resolve it on invocation.
func composeGenerationExecution(repo *repository.Repository, svc *Host, dataDir string) error {
	if repo == nil || svc == nil || svc.PluginApplication == nil || svc.StorageApplication == nil {
		return generation.ErrExecutionUnavailable
	}
	var execution *generationRuntime
	get := func() *generationRuntime { return execution }
	gemini, err := newGeminiCache(repo, svc.PlatformCoordinator())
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
	runner := newGenerationTextRunner(get, svc.AgentTextHooks(), cachedLate)
	workflow, err := newWorkflowRuntime(repo, svc, svc.PluginApplication, lateWorkflowTransport{get}, defaultVideoPollPolicy)
	if err != nil {
		return err
	}
	media, fallback, err := newTaskMediaRuntime(taskMediaOptions{
		DataDir: dataDir, Service: svc, Repository: repo, Ingestor: svc.MediaIngestor,
		Lifecycle:     step16MediaLifecycle{Runtime: func() *taskapp.Runtime { return svc.TaskApplication }},
		ResolveConfig: mediaResolveConfig(get), PrepareVideoQuery: mediaPrepareVideoQuery(get),
		HydrateProviderRequestID: func(t *model.Task) { taskmod.HydrateProviderRequestID(repo, t) },
	})
	if err != nil {
		return err
	}
	execution, err = newGenerationRuntime(svc, runner, media, workflow)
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
