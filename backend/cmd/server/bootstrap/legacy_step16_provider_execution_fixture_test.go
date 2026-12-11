package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/transport"
	"yingce/backend/internal/tools"
)

// Compose real generation, text, config and media owners for provider fixtures.
// No task worker or production Service compatibility method is installed here.
type step16ProviderTestExecution struct {
	step16InjectedExecution
	svc *Host
}

var _ GenerationExecutionPort = (*step16ProviderTestExecution)(nil)

func injectStep16ProviderTestExecution(t *testing.T, svc *Host) {
	t.Helper()
	if svc.GenerationExecution != nil {
		return
	}
	owner := &step16ProviderTestExecution{svc: svc}
	owner.engine = generation.NewEngine(generation.Deps{
		Prompt: owner, Streaming: owner, Workflow: owner, Config: owner,
		Style: owner, Validate: owner, Prepare: owner, Protocol: owner,
		Legacy: owner, PostProcess: owner,
		Transport: step16TestTransport(), Lifecycle: step16TestLifecycle{},
		RegistryFn: func() *protocol.Registry {
			if svc.PluginApplication != nil {
				return svc.PluginApplication.ProtocolRegistry()
			}
			return nil
		},
	})
	svc.GenerationExecution = owner
}

func step16ExecuteTestGeneration(svc *Host, ctx context.Context, user, project, taskType, prompt, raw string) (map[string]any, error) {
	engine := svc.GenerationEngine()
	if engine == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	metadata, effects, _ := generation.ExecutionFromContext(ctx)
	effects.Engine = engine
	effects.HTTP = step16TestTransport()
	if effects.Transport == nil && !effects.SuppressTransportEffects {
		// These direct provider fixtures have no worker task or billing scope.
		effects.Transport = step16FixtureTransportEffects{}
	}
	ctx = generation.WithExecution(ctx, metadata, effects)
	return engine.Execute(ctx, generation.ExecuteRequest{UserID: user, ProjectID: project, TaskType: taskType, FallbackPrompt: prompt, RawInput: raw})
}

func (h *step16ProviderTestExecution) ResolveConfig(config generation.Config) (generation.Config, error) {
	return h.svc.resolveProviderConfig(config)
}
func (h *step16ProviderTestExecution) Hydrate(user string, input *generation.Input, policy generation.MediaHydrationPolicy) error {
	return (&transport.MediaHydrator{Store: h.svc.repo, Source: step16TestMediaSource{h.svc}}).Hydrate(user, input, policy)
}
func (h *step16ProviderTestExecution) RunMode(ctx context.Context, input generation.Input) (json.RawMessage, error) {
	var value map[string]any
	var err error
	switch input.Mode {
	case "text":
		value, err = providerTextRunner().RunTextTask(ctx, input)
	case "image":
		value, err = legacyMediaRuntime().RunImageTask(ctx, input)
	case "video":
		return (&transport.VideoRuntime{Client: step16TestTransport(), Engine: h.engine, Policy: legacyFixtureDefaultVideoPollPolicy}).Run(ctx, input)
	case "audio":
		value, err = legacyMediaRuntime().RunAudioTask(ctx, input)
	default:
		return nil, generation.ErrExecutionUnavailable
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (h *step16ProviderTestExecution) PreparePrompt(user string, input *generation.Input) (string, error) {
	operation := legacyFixtureMetadataString(input.Metadata, "promptTemplateOperation")
	if operation != "" {
		return "", generation.ErrExecutionUnavailable
	}
	if strings.TrimSpace(input.Prompt) == "" {
		return "", nil
	}
	resolved, err := tools.New(h.svc.repo, h.svc.repo).ResolveToolMentionTokens(user, input.Mode, input.Prompt)
	if err == nil {
		input.Prompt = resolved
	}
	return operation, err
}
func (h *step16ProviderTestExecution) IsWorkflowInterface(id string) bool {
	return generation.IsWorkflowInterface(id)
}
func (h *step16ProviderTestExecution) ConfigureTextStreaming(ctx context.Context, taskType, user string, input *generation.Input) (func(), error) {
	return h.svc.ConfigureGenerationTextStreaming(ctx, taskType, user, input)
}
func (h *step16ProviderTestExecution) RunWorkflow(context.Context, string, generation.Input) (map[string]any, error) {
	return nil, generation.ErrExecutionUnavailable
}
func (h *step16ProviderTestExecution) ApplyStyleProfile(string, string, *generation.Input) error {
	return generation.ErrExecutionUnavailable
}
func (h *step16ProviderTestExecution) ValidateCapabilityAndAssets(_ context.Context, user string, input *generation.Input, _ bool) error {
	if input.Mode == "image" {
		if err := h.svc.validateResolvedImageCapability(input); err != nil {
			return err
		}
	}
	if input.Mode == "video" {
		if err := h.svc.validateResolvedVideoCapability(input); err != nil {
			return err
		}
	}
	if h.svc.ArkRuntime == nil {
		if input.Mode == "text" {
			return nil
		}
		return generation.ErrExecutionUnavailable
	}
	return h.svc.ArkRuntime.ValidateArkPortraitReferences(user, input)
}
func (h *step16ProviderTestExecution) HydrateAndPrepareMedia(ctx context.Context, user string, input *generation.Input, policy generation.MediaHydrationPolicy) error {
	if err := h.Hydrate(user, input, policy); err != nil {
		return err
	}
	if err := step16TestPrepareArkPrivateAssetReferences(h.svc, ctx, user, input); err != nil {
		return err
	}
	if input.Mode == "video" && input.VideoCapability != nil {
		return generation.ValidateVideoTask(input.VideoCapability, *input)
	}
	return nil
}
func (h *step16ProviderTestExecution) ExecuteProtocolTextCreate(ctx context.Context, input generation.Input, spec protocol.RequestSpec) ([]byte, *protocol.Result, error) {
	return providerTextRunner().ExecuteProtocolCreateRequest(ctx, input, spec)
}
func (h *step16ProviderTestExecution) ShouldUseLegacyMode(_ context.Context, input generation.Input) bool {
	return input.Mode == "text" && input.AgentRequests != nil
}
func (h *step16ProviderTestExecution) RunLegacyMode(ctx context.Context, _ string, input generation.Input, _ string) (map[string]any, error) {
	if input.Mode != "text" {
		return nil, generation.ErrExecutionUnavailable
	}
	if input.AgentRequests != nil {
		resolved, err := generation.ResolveAgentResourcePlaceholders(input, true)
		if err != nil {
			return nil, err
		}
		return providerTextRunner().RunAgentToolTask(ctx, resolved)
	}
	return providerTextRunner().RunTextTask(ctx, input)
}
func (h *step16ProviderTestExecution) PostProcessTextResult(_ string, _ generation.Input, operation string, result map[string]any) error {
	if operation != "" {
		return prompts.ValidatePromptTemplateResult(operation, result)
	}
	return nil
}
