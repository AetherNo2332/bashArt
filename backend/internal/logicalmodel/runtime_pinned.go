package logicalmodel

import (
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func pinnedRouteFromPreparedTask(task *model.Task, order *model.BillingOrder) *PinnedRoute {

	if task == nil || strings.TrimSpace(task.LogicalModelID) == "" {

		return nil

	}

	priceTierID := ""

	if order != nil {

		priceTierID = strings.TrimSpace(order.PriceTierID)

	}

	if priceTierID == "" && strings.TrimSpace(task.InputJSON) != "" {

		var input map[string]any

		if decodeRuntimeJSON([]byte(task.InputJSON), &input) == nil {

			if cfg, ok := input["config"].(map[string]any); ok {

				priceTierID = strings.TrimSpace(runtimeString(cfg["priceTierId"]))

			}

		}

	}

	return &PinnedRoute{

		LogicalModelID: strings.TrimSpace(task.LogicalModelID),

		LogicalModelRevisionID: strings.TrimSpace(task.LogicalModelRevisionID),

		RouteID: strings.TrimSpace(task.RouteID),

		ChannelModelID: strings.TrimSpace(task.ChannelModelID),

		PriceTierID: priceTierID,
	}

}

func (s *Runtime) resolvePinnedLogicalModel(access *Access, logicalModelID string, intent Intent, pinned PinnedRoute) (*RoutedModel, error) {

	snapshot, err := s.routeCatalogSnapshot()

	if err != nil {

		return nil, err

	}

	cached, ok := snapshot.Models[strings.TrimSpace(logicalModelID)]

	if !ok {

		return nil, kernel.BadAuthRequest("所选模型不可用")

	}

	if pinned.LogicalModelRevisionID == "" || cached.Revision.ID != pinned.LogicalModelRevisionID {

		return nil, creationConflict("模型版本已更新，请刷新报价并重新批准；未提交任务")

	}

	intent = ResolveIntent(cached.ProductSpec, intent, cached.Defaults)

	if parameters := cached.ProductSpec.ImageParameters; parameters != nil {

		if _, err := generation.ResolveImageParameterValues(parameters, intent.Options); err != nil {

			return nil, err

		}

	}

	if match := MatchCapability(cached.ProductSpec, intent); !match.Matched {

		return nil, CapabilityMismatchError(match)

	}

	eligible := s.eligibleLogicalRoutes(access, cached.Routes, intent, nil, cached.Model.PricePolicy == "channel")

	selected, found := findPinnedLogicalRoute(eligible, pinned)

	if !found {

		return nil, creationConflict("已批准的模型供应线路已变化或暂不可用，请刷新报价并重新批准；未提交任务")

	}

	var priceTier *model.ChannelModelPriceTier

	if cached.Model.PricePolicy == "channel" {

		priceTier = PriceTierForIntent(selected.ChannelModel, intent, selected.CapabilitySpec)

		if priceTier == nil {

			return nil, kernel.BadAuthRequest("当前模型尚未配置所选规格的价格")

		}

		if pinned.PriceTierID != "" && priceTier.ID != pinned.PriceTierID {

			return nil, creationConflict("模型价格档已变化，请刷新报价并重新批准；未提交任务")

		}

	} else if pinned.PriceTierID != "" {

		return nil, creationConflict("模型价格档已变化，请刷新报价并重新批准；未提交任务")

	}

	return &RoutedModel{

		LogicalModel: cached.Model,

		Revision: cached.Revision,

		Route: selected.Route,

		ChannelModel: selected.ChannelModel,

		CapabilitySpec: selected.CapabilitySpec,

		PriceTier: priceTier,

		Defaults: cached.Defaults,

		Intent: intent,
	}, nil

}

func findPinnedLogicalRoute(eligible []cachedLogicalRoute, pinned PinnedRoute) (cachedLogicalRoute, bool) {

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
