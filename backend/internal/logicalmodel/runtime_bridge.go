package logicalmodel

import (
	"encoding/json"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/providercatalog"
)

func (s *Runtime) normalizeConfig(capability, protocolID, modelName string, c *generation.ModelCapabilityConfig) (*generation.ModelCapabilityConfig, error) {
	raw, e := json.Marshal(c)
	if e != nil {
		return nil, e
	}
	raw, e = s.deps.NormalizeCapability(capability, protocolID, modelName, raw)
	if e != nil {
		return nil, e
	}
	var next *generation.ModelCapabilityConfig
	e = decodeRuntimeJSON(raw, &next)
	return next, e
}

func (s *Runtime) normalizedChannelModelCapability(m *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
	var r *providercatalog.CapabilityRecord
	if m != nil {
		r = &providercatalog.CapabilityRecord{Capability: m.Capability, ConfigJSON: m.CapabilityConfigJSON, Protocol: string(m.Protocol), ProviderModelKey: m.ProviderModelKey, ModelKey: m.ModelKey}
	}
	return providercatalog.NormalizedChannelModelCapability(r, func(a, b, c string, v *generation.ModelCapabilityConfig, _ ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
		return s.normalizeConfig(a, b, c, v)
	})
}

func channelModelCapabilitySpec(m model.ChannelModel, s *Runtime) (CapabilitySpec, error) {
	return ChannelModelCapabilitySpec(m, s.normalizeConfig)
}

func channelModelDefaultOptions(m model.ChannelModel, c CapabilitySpec, s *Runtime) (map[string]any, error) {
	return ChannelModelDefaultOptions(m, c, s.normalizeConfig)
}

type runtimeCapabilities struct{ runtime *Runtime }

func (p runtimeCapabilities) NormalizeSpec(s CapabilitySpec) (CapabilitySpec, error) {
	return generation.NormalizeCapabilitySpec(s)
}

func (p runtimeCapabilities) DecodeSpec(s string) (CapabilitySpec, error) {
	return generation.DecodeCapabilitySpec(s)
}

func (p runtimeCapabilities) DecodeDefaults(s string, c CapabilitySpec) (map[string]any, error) {
	return DecodeLogicalDefaults(s, c)
}

func (p runtimeCapabilities) SpecForChannelModel(m model.ChannelModel) (CapabilitySpec, error) {
	return channelModelCapabilitySpec(m, p.runtime)
}

func (p runtimeCapabilities) DefaultsForChannelModel(m model.ChannelModel, c CapabilitySpec) (map[string]any, error) {
	return channelModelDefaultOptions(m, c, p.runtime)
}

func (p runtimeCapabilities) ProjectImageSpec(s CapabilitySpec, r []CapabilitySpec) CapabilitySpec {
	return EffectiveImageParameterSpec(s, r)
}

func (s *Runtime) domainService() *Service { return NewService(s.repo, runtimeCapabilities{s}) }

func (s *Runtime) taskValidator() *generation.TaskValidator {
	return &generation.TaskValidator{Lookup: func(channel, key string) (*generation.TaskModelFacts, error) {
		m, e := s.repo.ChannelModelByKey(channel, key)
		if e != nil {
			return nil, e
		}
		if m == nil {
			return nil, ErrNotFound
		}
		return &generation.TaskModelFacts{CapabilityConfigJSON: m.CapabilityConfigJSON, Protocol: string(m.Protocol), ProviderModelKey: m.ProviderModelKey, ModelKey: m.ModelKey}, nil
	}, Normalize: s.deps.NormalizeCapability, ValidateThinking: s.deps.ValidateThinking, ValidateWorkflow: s.deps.ValidateWorkflow}
}

func (s *Runtime) validateTaskCapability(input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return kernel.BadAuthRequest("任务输入格式无效")
	}
	next, validationErr := s.taskValidator().ValidateTaskCapability(raw)
	if e := replaceRuntimeInput(input, next); e != nil {
		return e
	}
	return validationErr
}

func replaceRuntimeInput(input map[string]any, raw json.RawMessage) error {
	var next map[string]any
	if e := decodeRuntimeJSON(raw, &next); e != nil {
		return e
	}
	for key := range input {
		delete(input, key)
	}
	for key, v := range next {
		input[key] = v
	}
	return nil
}

func (s *Runtime) protectTaskSecrets(input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return e
	}
	next, e := s.deps.ProtectTaskSecrets(raw)
	if len(next) > 0 {
		if writeErr := replaceRuntimeInput(input, next); writeErr != nil {
			return writeErr
		}
	}
	return e
}

func (s *Runtime) resolveSystemChannelModelSelection(a *Access, input map[string]any, kind, operation string) (map[string]any, error) {
	if a == nil || a.ResolveSelection == nil {
		return input, ErrRuntimeUnavailable
	}
	raw, e := json.Marshal(input)
	if e != nil {
		return input, e
	}
	next, e := a.ResolveSelection(raw, kind, operation)
	if len(next) > 0 {
		if writeErr := replaceRuntimeInput(input, next); writeErr != nil {
			return input, writeErr
		}
	}
	return input, e
}

func (s *Runtime) estimateTaskBilling(userID string, input map[string]any, capability string) billing.TokenEstimate {
	raw, e := json.Marshal(input)
	if e != nil {
		return billing.TokenEstimate{Err: e}
	}
	return s.deps.EstimateTaskBilling(userID, raw, capability)
}

func (s *Runtime) createDirectTaskAttempt(t *model.Task) (*model.RouteAttempt, error) {
	return s.deps.CreateDirectAttempt(t)
}

func (s *Runtime) appendAdminAudit(a *model.User, action, kind, id, summary string, meta map[string]any) error {
	raw, e := json.Marshal(meta)
	if e != nil {
		return e
	}
	return s.deps.AppendAudit(a, action, kind, id, summary, raw)
}

func (s *Runtime) newAdminAuditEvent(a *model.User, action, kind, id, summary string, meta map[string]any) (*model.AdminAuditEvent, error) {
	raw, e := json.Marshal(meta)
	if e != nil {
		return nil, e
	}
	return s.deps.NewAudit(a, action, kind, id, summary, raw)
}
