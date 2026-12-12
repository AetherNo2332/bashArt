package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"time"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrUnavailable = errors.New("ecommerce agent runtime: dependencies are unavailable")
var ErrNotFound = errors.New("ecommerce agent record not found")
var ErrInsufficientCredits = errors.New("ecommerce agent insufficient credits")
var ErrTaskControlUnavailable = errors.New("ecommerce task control: grantor is not configured")
var ErrSubmissionTarget = errors.New("ecommerce task control: submission project is missing or mismatched")

type Runtime struct {
	store StoreTxPort
	deps  Dependencies
}

// decodeJSONUseNumber keeps boundary payloads lossless when they contain
// metadata or provider results with integers wider than float64's exact range.
// A second decode makes concatenated JSON documents fail closed instead of
// silently accepting the first value.
func decodeJSONUseNumber(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return errors.New("JSON contains trailing data")
		}
		return err
	}
	return nil
}

func dependencyMissing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}
func dependenciesReady(d Dependencies) bool {
	values := []any{d.Store, d.RequireFeature, d.ImportImage, d.OpenResource, d.UploadImage, d.SystemChannel, d.AgentSetting, d.RequireUserAccess, d.RequireChannelForUser, d.ResolveLogicalModelRaw, d.ResolveProviderSnapshot, d.NormalizedChannelModelCapabilityRaw, d.RunTextJSON, d.PostProviderForm, d.NewEcommerceBillingDraft, d.MarkBillingRunning, d.RegisterActiveTask, d.UnregisterActiveTask, d.CancelActiveTask, d.TaskPrincipal, d.GrantForTarget}
	for _, value := range values {
		if dependencyMissing(value) {
			return false
		}
	}
	return true
}
func New(d Dependencies) (*Runtime, error) {
	if !dependenciesReady(d) {
		return nil, kernel.WrapAppError(503, "电商 Agent 服务未配置", ErrUnavailable)
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Runtime{store: d.Store, deps: d}, nil
}
func (s *Runtime) ready() error {
	if s == nil || !dependenciesReady(s.deps) {
		return kernel.WrapAppError(503, "电商 Agent 服务未配置", ErrUnavailable)
	}
	return nil
}

// selectedModel is private: the public storage port carries JSON, so recursive
// model map and GORM fields never become a cross-package protocol.
type selectedModel struct {
	ID, ChannelID, ModelKey, ProviderModelKey, Capability string
	Protocol                                              model.ChannelInterfaceType
	Enabled, PriceConfigured                              bool
	DeletedAt                                             struct{ Valid bool }
	CapabilityConfigJSON                                  string
	PriceTiers                                            []struct{ ID, ProviderModelKey string }
	source                                                json.RawMessage
}

func decodeSelected(raw json.RawMessage, err error) (*selectedModel, error) {
	if err != nil {
		return nil, err
	}
	var value selectedModel
	if err := decodeJSONUseNumber(raw, &value); err != nil {
		return nil, err
	}
	value.source = raw
	return &value, nil
}
func (s *Runtime) channelModel(id string) (*selectedModel, error) {
	return decodeSelected(s.store.ChannelModel(id))
}
func (s *Runtime) channelModelByKey(channel, key string) (*selectedModel, error) {
	return decodeSelected(s.store.ChannelModelByKey(channel, key))
}
func (s *Runtime) systemChannelsByIDs(ids []string, disabled bool) ([]ChannelFacts, error) {
	return s.store.SystemChannelsByIDs(ids, disabled)
}
func (s *Runtime) normalizedCapability(selected *selectedModel) (*generation.ModelCapabilityConfig, error) {
	raw, err := s.deps.NormalizedChannelModelCapabilityRaw(selected.source)
	if err != nil {
		return nil, err
	}
	var result *generation.ModelCapabilityConfig
	if err := decodeJSONUseNumber(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}
func (s *Runtime) resolveProviderConfig(config generation.Config) (generation.Config, error) {
	raw, err := json.Marshal(config)
	if err != nil {
		return config, err
	}
	raw, err = s.deps.ResolveProviderSnapshot(raw)
	if err != nil {
		return config, err
	}
	var value generation.Config
	if err := decodeJSONUseNumber(raw, &value); err != nil {
		return config, err
	}
	return value, nil
}
func (s *Runtime) runTextTask(ctx context.Context, input generation.Input) (map[string]any, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	raw, err = s.deps.RunTextJSON(ctx, raw)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err := decodeJSONUseNumber(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}
func (s *Runtime) postForm(ctx context.Context, config generation.Config, path, contentType string, body []byte) (json.RawMessage, error) {
	raw, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	return s.deps.PostProviderForm(ctx, raw, path, contentType, body)
}
func (s *Runtime) agentSetting() (ecommerceagent.AgentSetting, error) { return s.deps.AgentSetting() }
func stringValue(value any) string                                    { v, _ := value.(string); return v }

func (s *Runtime) resolveLogicalText(userID, logicalID string) (*selectedModel, error) {
	raw, err := s.deps.ResolveLogicalModelRaw(userID, logicalID, json.RawMessage(`{"capability":"text","inputs":{"image":1}}`))
	return decodeSelected(raw, err)
}
