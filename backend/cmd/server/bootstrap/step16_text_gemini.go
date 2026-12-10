package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"log"
	"net/http"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/text/geminicache"
	"yingce/backend/internal/provider/transport"
	"yingce/backend/internal/repository"
)

type geminiCacheStore struct{ repo *repository.Repository }

func (s geminiCacheStore) Find(ctx context.Context, user, key string) (*model.CloudAgentGeminiCache, error) {
	row, err := s.repo.WithContext(ctx).GeminiCacheByKey(user, key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = textReplayError{err, geminicache.ErrNotFound}
	}
	return row, err
}
func (s geminiCacheStore) Upsert(ctx context.Context, row *model.CloudAgentGeminiCache) error {
	return s.repo.WithContext(ctx).UpsertGeminiCache(row)
}
func (s geminiCacheStore) DeleteIfResourceMatches(ctx context.Context, user, key, name string) (bool, error) {
	return s.repo.WithContext(ctx).DeleteGeminiCacheIfResourceMatches(user, key, name)
}
func newStep16GeminiCache(repo *repository.Repository, coordinator geminicache.Coordinator) (*geminicache.Runtime, error) {
	if repo == nil {
		return nil, geminicache.ErrUnavailable
	}
	return geminicache.NewRuntime(geminicache.Dependencies{Store: geminiCacheStore{repo}, Coordinator: coordinator})
}

// Capture Config directly: its private transport settings never cross JSON.
func newStep16GeminiExecution(runtime *geminicache.Runtime, client *transport.Client, engine *generation.Engine) func(context.Context, generation.Input, protocol.RequestSpec) ([]byte, error) {
	return func(ctx context.Context, input generation.Input, spec protocol.RequestSpec) ([]byte, error) {
		if runtime == nil || client == nil || engine == nil {
			return nil, geminicache.ErrUnavailable
		}
		config := input.Config
		raw, err := json.Marshal(spec)
		if err != nil {
			return nil, err
		}
		options := geminicache.Config{InterfaceType: config.InterfaceType, APIKey: config.APIKey, BaseURL: config.BaseURL, APIFormat: config.APIFormat, Model: config.Model, ChannelID: config.ChannelID, Headers: config.Headers}
		return runtime.Execute(ctx, options, raw, geminiCacheOperations(client, engine, config))
	}
}
func geminiCacheOperations(client *transport.Client, engine *generation.Engine, config generation.Config) geminicache.Operations {
	return geminicache.Operations{
		Create: func(ctx context.Context, body json.RawMessage) (geminicache.CacheResponse, error) {
			data, err := geminiCacheHTTP(ctx, client, config, http.MethodPost, "/cachedContents", body)
			if err != nil {
				return geminicache.CacheResponse{}, err
			}
			var response geminicache.CacheResponse
			if err := json.Unmarshal(data, &response); err != nil {
				return response, generation.ResponseDecodeError{Err: err}
			}
			return response, nil
		},
		Delete: func(ctx context.Context, name string) error {
			if err := geminicache.ValidateResourceName(name); err != nil {
				return err
			}
			_, err := geminiCacheHTTP(ctx, client, config, http.MethodDelete, "/"+name, nil)
			var httpErr generation.HTTPError
			if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusNotFound {
				return nil
			}
			return err
		},
		Execute: func(ctx context.Context, raw json.RawMessage) ([]byte, error) {
			var spec protocol.RequestSpec
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.UseNumber()
			if err := decoder.Decode(&spec); err != nil {
				return nil, err
			}
			return engine.ExecuteProtocolRequest(ctx, config, spec)
		},
		Warn: func(phase string, err error) {
			log.Printf("gemini agent prompt cache %s: reason=%s", phase, provider.SafeLogError(err))
		},
	}
}
func geminiCacheHTTP(ctx context.Context, client *transport.Client, config generation.Config, method, path string, raw json.RawMessage) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, provider.GeminiURL(config.BaseURL, path), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	outbound.ApplyOutboundHeaders(req, config.Headers)
	data, mime, err := client.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	if method == http.MethodPost && !json.Valid(data) {
		return nil, generation.ResponseDecodeError{Err: fmt.Errorf("接口返回非 JSON 内容：%s", mime)}
	}
	return data, nil
}
