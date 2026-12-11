package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"yingce/backend/internal/ark"
	resourceapi "yingce/backend/internal/assets/resource"
	"yingce/backend/internal/channeladmin/adapters"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/legacymedia"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/provider/transport"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/generationstore"
	"yingce/backend/internal/storage"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"
	"yingce/backend/internal/tools"
	workflowtools "yingce/backend/internal/tools/workflow"
	workflowapp "yingce/backend/internal/tools/workflow/application"
)

// generationRuntime is composition only; Engine owns execution policy. It keeps
// the shared service root, the single engine/transport, the text runner and the
// already-constructed media runtime. Resolver, hydrator, style, video and legacy
// views are stateless and built on demand.
type generationRuntime struct {
	svc       *Host
	engine    *generation.Engine
	transport *transport.Client
	text      *text.Runner
	media     *taskapp.MediaRuntime
}

// generationChannelLimiter is the composition-root channel slot port.
type generationChannelLimiter struct{ platform *platform.Service }

func (l generationChannelLimiter) AcquireChannelSlot(ctx context.Context, channelID string) (func(), error) {
	if l.platform == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	timeout := transport.HTTPTimeout + time.Minute
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 {
			timeout = remaining + time.Minute
		}
	}
	slotID := channelID
	if slotID == "" {
		slotID = "custom"
	}
	release, _, err := l.platform.AcquireChannelSlot(ctx, channelID, slotID, timeout)
	return release, err
}

func (l generationChannelLimiter) RecordChannelResult(channelID string, success bool) {
	if l.platform == nil {
		return
	}
	_ = l.platform.RecordChannelResult(context.Background(), channelID, !success)
}

var _ generation.ChannelLimiter = generationChannelLimiter{}

func (r *generationRuntime) Engine() *generation.Engine {
	if r == nil {
		return nil
	}
	return r.engine
}

func (r *generationRuntime) Transport() *transport.Client {
	if r == nil {
		return nil
	}
	return r.transport
}

func (r *generationRuntime) TextRunner() *text.Runner {
	if r == nil {
		return nil
	}
	return r.text
}

func generationRegistry(r *generationRuntime) *protocol.Registry {
	if r == nil || r.svc == nil || r.svc.PluginApplication == nil {
		return nil
	}
	return r.svc.PluginApplication.ProtocolRegistry()
}

func generationStore(r *generationRuntime) generationstore.Store {
	if r == nil || r.svc == nil {
		return generationstore.Store{}
	}
	var uploadLimit func() (int64, error)
	if service := r.svc.Platform(); service != nil {
		uploadLimit = func() (int64, error) {
			policy, err := service.RuntimePolicy()
			return policy.Resource.ResourceUploadMB, err
		}
	}
	return generationstore.New(r.svc.HostRepository(), r.svc.ChannelRuntime, r.svc.ResourceService, uploadLimit)
}

func generationResolver(r *generationRuntime) *transport.ConfigResolver {
	if r == nil {
		return nil
	}
	return &transport.ConfigResolver{Store: generationStore(r), Registry: func() *protocol.Registry { return generationRegistry(r) }, Normalize: func(capability, protocolID, modelName string, input *generation.ModelCapabilityConfig, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
		return generationNormalizeCapability(r, capability, protocolID, modelName, input, registries...)
	}}
}

func generationHydrator(r *generationRuntime) *transport.MediaHydrator {
	if r == nil || r.svc == nil {
		return nil
	}
	return &transport.MediaHydrator{Store: r.svc.HostRepository(), Source: generationStore(r)}
}

func generationStyle(r *generationRuntime) *transport.StyleApplication {
	if r == nil {
		return nil
	}
	return &transport.StyleApplication{Store: generationStore(r)}
}

func generationVideo(r *generationRuntime) *transport.VideoRuntime {
	if r == nil {
		return nil
	}
	return &transport.VideoRuntime{Client: r.transport, Engine: r.engine, Policy: defaultVideoPollPolicy}
}

func (r *generationRuntime) Effects() generation.Effects {
	if !r.ready() {
		return generation.Effects{}
	}
	return generation.Effects{Engine: r.engine, HTTP: r.transport, Transport: r.transport.Effects, Lifecycle: generationLifecycle(r),
		RecoverMedia: func(ctx context.Context, config generation.Config, mode string, refs json.RawMessage) (json.RawMessage, bool, error) {
			raw, err := json.Marshal(config)
			if err != nil {
				return nil, true, err
			}
			return r.media.RecoverProtocolMediaRaw(ctx, raw, mode, refs)
		}}
}

func generationLifecycle(r *generationRuntime) taskapp.GenerationLifecycle {
	return taskapp.GenerationLifecycle{
		RecordTask:            r.RecordProviderTask,
		RecordTerminalFailure: r.RecordTerminalFailure,
		Notify:                r.NotifyPoll,
		RecoverMedia:          r.recoverProtocolMedia,
		PollPolicy:            defaultVideoPollPolicy,
	}
}

