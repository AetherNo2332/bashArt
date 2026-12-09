package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
)

func step16TestExecutionContext(svc *Service, ctx context.Context) (context.Context, error) {
	if svc == nil || svc.GenerationExecution == nil || svc.GenerationEngine() == nil {
		return ctx, generation.ErrExecutionUnavailable
	}
	metadata, effects, _ := generation.ExecutionFromContext(ctx)
	if !effects.SuppressTransportEffects {
		transportEffects := step16FixtureTransportEffects{svc}
		client := step16TestTransport()
		client.Effects = transportEffects
		ctx = generation.WithExecution(ctx, metadata, generation.Effects{Engine: svc.GenerationEngine(), HTTP: client, Transport: transportEffects, Lifecycle: step16TestLifecycleEffects{svc}})
	}
	return generation.WithProtocolRegistry(ctx, (channelFixtureRegistry{svc}).ProtocolRegistry()), nil
}

func step16TestRunAdminModelTest(svc *Service, ctx context.Context, req channeladmin.ModelTestRequest) error {
	if svc == nil || svc.GenerationExecution == nil {
		return generation.ErrExecutionUnavailable
	}
	if len(bytes.TrimSpace(req.Input)) == 0 || bytes.Equal(bytes.TrimSpace(req.Input), []byte("null")) {
		return errors.New("模型测试缺少输入")
	}
	var input generation.Input
	if err := logicalmodel.DecodeStateJSON(req.Input, &input); err != nil {
		return err
	}
	if len(req.ImageCapability) > 0 {
		if err := logicalmodel.DecodeStateJSON(req.ImageCapability, &input.ImageCapability); err != nil {
			return err
		}
	}
	if len(req.VideoCapability) > 0 {
		if err := logicalmodel.DecodeStateJSON(req.VideoCapability, &input.VideoCapability); err != nil {
			return err
		}
	}
	if input.Mode != req.Capability || input.Config.ChannelID != req.ChannelID {
		return errors.New("模型测试上下文与输入不一致")
	}
	if (channelFixtureRegistry{svc}).ProtocolRegistry() == nil {
		return errors.New("未配置模型测试协议注册表")
	}
	// A model probe is task-free but retains normal channel policy and auditing.
	ctx = generation.WithExecution(ctx, generation.ExecutionMetadata{UserID: req.UserID, ChannelID: req.ChannelID, Capability: req.Capability, Operation: "admin_model_test", Model: req.Model, VideoSeconds: req.VideoSeconds, ProxyURL: req.ProxyURL}, generation.Effects{})
	ctx, err := step16TestExecutionContext(svc, ctx)
	if err != nil {
		return err
	}
	switch req.Capability {
	case "text", "image", "video", "audio":
		_, err = svc.GenerationExecution.RunMode(ctx, input)
		return err
	default:
		return kernel.BadAuthRequest("不支持的模型测试能力")
	}
}

func step16TestResolveProviderSnapshot(svc *Service, raw json.RawMessage) (json.RawMessage, error) {
	if svc == nil || svc.GenerationExecution == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	var config generation.Config
	if err := logicalmodel.DecodeStateJSON(raw, &config); err != nil {
		return nil, err
	}
	config, err := svc.GenerationExecution.ResolveConfig(config)
	if err != nil {
		return nil, err
	}
	return json.Marshal(config)
}

func step16TestRunTextJSON(svc *Service, ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var input generation.Input
	if err := logicalmodel.DecodeStateJSON(raw, &input); err != nil {
		return nil, err
	}
	ctx, err := step16TestExecutionContext(svc, ctx)
	if err != nil {
		return nil, err
	}
	result, err := providerTextRunner().RunTextTask(ctx, input)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func step16TestPostProviderForm(svc *Service, ctx context.Context, raw json.RawMessage, path, contentType string, body []byte) (json.RawMessage, error) {
	var config generation.Config
	if err := logicalmodel.DecodeStateJSON(raw, &config); err != nil {
		return nil, err
	}
	ctx, err := step16TestExecutionContext(svc, ctx)
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = postForm(ctx, config, path, contentType, bytes.NewReader(body), &result)
	return result, err
}

func step16TestPostProcessWorkbenchResult(svc *Service, user string, input generation.Input, result map[string]any) error {
	if svc == nil || svc.EcommerceCreativeApplication == nil {
		return generation.ErrExecutionUnavailable
	}
	metadata, err := json.Marshal(input.Metadata)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	updated, err := svc.EcommerceCreativeApplication.ValidateWorkbenchResult(user, ecommerceagent.WorkbenchInput{Metadata: metadata, Model: input.Config.Model}, raw)
	if err != nil {
		return err
	}
	values, err := normalizeTaskInputRawForFixture(updated)
	if err != nil {
		return err
	}
	clear(result)
	for key, value := range values {
		result[key] = value
	}
	return nil
}

type step16ModelProbeExecution struct {
	step16InjectedExecution
	run func(context.Context, generation.Input) error
}

func (p step16ModelProbeExecution) RunMode(ctx context.Context, input generation.Input) (json.RawMessage, error) {
	return nil, p.run(ctx, input)
}

func TestStep16ModelProbePreservesExecutionFacts(t *testing.T) {
	for _, mode := range []string{"text", "image", "video", "audio"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			svc := &Service{GenerationExecution: step16ModelProbeExecution{
				step16InjectedExecution: step16InjectedExecution{generation.NewEngine(generation.Deps{})},
				run: func(ctx context.Context, input generation.Input) error {
					calls++
					m, e, ok := generation.ExecutionFromContext(ctx)
					if !ok || m.UserID != "admin" || m.ChannelID != "channel" || m.Capability != mode || m.Operation != "admin_model_test" || m.Model != "model" || m.VideoSeconds != 8 || m.ProxyURL != "http://proxy.example:8080" {
						t.Errorf("probe metadata=%+v", m)
					}
					if m.Task != nil || m.TaskID != "" || m.BillingOrderID != "" || e.SuppressTransportEffects || e.Transport == nil || e.HTTP == nil {
						t.Errorf("probe lost task-free normal effects: metadata=%+v effects=%+v", m, e)
					}
					registry, present := generation.ProtocolRegistryFromContext(ctx)
					if !present || registry == nil || input.Mode != mode || input.ImageCapability == nil || input.VideoCapability == nil {
						t.Error("probe lost protocol registry or separately transported capability profiles")
					}
					return nil
				},
			}}
			raw, err := json.Marshal(generation.Input{Mode: mode, Config: generation.Config{ChannelID: "channel"}})
			if err != nil {
				t.Fatal(err)
			}
			req := channeladmin.ModelTestRequest{UserID: "admin", ChannelID: "channel", Capability: mode, Model: "model", VideoSeconds: 8, ProxyURL: "http://proxy.example:8080", Input: raw, ImageCapability: json.RawMessage(`{}`), VideoCapability: json.RawMessage(`{}`)}
			if err := step16TestRunAdminModelTest(svc, generation.WithoutExecutionEffects(context.Background()), req); err != nil || calls != 1 {
				t.Fatalf("probe calls=%d error=%v", calls, err)
			}
			req.ChannelID = "other-channel"
			if err := step16TestRunAdminModelTest(svc, context.Background(), req); err == nil || calls != 1 {
				t.Fatalf("mismatched probe reached provider: calls=%d error=%v", calls, err)
			}
		})
	}
}
