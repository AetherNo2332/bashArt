package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	taskapp "yingce/backend/internal/task/application"
	mediaadapter "yingce/backend/internal/taskadapters/media"
)

func decodeMediaJSON(raw json.RawMessage, target any) error {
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

// These constructors resolve the exact generation owner after both runtimes are
// composed. Missing generation is rejected; no standalone engine is substituted.
func mediaResolveConfig(get func() *generationRuntime) func(json.RawMessage) (json.RawMessage, error) {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		if get == nil {
			return nil, taskapp.ErrMediaUnavailable
		}
		runtime := get()
		if runtime == nil {
			return nil, taskapp.ErrMediaUnavailable
		}
		return mediaadapter.ResolveConfigRaw(runtime.ResolveConfig, raw)
	}
}

func mediaPrepareVideoQuery(get func() *generationRuntime) func(context.Context, json.RawMessage) (taskapp.MediaVideoQuery, error) {
	return func(ctx context.Context, raw json.RawMessage) (taskapp.MediaVideoQuery, error) {
		if get == nil {
			return nil, taskapp.ErrMediaUnavailable
		}
		runtime := get()
		if runtime == nil {
			return nil, taskapp.ErrMediaUnavailable
		}
		return mediaadapter.PrepareVideoQuery(mediaadapter.VideoQueryOptions{
			Resolve:          runtime.ResolveConfig,
			WithTask:         runtime.WithTask,
			ProtocolRegistry: runtime.svc.PluginApplication.ProtocolRegistry,
			Engine:           runtime.Engine(),
		}, ctx, raw)
	}
}
