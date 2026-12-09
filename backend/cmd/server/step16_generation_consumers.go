package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/service"
)

func step16Execution(svc *service.Service) (*step16GenerationRuntime, error) {
	if svc == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	runtime, ok := svc.GenerationExecution.(*step16GenerationRuntime)
	if !ok || runtime == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return runtime, nil
}

func step16ResolveProviderSnapshot(svc *service.Service, raw json.RawMessage) (json.RawMessage, error) {
	runtime, err := step16Execution(svc)
	if err != nil {
		return nil, err
	}
	return runtime.ResolveConfigRaw(raw)
}

func step16RunTextJSON(svc *service.Service, ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	runtime, err := step16Execution(svc)
	if err != nil {
		return nil, err
	}
	var input generation.Input
	if err := logicalmodel.DecodeStateJSON(raw, &input); err != nil {
		return nil, err
	}
	ctx = generation.WithProtocolRegistry(ctx, svc.PluginApplication.ProtocolRegistry())
	metadata, effects, _ := generation.ExecutionFromContext(ctx)
	if !effects.SuppressTransportEffects {
		ctx = generation.WithExecution(ctx, metadata, runtime.Effects())
	}
	result, err := runtime.text.RunTextTask(ctx, input)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func step16PostProviderForm(svc *service.Service, ctx context.Context, raw json.RawMessage, path, contentType string, body []byte) (json.RawMessage, error) {
	runtime, err := step16Execution(svc)
	if err != nil {
		return nil, err
	}
	var config generation.Config
	if err := logicalmodel.DecodeStateJSON(raw, &config); err != nil {
		return nil, err
	}
	metadata, effects, _ := generation.ExecutionFromContext(ctx)
	if !effects.SuppressTransportEffects {
		ctx = generation.WithExecution(ctx, metadata, runtime.Effects())
	}
	var result json.RawMessage
	err = postForm(ctx, config, path, contentType, bytes.NewReader(body), &result)
	return result, err
}

func step16RunAdminModelTest(svc *service.Service, ctx context.Context, req channeladmin.ModelTestRequest) error {
	runtime, err := step16Execution(svc)
	if err != nil {
		return err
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
	registry := svc.PluginApplication.ProtocolRegistry()
	if registry == nil {
		return errors.New("未配置模型测试协议注册表")
	}
	ctx = generation.WithExecution(ctx, generation.ExecutionMetadata{UserID: req.UserID, ChannelID: req.ChannelID, Capability: req.Capability, Operation: "admin_model_test", Model: req.Model, VideoSeconds: req.VideoSeconds, ProxyURL: req.ProxyURL}, runtime.Effects())
	ctx = generation.WithProtocolRegistry(ctx, registry)
	switch req.Capability {
	case "text", "image", "video", "audio":
		_, err = runtime.RunMode(ctx, input)
		return err
	default:
		return kernel.BadAuthRequest("不支持的模型测试能力")
	}
}
