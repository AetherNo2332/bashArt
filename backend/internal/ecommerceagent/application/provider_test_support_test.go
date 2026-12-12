package application

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	textprovider "yingce/backend/internal/provider/text"
)

// Only the model selection methods are exercised by the provider rule tests.
type providerTestStore struct {
	StoreTxPort
	models map[string]*model.ChannelModel
}

func (s providerTestStore) ChannelModel(id string) (json.RawMessage, error) {
	row := s.models[id]
	if row == nil {
		return nil, ErrNotFound
	}
	return json.Marshal(struct {
		ID, ChannelID, ModelKey, ProviderModelKey, Capability string
		Protocol                                              model.ChannelInterfaceType
		Enabled, PriceConfigured                              bool
		CapabilityConfigJSON                                  string
	}{row.ID, row.ChannelID, row.ModelKey, row.ProviderModelKey, row.Capability, row.Protocol, row.Enabled, row.PriceConfigured, row.CapabilityConfigJSON})
}
func (s providerTestStore) ChannelModelByKey(channel, key string) (json.RawMessage, error) {
	for id, row := range s.models {
		if row.ChannelID == channel && row.ModelKey == key {
			return s.ChannelModel(id)
		}
	}
	return nil, ErrNotFound
}
func (s providerTestStore) SystemChannelsByIDs([]string, bool) ([]ChannelFacts, error) {
	return []ChannelFacts{{Enabled: true}}, nil
}

func providerTestRuntime(setting *ecommerceagent.AgentSetting, baseURL, key string, models ...*model.ChannelModel) *Runtime {
	store := providerTestStore{models: make(map[string]*model.ChannelModel)}
	for _, row := range models {
		store.models[row.ID] = row
	}
	return &Runtime{store: store, deps: Dependencies{
		AgentSetting:          func() (ecommerceagent.AgentSetting, error) { return *setting, nil },
		RequireUserAccess:     func(string) error { return nil },
		RequireChannelForUser: func(string, string) error { return nil },
		SystemChannel:         func(string) (ChannelConnection, error) { return ChannelConnection{BaseURL: baseURL, APIKey: key}, nil },
		ResolveProviderSnapshot: func(raw json.RawMessage) (json.RawMessage, error) {
			var cfg generation.Config
			if err := json.Unmarshal(raw, &cfg); err != nil {
				return nil, err
			}
			cfg.BaseURL, cfg.APIKey, cfg.InterfaceType = baseURL, key, "chat-completion"
			return json.Marshal(cfg)
		},
		NormalizedChannelModelCapabilityRaw: func(raw json.RawMessage) (json.RawMessage, error) {
			var facts selectedModel
			if err := json.Unmarshal(raw, &facts); err != nil {
				return nil, err
			}
			return json.RawMessage(facts.CapabilityConfigJSON), nil
		},
		RunTextJSON:      providerTestRunText,
		PostProviderForm: providerTestPostForm,
	}}
}

func providerTestPostForm(ctx context.Context, raw json.RawMessage, path, contentType string, body []byte) (json.RawMessage, error) {
	var cfg generation.Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(cfg.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= 300 {
		return nil, fmt.Errorf("test provider status %d", response.StatusCode)
	}
	return data, nil
}

func providerTestRunText(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var input generation.Input
	if err := decodeJSONUseNumber(raw, &input); err != nil {
		return nil, err
	}
	runner := textprovider.Runner{Host: textprovider.Host{
		PostJSON: func(ctx context.Context, cfg generation.Config, path string, body, target any) error {
			payload, err := json.Marshal(body)
			if err != nil {
				return err
			}
			config, err := json.Marshal(cfg)
			if err != nil {
				return err
			}
			response, err := providerTestPostForm(ctx, config, path, "application/json", payload)
			if err != nil {
				return err
			}
			return decodeJSONUseNumber(response, target)
		},
		ImageInputURL: func(media generation.Media) (string, error) { return media.DataURL, nil },
		StopReasons: textprovider.StopReasonHooks{
			ApplyStopReason: func(map[string]interface{}, string) {},
			ApplyStopFacts:  func(map[string]interface{}, bool, bool, bool) {},
		},
	}}
	result, err := runner.RunTextTask(ctx, input)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}
