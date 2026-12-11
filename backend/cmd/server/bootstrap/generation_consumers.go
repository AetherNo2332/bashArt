package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/provider/transport"
)

// generationTextConsumer is the narrow runtime surface used by provider
// consumers. It never exposes or asserts the bootstrap Host.
type generationTextConsumer interface {
	TextRunner() *text.Runner
	Effects() generation.Effects
}

func resolveProviderSnapshot(svc *Host, raw json.RawMessage) (json.RawMessage, error) {
	if svc == nil || svc.GenerationExecution == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return transport.ResolveConfigRaw(raw, svc.GenerationExecution.ResolveConfig)
}

func runTextJSON(svc *Host, ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	if svc == nil || svc.GenerationExecution == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	consumer, ok := svc.GenerationExecution.(generationTextConsumer)
	if !ok || consumer.TextRunner() == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return text.JSONConsumer{
		Runner: consumer.TextRunner(),
		Registry: func() *protocol.Registry {
			if svc.PluginApplication == nil {
				return nil
			}
			return svc.PluginApplication.ProtocolRegistry()
		},
		Effects: consumer.Effects,
	}.Run(ctx, raw)
}

func postProviderForm(svc *Host, ctx context.Context, raw json.RawMessage, path, contentType string, body []byte) (json.RawMessage, error) {
	if svc == nil || svc.GenerationExecution == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	var config generation.Config
	if err := logicalmodel.DecodeStateJSON(raw, &config); err != nil {
		return nil, err
	}
	_, effects, _ := generation.ExecutionFromContext(ctx)
	if !effects.SuppressTransportEffects {
		engine := svc.GenerationExecution.Engine()
		if engine == nil || engine.Transport() == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		ctx = generation.WithExecution(ctx, generation.ExecutionMetadata{}, generation.Effects{Engine: engine, HTTP: engine.Transport()})
	}
	var result json.RawMessage
	err := postForm(ctx, config, path, contentType, bytes.NewReader(body), &result)
	return result, err
}

func runAdminModelTest(svc *Host, ctx context.Context, req channeladmin.ModelTestRequest) error {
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
	if svc.PluginApplication == nil || svc.PluginApplication.ProtocolRegistry() == nil {
		return errors.New("未配置模型测试协议注册表")
	}
	metadata := generation.ExecutionMetadata{UserID: req.UserID, ChannelID: req.ChannelID, Capability: req.Capability, Operation: "admin_model_test", Model: req.Model, VideoSeconds: req.VideoSeconds, ProxyURL: req.ProxyURL}
	ctx = generation.WithExecution(ctx, metadata, generation.Effects{})
	ctx = generation.WithProtocolRegistry(ctx, svc.PluginApplication.ProtocolRegistry())
	switch req.Capability {
	case "text", "image", "video", "audio":
		_, err := svc.GenerationExecution.RunMode(ctx, input)
		return err
	default:
		return kernel.BadAuthRequest("不支持的模型测试能力")
	}
}