func (r *generationRuntime) WithTask(ctx context.Context, t model.Task) context.Context {
	return generation.WithExecution(ctx, r.Metadata(t), r.Effects())
}

func (r *generationRuntime) ResolveConfig(config generation.Config) (generation.Config, error) {
	resolver := generationResolver(r)
	if resolver == nil {
		return generation.Config{}, generation.ErrExecutionUnavailable
	}
	return resolver.ResolveConfig(config)
}

func (r *generationRuntime) Hydrate(user string, input *generation.Input, policy generation.MediaHydrationPolicy) error {
	hydrator := generationHydrator(r)
	if hydrator == nil {
		return generation.ErrExecutionUnavailable
	}
	return hydrator.Hydrate(user, input, policy)
}

func (r *generationRuntime) RunMode(ctx context.Context, input generation.Input) (json.RawMessage, error) {
	if !r.ready() {
		return nil, generation.ErrExecutionUnavailable
	}
	metadata, effects, _ := generation.ExecutionFromContext(ctx)
	if !effects.SuppressTransportEffects {
		ctx = generation.WithExecution(ctx, metadata, r.Effects())
	}
	var result map[string]any
	var err error
	switch input.Mode {
	case "text":
		if r.text == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		result, err = r.text.RunTextTask(ctx, input)
	case "image":
		result, err = r.legacyRuntime().RunImageTask(ctx, input)
	case "video":
		return generationVideo(r).Run(ctx, input)
	case "audio":
		result, err = r.legacyRuntime().RunAudioTask(ctx, input)
	default:
		return nil, fmt.Errorf("不支持的生成模式：%s", input.Mode)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func (r *generationRuntime) ready() bool {
	if r == nil || r.svc == nil || r.transport == nil || r.engine == nil || r.text == nil || r.media == nil {
		return false
	}
	for _, port := range []any{r.svc.HostRepository(), r.svc.Platform(), r.svc.PlatformCoordinator(), r.svc.PluginApplication, r.svc.ArkRuntime, r.svc.ChannelRuntime, r.svc.MediaIngestor, r.svc.ResourceService, r.transport.Ingestor, r.transport.Effects} {
		if ark.NilPort(port) {
			return false
		}
	}
	if !generationStore(r).Ready() || generationResolver(r).Ready() != nil || generationHydrator(r).Ready() != nil || generationStyle(r).Ready() != nil {
		return false
	}
	return generationVideo(r) != nil
}

func (r *generationRuntime) persistResult(user string, result map[string]any) (map[string]any, error) {
	if r == nil || r.svc == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return taskapp.GenerationPersister{Resources: r.svc.ResourceService}.PersistGeneratedMediaResult(context.Background(), user, "", result)
}

func (r *generationRuntime) recoverProtocolMedia(ctx context.Context, config generation.Config, mode string, refs []protocol.MediaReference) (map[string]any, bool, error) {
	if !r.ready() {
		return nil, true, generation.ErrExecutionUnavailable
	}
	_, effects, _ := generation.ExecutionFromContext(ctx)
	if effects.SuppressTransportEffects {
		return nil, false, nil
	}
	if effects.RecoverMedia == nil {
		return nil, true, generation.ErrExecutionUnavailable
	}
	referencesRaw, err := json.Marshal(refs)
	if err != nil {
		return nil, true, err
	}
	raw, handled, err := effects.RecoverMedia(ctx, config, mode, referencesRaw)
	if err != nil || !handled || raw == nil {
		return nil, handled, err
	}
	var value map[string]any
	err = logicalmodel.DecodeStateJSON(raw, &value)
	return value, handled, err
}

// normalizeCapability stays as a one-line method for the existing capability
// fixture; the resolver wires the package function to avoid growing the runtime.
func (r *generationRuntime) normalizeCapability(capability, protocolID, modelName string, input *generation.ModelCapabilityConfig, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	return generationNormalizeCapability(r, capability, protocolID, modelName, input, registries...)
}

func generationNormalizeCapability(r *generationRuntime, capability, protocolID, modelName string, input *generation.ModelCapabilityConfig, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	if r == nil || r.svc == nil || r.svc.PluginApplication == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	registry := generationRegistry(r)
	if len(registries) > 0 {
		registry = registries[0]
	}
	return provider.NormalizeModelCapabilityConfigWith(capability, protocolID, modelName, input, registry, generationNormalizeVideoScreenSpec)
}

func generationNormalizeVideoScreenSpec(profile *generation.VideoCapabilityConfig, modelName string) (*generation.VideoCapabilityConfig, error) {
	raw, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	raw, err = adapters.NormalizeVideoScreenSpec(raw, modelName)
	if err != nil {
		return nil, err
	}
	var result *generation.VideoCapabilityConfig
	if err := logicalmodel.DecodeStateJSON(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *generationRuntime) runVideoTask(ctx context.Context, input generation.Input) (map[string]any, error) {
	video := generationVideo(r)
	if video == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	raw, err := video.Run(ctx, input)
	if err != nil {
		return nil, err
	}
	var value map[string]any
	err = logicalmodel.DecodeStateJSON(raw, &value)
	return value, err
}

func (r *generationRuntime) ResolveConfigRaw(raw json.RawMessage) (json.RawMessage, error) {
	if r == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	var config generation.Config
	if err := logicalmodel.DecodeStateJSON(raw, &config); err != nil {
		return nil, err
	}
	config, err := r.ResolveConfig(config)
	if err != nil {
		return nil, err
	}
	return json.Marshal(config)
}

func (r *generationRuntime) QueryVideo(ctx context.Context, t *model.Task, raw json.RawMessage, id string) (json.RawMessage, string, error) {
	if r == nil || t == nil || r.engine == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	var input generation.Input
	if err := logicalmodel.DecodeStateJSON(raw, &input); err != nil {
		return nil, "", err
	}
	config, err := r.ResolveConfig(input.Config)
	if err != nil {
		return nil, "", err
	}
	input.Config = config
	ctx = r.WithTask(ctx, *t)
	registry := generationRegistry(r)
	if registry == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	ctx = generation.WithProtocolRegistry(ctx, registry)
	adapter, ok := generation.DeclarativeProtocolAdapterForContext(ctx, input.Config.InterfaceType)
	if !ok {
		return nil, "", generation.ErrExecutionUnavailable
	}
	result, status, err := r.engine.QueryProtocolVideoTask(ctx, input, adapter, id)
	if err != nil || result == nil {
		return nil, status, err
	}
	value, err := json.Marshal(result)
	return value, status, err
}

func (r *generationRuntime) legacyRuntime() *legacymedia.Runtime {
	if r == nil || r.transport == nil || r.transport.Ingestor == nil || ark.NilPort(r.transport.Effects) || r.svc == nil || r.media == nil || r.engine == nil {
		return nil
	}
	runtime := &legacymedia.Runtime{
		PostJSON: postJSON, GetJSON: getJSON, PostBinary: postBinary, GetBinary: getBinary, GetExternalBinary: getExternalBinary,
		PostGeminiJSON: postGeminiJSON, PostForm: postForm, DoJSON: doJSON,
		GeneratedFileLimit: r.transport.Effects.ResponseLimit, FormatStorageLimit: storage.FormatStorageLimit,
		PollingDeadline: legacymedia.PollingDeadline, ResumedProviderRequestID: generation.ExecutionProviderRequestID, WithProviderRequestKind: generation.WithExecutionRequestKind,
		RunDeclarative:       r.engine.RunDeclarative,
		RecoverProtocolMedia: r.recoverProtocolMedia, MaxResponseBytes: transport.MaxResponseBytes,
		ValidateAudioBinding: legacymedia.ValidateAudioBinding,
	}
	runtime.FinishImageResult = legacymedia.FinishImage(runtime, legacymedia.StagedImageReader{
		ReadImage: r.transport.Ingestor.ReadImage,
		Download: func(ctx context.Context, config generation.Config, value, mode string) (string, string, error) {
			raw, err := json.Marshal(config)
			if err != nil {
				return "", "", err
			}
			return r.svc.TaskMediaRuntime.DownloadTaskMediaRaw(ctx, raw, value, mode)
		},
		TempPath:  r.media.MediaTempPath,
		WrapError: taskapp.MediaDownloadLogError,
	})
	return runtime
}

// generationPorts builds the typed ports injected into the single engine. It is
// intentionally a composition helper, not a generalized host: every port is a
// small owner (transport, text, legacymedia, task effects or the composition
// root channel wiring).
func (r *generationRuntime) generationPorts(resolver *transport.ConfigResolver, hydrator *transport.MediaHydrator, style *transport.StyleApplication, workflow *workflowapp.Runtime) generation.Deps {
	return generation.Deps{
		Media:     hydrator,
		Progress:  taskapp.GenerationProgress{Update: r.svc.HostRepository().UpdateTaskProviderProgress, Append: r.svc.ProjectLog},
		Billing:   taskruntime.GenerationBilling{Coordinator: r.svc.TaskBillingRuntime()},
		Channel:   generationChannelLimiter{platform: r.svc.Platform()},
		Persist:   taskapp.GenerationPersister{Resources: r.svc.ResourceService},
		Transport: r.transport,
		Lifecycle: generationLifecycle(r),
		Prompt: text.PromptPreparation{
			Compile: func(userID, operation string, values map[string]string) (string, error) {
				compiled, err := prompts.New(r.svc.HostRepository(), nil).CompilePrompt(userID, operation, values)
				if err != nil {
					return "", err
				}
				return compiled.Content, nil
			},
			ResolveMentions: func(userID, mode, prompt string) (string, error) {
				return tools.New(r.svc.HostRepository(), r.svc.HostRepository()).ResolveToolMentionTokens(userID, mode, prompt)
			},
		},
		Streaming: text.Streaming{Configure: r.svc.ConfigureGenerationTextStreaming},
		Workflow: generation.WorkflowFunc{
			Match: func(interfaceType string) bool {
				_, ok := workflowtools.WorkflowPluginIDForInterface(interfaceType)
				return ok
			},
			Run: func(ctx context.Context, userID string, input generation.Input) (map[string]interface{}, error) {
				if workflow == nil {
					return nil, generation.ErrExecutionUnavailable
				}
				return workflow.DispatchTask(ctx, userID, input, func(userID string, input *generation.Input) error {
					return hydrator.Hydrate(userID, input, generation.MediaHydrationPolicy{})
				})
			},
		},
		Config:   resolver,
		Style:    style,
		Validate: transport.CapabilityValidator{Resolver: resolver, References: r.svc.ArkRuntime},
		Prepare: transport.MediaPreparation{Hydrator: hydrator, Prepare: r.prepareArkPrivateAssetReferences, Validate: func(input *generation.Input) error {
			return generation.ValidateVideoTask(input.VideoCapability, *input)
		}},
		Protocol:    text.LateProtocol{Get: func() *text.Runner { return r.text }},
		Legacy:      ecommerceLegacyDispatch(r),
		PostProcess: text.ResultPostProcessor{Workbench: r.postProcessWorkbenchResult},
		RegistryFn:  r.registry,
	}
}

// ecommerceLegacyDispatch keeps the product eligibility callback in the
// composition root while the mode runners stay on the generation runtime.
func ecommerceLegacyDispatch(r *generationRuntime) legacymedia.Dispatch {
	return legacymedia.Dispatch{
		ShouldUseLegacy: legacymedia.SelectLegacy(func(input generation.Input) bool {
			_, batchable := ecommercePlanningBatchable(input)
			return batchable
		}),
		RunImage: func(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
			runtime := r.legacyRuntime()
			if runtime == nil {
				return nil, generation.ErrExecutionUnavailable
			}
			return runtime.RunImageTask(ctx, input)
		},
		RunText:  r.processTextGenerationTask,
		RunVideo: r.runVideoTask,
		RunAudio: func(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
			runtime := r.legacyRuntime()
			if runtime == nil {
				return nil, generation.ErrExecutionUnavailable
			}
			return runtime.RunAudioTask(ctx, input)
		},
	}
}

// newGenerationExecution constructs each execution authority exactly once and
// returns typed values. The caller publishes them on Host; composition never
// mutates shared fields. Task core is installed afterwards, so lifecycle
// callbacks resolve it on invocation.
func newGenerationExecution(repo *repository.Repository, svc *Host, dataDir string) (*generationRuntime, *taskapp.MediaRuntime, *resourceapi.GeneratedFallback, *workflowapp.Runtime, error) {
	if repo == nil || svc == nil || svc.PluginApplication == nil || svc.StorageApplication == nil {
		return nil, nil, nil, nil, generation.ErrExecutionUnavailable
	}
	if svc.HostRepository() == nil || svc.Platform() == nil || svc.PlatformCoordinator() == nil || svc.ArkRuntime == nil || svc.MediaIngestor == nil {
		return nil, nil, nil, nil, generation.ErrExecutionUnavailable
	}
	execution := &generationRuntime{svc: svc}
	execution.transport = transport.New(&transportEffects{svc: svc})
	execution.transport.Ingestor = svc.MediaIngestor
	resolver := generationResolver(execution)
	hydrator := generationHydrator(execution)
	style := generationStyle(execution)
	if resolver == nil || hydrator == nil || style == nil || !generationStore(execution).Ready() {
		return nil, nil, nil, nil, generation.ErrExecutionUnavailable
	}
	get := func() *generationRuntime { return execution }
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
	execution.media = media
	execution.engine = generation.NewEngine(execution.generationPorts(resolver, hydrator, style, workflow))
	gemini, err := newGeminiCache(repo, svc.PlatformCoordinator())
	if err != nil {
		return nil, nil, nil, nil, err
	}
	execution.text = newGenerationTextRunner(get, svc.AgentTextHooks(), newGeminiExecution(gemini, execution.Transport(), execution.Engine()))
	if !execution.ready() {
		return nil, nil, nil, nil, generation.ErrExecutionUnavailable
	}
	return execution, media, fallback, workflow, nil
}
