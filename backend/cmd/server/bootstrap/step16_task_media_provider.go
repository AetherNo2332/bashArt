package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

func decodeStep16MediaJSON(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return errors.New("unexpected trailing media JSON")
		}
		return err
	}
	return nil
}

// These closures resolve the exact generation owner after both runtimes are
// composed. Missing generation is rejected; no standalone engine is substituted.
func step16MediaResolveConfig(get func() *step16GenerationRuntime) func(json.RawMessage) (json.RawMessage, error) {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		if get == nil || get() == nil {
			return nil, taskapp.ErrMediaUnavailable
		}
		var config generation.Config
		if err := decodeStep16MediaJSON(raw, &config); err != nil {
			return nil, err
		}
		config, err := get().ResolveConfig(config)
		if err != nil {
			return nil, err
		}
		return json.Marshal(config)
	}
}
func step16MediaPrepareVideoQuery(get func() *step16GenerationRuntime) func(context.Context, json.RawMessage) (taskapp.MediaVideoQuery, error) {
	return func(ctx context.Context, raw json.RawMessage) (taskapp.MediaVideoQuery, error) {
		if get == nil || get() == nil {
			return nil, taskapp.ErrMediaUnavailable
		}
		runtime := get()
		var input generation.Input
		if err := decodeStep16MediaJSON(raw, &input); err != nil {
			return nil, err
		}
		config, err := runtime.ResolveConfig(input.Config)
		if err != nil {
			return nil, err
		}
		input.Config = config
		ctx = generation.WithProtocolRegistry(ctx, runtime.svc.PluginApplication.ProtocolRegistry())
		ctx = generation.EnsureOfficialProtocolAdapter(ctx, config.InterfaceType)
		adapter, ok := generation.DeclarativeProtocolAdapterForContext(ctx, config.InterfaceType)
		if !ok {
			return nil, kernel.BadAuthRequest("该任务的请求协议不支持安全查询上游状态")
		}
		return func(queryCtx context.Context, t *model.Task, id string) (json.RawMessage, string, error) {
			if t == nil {
				return nil, "", taskapp.ErrMediaUnavailable
			}
			queryCtx = runtime.WithTask(queryCtx, *t)
			queryCtx = generation.WithProtocolRegistry(queryCtx, runtime.svc.PluginApplication.ProtocolRegistry())
			result, status, err := runtime.Engine().QueryProtocolVideoTask(queryCtx, input, adapter, id)
			if err != nil || result == nil {
				return nil, status, err
			}
			encoded, err := json.Marshal(result)
			return encoded, status, err
		}, nil
	}
}
