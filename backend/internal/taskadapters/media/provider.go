package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	taskapp "yingce/backend/internal/task/application"
)

// VideoEngine is the single generation engine capability needed for protocol
// video-state queries. *generation.Engine satisfies it.
type VideoEngine interface {
	QueryProtocolVideoTask(context.Context, generation.Input, protocol.Adapter, string) (map[string]interface{}, string, error)
}

// VideoQueryOptions binds the provider query to the one generation runtime.
// Resolve, WithTask and ProtocolRegistry stay functions so every query uses the
// runtime's current task scope and registry instead of a captured snapshot.
type VideoQueryOptions struct {
	Resolve          func(generation.Config) (generation.Config, error)
	WithTask         func(context.Context, model.Task) context.Context
	ProtocolRegistry func() *protocol.Registry
	Engine           VideoEngine
}

// ResolveConfigRaw decodes one media config with exact wire precision and
// resolves it through the shared generation owner.
func ResolveConfigRaw(resolve func(generation.Config) (generation.Config, error), raw json.RawMessage) (json.RawMessage, error) {
	if resolve == nil {
		return nil, taskapp.ErrMediaUnavailable
	}
	var config generation.Config
	if err := decodeWire(raw, &config); err != nil {
		return nil, err
	}
	config, err := resolve(config)
	if err != nil {
		return nil, err
	}
	return json.Marshal(config)
}

// PrepareVideoQuery decodes the input and returns the deferred protocol query.
// Missing protocol support is rejected with the original user-facing error.
func PrepareVideoQuery(o VideoQueryOptions, ctx context.Context, raw json.RawMessage) (taskapp.MediaVideoQuery, error) {
	if o.Resolve == nil || o.WithTask == nil || o.ProtocolRegistry == nil || o.Engine == nil {
		return nil, taskapp.ErrMediaUnavailable
	}
	var input generation.Input
	if err := decodeWire(raw, &input); err != nil {
		return nil, err
	}
	config, err := o.Resolve(input.Config)
	if err != nil {
		return nil, err
	}
	input.Config = config
	ctx = generation.WithProtocolRegistry(ctx, o.ProtocolRegistry())
	ctx = generation.EnsureOfficialProtocolAdapter(ctx, config.InterfaceType)
	adapter, ok := generation.DeclarativeProtocolAdapterForContext(ctx, config.InterfaceType)
	if !ok {
		return nil, kernel.BadAuthRequest("该任务的请求协议不支持安全查询上游状态")
	}
	return func(queryCtx context.Context, t *model.Task, id string) (json.RawMessage, string, error) {
		if t == nil {
			return nil, "", taskapp.ErrMediaUnavailable
		}
		queryCtx = o.WithTask(queryCtx, *t)
		queryCtx = generation.WithProtocolRegistry(queryCtx, o.ProtocolRegistry())
		result, status, err := o.Engine.QueryProtocolVideoTask(queryCtx, input, adapter, id)
		if err != nil || result == nil {
			return nil, status, err
		}
		encoded, err := json.Marshal(result)
		return encoded, status, err
	}, nil
}

// decodeWire keeps the media provider wire on the exact media JSON rules:
// number precision is preserved and trailing tokens are rejected.
func decodeWire(raw json.RawMessage, target any) error {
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
