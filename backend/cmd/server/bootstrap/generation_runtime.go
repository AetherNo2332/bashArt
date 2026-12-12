package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"

	"yingce/backend/internal/ark"
	"yingce/backend/internal/channeladmin/adapters"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/legacymedia"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/provider/transport"
	taskapp "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"
	"yingce/backend/internal/tools"
	workflowtools "yingce/backend/internal/tools/workflow"
	workflowapp "yingce/backend/internal/tools/workflow/application"
)

// generationRuntime is composition only; Engine owns execution policy.
type generationRuntime struct {
	svc       *Host
	engine    *generation.Engine
	transport *transport.Client
	resolver  *transport.ConfigResolver
	hydrator  *transport.MediaHydrator
	style     *transport.StyleApplication
	text      *text.Runner
	video     *transport.VideoRuntime
	legacy    *legacymedia.Runtime
	media     *taskapp.MediaRuntime
	workflow  *workflowapp.Runtime
}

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

func (r *generationRuntime) Effects() generation.Effects {
	if !r.ready() {
		return generation.Effects{}
	}
	return generation.Effects{Engine: r.engine, HTTP: r.transport, Transport: r.transport.Effects, Lifecycle: r.lifecycle(),
		RecoverMedia: func(ctx context.Context, config generation.Config, mode string, refs json.RawMessage) (json.RawMessage, bool, error) {
			raw, err := json.Marshal(config)
			if err != nil {
				return nil, true, err
			}
			return r.media.RecoverProtocolMediaRaw(ctx, raw, mode, refs)
		}}
}

func (r *generationRuntime) WithTask(ctx context.Context, t model.Task) context.Context {
	return generation.WithExecution(ctx, r.Metadata(t), r.Effects())
}

func (r *generationRuntime) ResolveConfig(config generation.Config) (generation.Config, error) {
	if r == nil || r.resolver == nil {
		return generation.Config{}, generation.ErrExecutionUnavailable
	}
	return r.resolver.Resolve(config)
}

