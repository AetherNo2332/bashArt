package application

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

func (r *Runtime) prepareRoute(userID string, req TaskIntent, a SubmissionAuthority, kind string, input map[string]any) (*taskmod.Routing, map[string]any, error) {
	route, err := resolveExplicitTaskRouteKind(req, input)
	if err != nil {
		return nil, input, err
	}
	if route == "workflow" {
		return nil, input, r.effects.RequireWorkflow(userID, inputProtocol(input))
	}
	frontend, err := r.effects.FeatureEnabled("frontendModels")
	if err != nil {
		return nil, input, err
	}
	if frontend && !systemChannel(input) && !customChannel(input) {
		return r.prepareLogicalRoute(userID, req, a, kind, input)
	}
	if strings.TrimSpace(req.LogicalModelID) != "" {
		return nil, input, kernel.ModelCatalogMismatch("模型目录已更新，请重新选择")
	}
	if customChannel(input) {
		return nil, input, nil
	}
	access, err := r.effects.ModelAccess(userID)
	if err != nil {
		return nil, input, err
	}
	next, err := r.resolveSystemChannelModelSelection(access, input, kind, req.Operation, a.Preparation)
	return nil, next, err
}

func (r *Runtime) PrepareModelRoute(user string, intent TaskIntent, authority SubmissionAuthority, kind string) (*taskmod.Routing, json.RawMessage, error) {
	if r == nil {
		return nil, nil, ErrUnavailable
	}
	input, err := decodeObject(intent.Input)
	if err != nil {
		return nil, nil, err
	}
	routing, next, routeErr := r.prepareRoute(user, intent, authority, kind, input)
	raw, err := json.Marshal(next)
	if err != nil {
		return nil, nil, err
	}
	return routing, raw, routeErr
}

// SystemChannelSelectionRaw consumes the caller's authorized group snapshot.
// It never re-reads membership while a quote or catalog selection is running.
func (r *Runtime) SystemChannelSelectionRaw(access *logicalmodel.Access, raw json.RawMessage, kind, operation string) (json.RawMessage, error) {
	if r == nil {
		return nil, ErrUnavailable
	}
	selection, err := NewSystemSelection(r.store, r.models.NormalizedChannelModelCapabilityRaw)
	if err != nil {
		return nil, err
	}
	return selection.ResolveRaw(access, raw, kind, operation)
}
func (r *Runtime) prepareLogicalRoute(user string, req TaskIntent, a SubmissionAuthority, kind string, input map[string]any) (*taskmod.Routing, map[string]any, error) {
	id := strings.TrimSpace(req.LogicalModelID)
	if id == "" {
		return nil, input, kernel.InvalidModelSelection("前台模型模式下必须指定 logicalModelId")
	}
	intent := logicalmodel.IntentFromTaskInput(input, kind, req.Operation)
	raw, err := json.Marshal(intent)
	if err != nil {
		return nil, input, err
	}
	var pinned *logicalmodel.PinnedRoute
	if a.Preparation != nil {
		pinned = a.Preparation.PinnedRoute
	}
	state, err := r.models.ResolveTaskLogicalModelRaw(user, id, raw, pinned)
	if err != nil {
		return nil, input, err
	}
	routed, err := logicalmodel.DecodeRoutedState(state)
	if err != nil {
		return nil, input, err
	}
	if generation.NormalizeCapability(routed.Intent.Capability) == "image" && routed.Intent.Options != nil {
		input["capabilityOptions"] = maps.Clone(routed.Intent.Options)
	}
	if a.Preparation != nil {
		a.Preparation.Routed = state
		a.Preparation.ChannelID = routed.ChannelModel.ChannelID
		a.Preparation.ChannelModelID = routed.ChannelModel.ID
		var wire logicalmodel.StateRoutedWire
		if err := logicalmodel.DecodeStateJSON(state, &wire); err != nil {
			return nil, input, err
		}
		a.Preparation.ChannelModel, err = json.Marshal(wire.Channel)
		if err != nil {
			return nil, input, err
		}
	}
	p := &taskmod.Routing{LogicalModelID: routed.LogicalModel.ID, LogicalModelRevisionID: routed.Revision.ID, RouteID: routed.Route.ID, ChannelModelID: routed.ChannelModel.ID, Code: routed.LogicalModel.Code, Provider: "managed", Run: 1}
	return p, applyRoutedProviderSelection(input, routed), nil
}
func (r *SystemSelection) channelModel(channel, key string) (*model.ChannelModel, json.RawMessage, error) {
	raw, err := r.store.ChannelModelState(channel, key)
	if err != nil {
		return nil, nil, err
	}
	var wire logicalmodel.StateChannelWire
	if err := logicalmodel.DecodeStateJSON(raw, &wire); err != nil {
		return nil, nil, err
	}
	value := logicalmodel.ChannelModelFromState(wire)
	return &value, raw, nil
}
func (r *SystemSelection) normalizedCapability(m *model.ChannelModel, state json.RawMessage) (*generation.ModelCapabilityConfig, error) {
	var wire logicalmodel.StateChannelWire
	if err := logicalmodel.DecodeStateJSON(state, &wire); err != nil {
		return nil, err
	}
	envelope, err := json.Marshal(struct {
		*model.ChannelModel
		RuntimeState *logicalmodel.StateChannelWire `json:"runtimeState,omitempty"`
	}{m, &wire})
	if err != nil {
		return nil, err
	}
	next, err := r.normalize(envelope)
	if err != nil {
		return nil, err
	}
	var value *generation.ModelCapabilityConfig
	err = logicalmodel.DecodeStateJSON(next, &value)
	return value, err
}
func recordPreparedSystemChannel(channel model.ModelChannel, m *model.ChannelModel, state json.RawMessage, prep ...*Preparation) {
	if len(prep) == 0 || prep[0] == nil {
		return
	}
	p := prep[0]
	p.ChannelID = channel.ID
	p.ChannelModelID = m.ID
	p.ChannelModel = state
	p.ChannelUpdatedAt = channel.UpdatedAt
	p.ModelUpdatedAt = m.UpdatedAt
}
func optionString(input map[string]any, key string) string {
	value := input[key]
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}
func capabilityOptionsFromConfig(capability string, config map[string]any, declared map[string]generation.OptionConstraint) map[string]any {
	options := map[string]any{}
	if capability == "image" {
		if values, ok := config["imageParameters"].(map[string]any); ok {
			return maps.Clone(values)
		}
	}
	for key, value := range config {
		canonical := generation.CanonicalCapabilityOptionName(key)
		if !generation.IsCapabilityOptionFor(capability, canonical) || value == nil || strings.TrimSpace(fmt.Sprint(value)) == "" {
			continue
		}
		if declared != nil {
			if _, ok := declared[canonical]; !ok {
				continue
			}
		}
		options[canonical] = value
	}
	return options
}
