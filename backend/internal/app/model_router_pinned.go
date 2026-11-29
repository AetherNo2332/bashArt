package app

import (
	"encoding/json"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

type creationTaskPreparation struct {
	Order            *model.BillingOrder
	Routed           *RoutedModel
	PinnedRoute      *pinnedLogicalRoute
	ChannelID        string
	ChannelModelID   string
	ChannelModel     *model.ChannelModel
	ChannelUpdatedAt time.Time
	ModelUpdatedAt   time.Time
}

// pinnedLogicalRoute pins the logical model revision, route, channel model, and
// price tier chosen during dry admission so approval/auto enqueue re-validates
// the exact approved supply path instead of randomly re-sampling weightedRoute.
type pinnedLogicalRoute struct {
	LogicalModelID         string `json:"logicalModelId,omitempty"`
	LogicalModelRevisionID string `json:"logicalModelRevisionId,omitempty"`
	RouteID                string `json:"routeId,omitempty"`
	ChannelModelID         string `json:"channelModelId,omitempty"`
	PriceTierID            string `json:"priceTierId,omitempty"`
}

func pinnedRouteFromPreparedTask(task *model.Task, order *model.BillingOrder) *pinnedLogicalRoute {
	if task == nil || strings.TrimSpace(task.LogicalModelID) == "" {
		return nil
	}
	priceTierID := ""
	if order != nil {
		priceTierID = strings.TrimSpace(order.PriceTierID)
	}
	if priceTierID == "" && strings.TrimSpace(task.InputJSON) != "" {
		var input map[string]any
		if json.Unmarshal([]byte(task.InputJSON), &input) == nil {
			if cfg, ok := input["config"].(map[string]any); ok {
				priceTierID = strings.TrimSpace(stringValue(cfg["priceTierId"]))
			}
		}
	}
	return &pinnedLogicalRoute{
		LogicalModelID:         strings.TrimSpace(task.LogicalModelID),
		LogicalModelRevisionID: strings.TrimSpace(task.LogicalModelRevisionID),
		RouteID:                strings.TrimSpace(task.RouteID),
		ChannelModelID:         strings.TrimSpace(task.ChannelModelID),
		PriceTierID:            priceTierID,
	}
}

func (s *Service) resolveTaskLogicalModel(access *userGroupAccess, logicalModelID string, intent ModelRequestIntent, prep ...*creationTaskPreparation) (*RoutedModel, error) {
	if len(prep) > 0 && prep[0] != nil && prep[0].PinnedRoute != nil &&
		strings.TrimSpace(prep[0].PinnedRoute.LogicalModelID) == strings.TrimSpace(logicalModelID) {
		return s.ResolvePinnedLogicalModel(access, logicalModelID, intent, *prep[0].PinnedRoute)
	}
	return s.ResolveLogicalModel(access, logicalModelID, intent)
}

// ResolvePinnedLogicalModel deterministically re-validates a previously selected
// logical model route against current catalog state, user group permissions,
// capability constraints, route health, and pricing without re-sampling weightedRoute.
func (s *Service) ResolvePinnedLogicalModel(access *userGroupAccess, logicalModelID string, intent ModelRequestIntent, pinned pinnedLogicalRoute) (*RoutedModel, error) {
	snapshot, err := s.routeCatalogSnapshot()
	if err != nil {
		return nil, err
	}
	cached, ok := snapshot.Models[strings.TrimSpace(logicalModelID)]
	if !ok {
		return nil, BadAuthRequest("所选模型不可用")
	}
	if pinned.LogicalModelRevisionID == "" || cached.Revision.ID != pinned.LogicalModelRevisionID {
		return nil, creationConflict("模型版本已更新，请刷新报价并重新批准；未提交任务")
	}
	intent = resolveModelRequestIntent(cached.ProductSpec, intent, cached.Defaults)
	if parameters := cached.ProductSpec.ImageParameters; parameters != nil {
		if _, err := resolveImageParameterValues(parameters, intent.Options); err != nil {
			return nil, err
		}
	}
	if match := MatchCapability(cached.ProductSpec, intent); !match.Matched {
		return nil, modelCapabilityMismatchError(match)
	}
	eligible := s.eligibleLogicalRoutes(access, cached.Routes, intent, nil, cached.Model.PricePolicy == "channel")
	selected, found := findPinnedLogicalRoute(eligible, pinned)
	if !found {
		return nil, creationConflict("已批准的模型供应线路已变化或暂不可用，请刷新报价并重新批准；未提交任务")
	}
	var priceTier *model.ChannelModelPriceTier
	if cached.Model.PricePolicy == "channel" {
		priceTier = channelModelPriceTierForIntent(selected.ChannelModel, intent, selected.CapabilitySpec)
		if priceTier == nil {
			return nil, BadAuthRequest("当前模型尚未配置所选规格的价格")
		}
		if pinned.PriceTierID != "" && priceTier.ID != pinned.PriceTierID {
			return nil, creationConflict("模型价格档已变化，请刷新报价并重新批准；未提交任务")
		}
	} else if pinned.PriceTierID != "" {
		return nil, creationConflict("模型价格档已变化，请刷新报价并重新批准；未提交任务")
	}
	return &RoutedModel{
		LogicalModel:   cached.Model,
		Revision:       cached.Revision,
		Route:          selected.Route,
		ChannelModel:   selected.ChannelModel,
		CapabilitySpec: selected.CapabilitySpec,
		PriceTier:      priceTier,
		Defaults:       cached.Defaults,
		Intent:         intent,
	}, nil
}

func findPinnedLogicalRoute(eligible []cachedLogicalRoute, pinned pinnedLogicalRoute) (cachedLogicalRoute, bool) {
	if pinned.RouteID == "" || pinned.ChannelModelID == "" {
		return cachedLogicalRoute{}, false
	}
	for _, route := range eligible {
		if route.Route.ID != pinned.RouteID || route.ChannelModel.ID != pinned.ChannelModelID {
			continue
		}
		return route, true
	}
	return cachedLogicalRoute{}, false
}