func (r *generationRuntime) Hydrate(user string, input *generation.Input, policy generation.MediaHydrationPolicy) error {
	if r == nil || r.hydrator == nil || input == nil {
		return generation.ErrExecutionUnavailable
	}
	return r.hydrator.Hydrate(user, input, policy)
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
		result, err = r.text.RunTextTask(ctx, input)
	case "image":
		result, err = r.legacy.RunImageTask(ctx, input)
	case "video":
		return r.video.Run(ctx, input)
	case "audio":
		result, err = r.legacy.RunAudioTask(ctx, input)
	default:
		return nil, fmt.Errorf("不支持的生成模式：%s", input.Mode)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func (r *generationRuntime) ready() bool {
	if r == nil || r.svc == nil || r.transport == nil {
		return false
	}
	for _, port := range []any{r.svc.HostRepository(), r.svc.Platform(), r.svc.PlatformCoordinator(), r.svc.PluginApplication, r.svc.ArkRuntime, r.engine, r.transport.Ingestor, r.transport.Effects, r.resolver, r.hydrator, r.style, r.text, r.video, r.legacy, r.media, r.workflow} {
		if ark.NilPort(port) {
			return false
		}
	}
	return true
}

// lifecycle is the deployment-owned task effect adapter. It is rebuilt per
// execution view because Effect values stay immutable; callbacks resolve the
// late media authority on invocation.
func (r *generationRuntime) lifecycle() taskapp.GenerationLifecycle {
	if r == nil || r.svc == nil || r.svc.HostRepository() == nil {
		return nil
	}
	options := taskapp.GenerationLifecycleOptions{
		State:      r.svc.HostRepository(),
		AppendLog:  r.svc.ProjectLog,
		PollPolicy: defaultVideoPollPolicy,
	}
	if r.svc.APICallRecording != nil {
		options.TerminalLog = r.svc.APICallRecording
	}
	return taskapp.NewGenerationLifecycle(options)
}

func (r *generationRuntime) recoverProtocolMedia(ctx context.Context, config generation.Config, mode string, refs []protocol.MediaReference) (map[string]any, bool, error) {
	if !r.ready() {
		return nil, true, generation.ErrExecutionUnavailable
	}
	return legacymedia.RecoverProtocolMedia(ctx, config, mode, refs)
}

func (r *generationRuntime) normalizeCapability(capability, protocolID, modelName string, input *generation.ModelCapabilityConfig, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	if r == nil || r.svc == nil || r.svc.PluginApplication == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	registry := r.svc.PluginApplication.ProtocolRegistry()
	if len(registries) > 0 {
		registry = registries[0]
	}
	return provider.NormalizeModelCapabilityConfigWith(capability, protocolID, modelName, input, registry, r.normalizeVideoScreenSpec)
}

func (r *generationRuntime) normalizeVideoScreenSpec(profile *generation.VideoCapabilityConfig, modelName string) (*generation.VideoCapabilityConfig, error) {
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
	if r == nil || r.video == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	raw, err := r.video.Run(ctx, input)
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
	if r == nil || t == nil || r.engine == nil || r.svc == nil || r.svc.PluginApplication == nil {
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
	ctx = generation.WithProtocolRegistry(ctx, r.svc.PluginApplication.ProtocolRegistry())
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

// generationPorts builds the typed ports injected into the single engine. It is
// composition, not a second host: each port belongs to an owner package and the
// callbacks only connect already-constructed authorities.
func (r *generationRuntime) generationPorts() generation.Deps {
	if r == nil {
		return generation.Deps{}
	}
	ports := generation.Deps{Media: r.hydrator, Transport: r.transport, Config: r.resolver, Style: r.style}
	if r.svc == nil {
		return ports
	}
	svc := r.svc
	ports.Progress = taskapp.GenerationProgress{Update: svc.HostRepository().UpdateTaskProviderProgress, Append: svc.ProjectLog}
	ports.Billing = taskruntime.GenerationBilling{Coordinator: svc.TaskBillingRuntime()}
	ports.Channel = taskapp.GenerationChannelLimiter{Platform: svc.Platform()}
	ports.Persist = taskapp.GenerationPersister{Resources: svc.ResourceService}
	ports.Lifecycle = r.lifecycle()
	ports.Prompt = text.PromptPreparation{
		Compile: func(userID, operation string, values map[string]string) (string, error) {
			compiled, err := prompts.New(svc.HostRepository(), nil).CompilePrompt(userID, operation, values)
			if err != nil {
				return "", err
			}
			return compiled.Content, nil
		},
		ResolveMentions: func(userID, mode, prompt string) (string, error) {
			return tools.New(svc.HostRepository(), svc.HostRepository()).ResolveToolMentionTokens(userID, mode, prompt)
		},
	}
	ports.Streaming = text.Streaming{Configure: svc.ConfigureGenerationTextStreaming}
	ports.Workflow = generation.WorkflowFunc{
		Match: func(interfaceType string) bool {
			_, ok := workflowtools.WorkflowPluginIDForInterface(interfaceType)
			return ok
		},
		Run: func(ctx context.Context, userID string, input generation.Input) (map[string]interface{}, error) {
			if !r.ready() {
				return nil, fmt.Errorf("未配置工作流执行服务")
			}
			return r.processWorkflowGenerationTask(ctx, userID, input)
		},
	}
	ports.Validate = transport.CapabilityValidator{Resolver: r.resolver, References: svc.ArkRuntime}
	ports.Prepare = transport.MediaPreparation{Hydrator: r.hydrator, Prepare: r.prepareArkPrivateAssetReferences, Validate: func(input *generation.Input) error {
		return generation.ValidateVideoTask(input.VideoCapability, *input)
	}}
	ports.Protocol = text.LateProtocol{Get: func() *text.Runner { return r.text }}
	ports.Legacy = legacymedia.Dispatch{
		ShouldUseLegacy: legacymedia.SelectLegacy(func(input generation.Input) bool {
			_, batchable := ecommercePlanningBatchable(input)
			return batchable
		}),
		RunImage: func(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
			if !r.ready() {
				return nil, generation.ErrExecutionUnavailable
			}
			return r.legacy.RunImageTask(ctx, input)
		},
		RunText: func(ctx context.Context, userID string, input generation.Input, promptTemplateOperation string) (map[string]interface{}, error) {
			if !r.ready() {
				return nil, generation.ErrExecutionUnavailable
			}
			return r.processTextGenerationTask(ctx, userID, input, promptTemplateOperation)
		},
		RunVideo: func(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
			if !r.ready() {
				return nil, generation.ErrExecutionUnavailable
			}
			return r.runVideoTask(ctx, input)
		},
		RunAudio: func(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
			if !r.ready() {
				return nil, generation.ErrExecutionUnavailable
			}
			return r.legacy.RunAudioTask(ctx, input)
		},
	}
	ports.PostProcess = text.ResultPostProcessor{Workbench: func(userID string, input generation.Input, result map[string]interface{}) error {
		if !r.ready() {
			return generation.ErrExecutionUnavailable
		}
		return r.postProcessWorkbenchResult(userID, input, result)
	}, Validate: prompts.ValidatePromptTemplateResult}
	ports.RegistryFn = svc.PluginApplication.ProtocolRegistry
	return ports
}
