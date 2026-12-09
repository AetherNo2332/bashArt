package main

import (
	"context"
	"encoding/json"
	"fmt"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/legacymedia"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/provider/transport"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
	workflowapp "yingce/backend/internal/tools/workflow/application"
)

// step16GenerationRuntime is composition only; Engine owns execution policy.
type step16GenerationRuntime struct {
	svc       *service.Service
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
type generationHost struct{ runtime *step16GenerationRuntime }

func newStep16GenerationRuntime(svc *service.Service, runner *text.Runner, media *taskapp.MediaRuntime, workflow *workflowapp.Runtime) (*step16GenerationRuntime, error) {
	if svc == nil || svc.HostRepository() == nil || svc.Platform() == nil || svc.PlatformCoordinator() == nil || svc.PluginApplication == nil || svc.ArkRuntime == nil || svc.MediaIngestor == nil || runner == nil || media == nil || workflow == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	r := &step16GenerationRuntime{svc: svc, text: runner, media: media, workflow: workflow}
	effects := &step16TransportEffects{svc: svc}
	r.transport = transport.New(effects)
	r.transport.Ingestor = svc.MediaIngestor
	store := step16GenerationStore{svc: svc}
	r.resolver = &transport.ConfigResolver{Store: store, Registry: svc.PluginApplication.ProtocolRegistry, Normalize: r.normalizeCapability}
	r.hydrator = &transport.MediaHydrator{Store: svc.HostRepository(), Source: store}
	r.style = &transport.StyleApplication{Store: store}
	host := &generationHost{runtime: r}
	r.engine = generation.NewEngine(generation.Deps{Media: host, Progress: host, Billing: host, Channel: host, Persist: host, Transport: r.transport, Lifecycle: host, Host: host, RegistryFn: svc.PluginApplication.ProtocolRegistry})
	r.video = &transport.VideoRuntime{Client: r.transport, Engine: r.engine, Policy: defaultVideoPollPolicy}
	r.legacy = r.legacyMediaRuntime()
	return r, nil
}
func (r *step16GenerationRuntime) Engine() *generation.Engine {
	if r == nil {
		return nil
	}
	return r.engine
}
func (r *step16GenerationRuntime) Transport() *transport.Client {
	if r == nil {
		return nil
	}
	return r.transport
}
func (r *step16GenerationRuntime) Effects() generation.Effects {
	if !r.ready() {
		return generation.Effects{}
	}
	return generation.Effects{Engine: r.engine, HTTP: r.transport, Transport: r.transport.Effects, Lifecycle: r,
		RecoverMedia: func(ctx context.Context, config generation.Config, mode string, refs json.RawMessage) (json.RawMessage, bool, error) {
			raw, err := json.Marshal(config)
			if err != nil {
				return nil, true, err
			}
			return r.media.RecoverProtocolMediaRaw(ctx, raw, mode, refs)
		}}
}
func (r *step16GenerationRuntime) WithTask(ctx context.Context, t model.Task) context.Context {
	return generation.WithExecution(ctx, r.Metadata(t), r.Effects())
}
func (r *step16GenerationRuntime) ResolveConfig(config generation.Config) (generation.Config, error) {
	if r == nil || r.resolver == nil {
		return generation.Config{}, generation.ErrExecutionUnavailable
	}
	return r.resolver.Resolve(config)
}
func (r *step16GenerationRuntime) Hydrate(user string, input *generation.Input, policy generation.MediaHydrationPolicy) error {
	if r == nil || r.hydrator == nil || input == nil {
		return generation.ErrExecutionUnavailable
	}
	return r.hydrator.Hydrate(user, input, policy)
}
func (r *step16GenerationRuntime) RunMode(ctx context.Context, input generation.Input) (json.RawMessage, error) {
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

func (r *step16GenerationRuntime) ready() bool {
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
func (r *step16GenerationRuntime) persistResult(user string, result map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	raw, err = r.svc.PersistGeneratedMediaResultRaw(user, raw, false)
	if err != nil {
		return nil, err
	}
	var value map[string]any
	err = logicalmodel.DecodeStateJSON(raw, &value)
	return value, err
}
func (r *step16GenerationRuntime) recoverProtocolMedia(ctx context.Context, config generation.Config, mode string, refs []protocol.MediaReference) (map[string]any, bool, error) {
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

func (r *step16GenerationRuntime) normalizeCapability(capability, protocolID, modelName string, input *generation.ModelCapabilityConfig, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	if r == nil || r.svc == nil || r.svc.PluginApplication == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	registry := r.svc.PluginApplication.ProtocolRegistry()
	if len(registries) > 0 {
		registry = registries[0]
	}
	return provider.NormalizeModelCapabilityConfigWith(capability, protocolID, modelName, input, registry, r.normalizeVideoScreenSpec)
}
func (r *step16GenerationRuntime) normalizeVideoScreenSpec(profile *generation.VideoCapabilityConfig, modelName string) (*generation.VideoCapabilityConfig, error) {
	raw, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	raw, err = (step14ChannelHost{svc: r.svc}).NormalizeVideoScreenSpec(raw, modelName)
	if err != nil {
		return nil, err
	}
	var result *generation.VideoCapabilityConfig
	if err := logicalmodel.DecodeStateJSON(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}
func (r *step16GenerationRuntime) runVideoTask(ctx context.Context, input generation.Input) (map[string]any, error) {
	raw, err := r.video.Run(ctx, input)
	if err != nil {
		return nil, err
	}
	var value map[string]any
	err = logicalmodel.DecodeStateJSON(raw, &value)
	return value, err
}

func (r *step16GenerationRuntime) ResolveConfigRaw(raw json.RawMessage) (json.RawMessage, error) {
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
func (r *step16GenerationRuntime) QueryVideo(ctx context.Context, t *model.Task, raw json.RawMessage, id string) (json.RawMessage, string, error) {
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
