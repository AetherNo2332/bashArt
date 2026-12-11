package bootstrap

import (
	resourceapi "yingce/backend/internal/assets/resource"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/transport"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/generationstore"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	workflowapp "yingce/backend/internal/tools/workflow/application"
)

// composeGenerationExecution constructs each execution authority exactly once
// and returns typed values. The caller publishes them on Host, so composition
// constructors never mutate shared fields. Task core is installed afterwards;
// lifecycle callbacks resolve it on invocation.
func composeGenerationExecution(repo *repository.Repository, svc *Host, dataDir string) (*generationRuntime, *taskapp.MediaRuntime, *resourceapi.GeneratedFallback, *workflowapp.Runtime, error) {
	if repo == nil || svc == nil || svc.PluginApplication == nil || svc.StorageApplication == nil {
		return nil, nil, nil, nil, generation.ErrExecutionUnavailable
	}
	if svc.HostRepository() == nil || svc.Platform() == nil || svc.PlatformCoordinator() == nil || svc.ArkRuntime == nil || svc.MediaIngestor == nil || svc.ChannelRuntime == nil || svc.ResourceService == nil {
		return nil, nil, nil, nil, generation.ErrExecutionUnavailable
	}
	store := generationstore.New(repo, svc.ChannelRuntime, svc.ResourceService, func() (int64, error) {
		policy, err := svc.Platform().RuntimePolicy()
		return policy.Resource.ResourceUploadMB, err
	})
	if !store.Ready() {
		return nil, nil, nil, nil, generation.ErrExecutionUnavailable
	}
	// Phase one: the single transport/engine pair, built before workflow so the
	// workflow runtime receives the same instance instead of a late lookup.
	execution := &generationRuntime{svc: svc}
	execution.transport = transport.New(&transportEffects{svc: svc})
	execution.transport.Ingestor = svc.MediaIngestor
	execution.resolver = &transport.ConfigResolver{Store: store, Registry: svc.PluginApplication.ProtocolRegistry, Normalize: execution.normalizeCapability}
	execution.hydrator = &transport.MediaHydrator{Store: svc.HostRepository(), Source: store}
	execution.style = &transport.StyleApplication{Store: store}
	execution.engine = generation.NewEngine(execution.generationPorts())
	execution.video = &transport.VideoRuntime{Client: execution.transport, Engine: execution.engine, Policy: defaultVideoPollPolicy}

	gemini, err := newGeminiCache(repo, svc.PlatformCoordinator())
	if err != nil {
		return nil, nil, nil, nil, err
	}
	get := func() *generationRuntime { return execution }
	runner := newGenerationTextRunner(get, svc.AgentTextHooks(), newGeminiExecution(gemini, execution.Transport(), execution.Engine()))
	workflow, err := newWorkflowRuntime(repo, svc.PluginApplication, execution.Transport(), defaultVideoPollPolicy, svc.ProjectLog)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	media, fallback, err := newTaskMediaRuntime(taskMediaOptions{
		DataDir: dataDir, Service: svc, Repository: repo, Ingestor: svc.MediaIngestor,
		Lifecycle:     mediaLifecycle{Runtime: func() *taskapp.Runtime { return svc.TaskApplication }},
		ResolveConfig: mediaResolveConfig(get), PrepareVideoQuery: mediaPrepareVideoQuery(get),
		HydrateProviderRequestID: func(t *model.Task) { taskmod.HydrateProviderRequestID(repo, t) },
	})
	if err != nil {
		return nil, nil, nil, nil, err
	}
	// Phase two: attach text, media and workflow, then build the legacy runtime
	// over the same transport/engine and media authority.
	execution.text, execution.media, execution.workflow = runner, media, workflow
	execution.legacy = execution.legacyMediaRuntime()
	if !execution.ready() {
		return nil, nil, nil, nil, generation.ErrExecutionUnavailable
	}
	return execution, media, fallback, workflow, nil
}
