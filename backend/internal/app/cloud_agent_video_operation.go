package app

import (
	"encoding/json"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/providercatalog"
)

// cloudAgentVideoOperation keeps the Agent-facing name; the reference-to-
// operation rules live in the generation capability.
func cloudAgentVideoOperation(operations []string, defaultOperation string, images, videos, audios int) string {
	return generation.SelectVideoOperation(operations, defaultOperation, images, videos, audios)
}

// cloudAgentVideoCatalogMatches 让 Agent 的模型目录只列出能处理当前参考素材的视频模型。
// 目录查询不知道首尾帧，按普通参考判断；之后传首尾帧时仍由 CreateTask 的统一准入校验。
func cloudAgentVideoCatalogMatches(intent *logicalmodel.Intent, operations []string, defaultOperation string) bool {
	return intent == nil || intent.Capability != "video" || cloudAgentVideoOperation(operations, defaultOperation, intent.Inputs["image"], intent.Inputs["video"], intent.Inputs["audio"]) != ""
}

func (s *Service) resolveCloudAgentMediaOperation(a cloudAgentMediaArgs, refs map[string]any) (string, error) {
	if a.Mode != "video" {
		return cloudAgentMediaOperation(a.Mode, refs), nil
	}
	if a.VideoStartFrameNodeID != "" || a.VideoEndFrameNodeID != "" {
		// 显式帧已确定操作；模型是否接受该操作仍由后续统一准入校验。
		return "image_to_video", nil
	}
	var operations []string
	defaultOperation := ""
	if a.LogicalModelID != "" {
		snapshot, err := agentRouteCatalog(s.ModelRuntime)
		if err != nil {
			return "", err
		}
		cached, exists := snapshot.Models[a.LogicalModelID]
		if !exists {
			return "", kernel.InvalidModelSelection("指定的逻辑模型不存在")
		}
		operations = cached.ProductSpec.Operations
	} else {
		item, err := s.repo.ChannelModelByKey(a.ChannelID, a.ChannelModelKey)
		if err != nil {
			return "", kernel.InvalidModelSelection("指定的模型不存在")
		}
		profile, err := agentNormalizedCapability(s.ModelRuntime, item)
		if err != nil {
			return "", err
		}
		if profile == nil || profile.Video == nil {
			return "", kernel.ModelCapabilityNotSupported("所选模型与视频生成能力不匹配")
		}
		operations, defaultOperation = profile.Video.Operations, profile.Video.DefaultOperation
	}
	operation := cloudAgentVideoOperation(operations, defaultOperation, lenAnySlice(refs["referenceImages"]), lenAnySlice(refs["referenceVideos"]), lenAnySlice(refs["referenceAudios"]))
	if operation == "" {
		return "", cloudAgentFieldError("logicalModelId", "unsupported_value", "所选视频模型不支持当前参考素材")
	}
	return operation, nil
}

func agentRouteCatalog(runtime *logicalmodel.Runtime) (*logicalmodel.CatalogSnapshot, error) {
	if runtime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, err := runtime.RouteCatalogStateRaw()
	if err != nil {
		return nil, err
	}
	return logicalmodel.DecodeRouteCatalogState(raw)
}

// Agent consumers decode the owning model runtime's complete state projection.
func agentModelCatalog(s *Service, access *logicalmodel.Access) (*providercatalog.ModelCatalogResponse, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, err := s.ModelRuntime.ModelCatalogStateRaw(access, nil)
	if err != nil {
		return nil, err
	}
	return logicalmodel.DecodeCatalogState(raw)
}
func agentPublicLogicalModels(s *Service, access *logicalmodel.Access) ([]logicalmodel.PublicLogicalModel, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, err := s.ModelRuntime.PublicLogicalModelsStateRaw(access, nil)
	if err != nil {
		return nil, err
	}
	var values []logicalmodel.PublicLogicalModel
	err = logicalmodel.DecodeStateJSON(raw, &values)
	return values, err
}

func agentNormalizedCapability(runtime *logicalmodel.Runtime, item *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
	if runtime == nil || item == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	state := logicalmodel.StateChannelWire{Record: *item, CapabilityJSON: item.CapabilityConfigJSON, Deleted: item.DeletedAt.Valid, DeletedAt: item.DeletedAt.Time}
	for _, tier := range item.PriceTiers {
		state.Tiers = append(state.Tiers, logicalmodel.StateTierWire{Record: tier, SelectorJSON: tier.SelectorJSON, Cost: tier.CostPricing, Deleted: tier.DeletedAt.Valid, DeletedAt: tier.DeletedAt.Time})
	}
	raw, err := json.Marshal(struct {
		*model.ChannelModel
		RuntimeState *logicalmodel.StateChannelWire `json:"runtimeState,omitempty"`
	}{item, &state})
	if err != nil {
		return nil, err
	}
	raw, err = runtime.NormalizedChannelModelCapabilityRaw(raw)
	if err != nil {
		return nil, err
	}
	var profile *generation.ModelCapabilityConfig
	err = logicalmodel.DecodeStateJSON(raw, &profile)
	return profile, err
}

func cloudAgentVisionNumber(value any) float64 {
	switch raw := value.(type) {
	case int:
		return float64(raw)
	case int64:
		return float64(raw)
	case float64:
		return raw
	case float32:
		return float64(raw)
	default:
		return 0
	}
}

func (s *Service) cloudAgentVisionBatchBudget(req CloudAgentRequest) (cloudAgentVisionBatchBudget, error) {
	if s == nil || s.repo == nil || req.ChannelID == "" || req.ChannelModelKey == "" {
		return cloudAgentVisionBatchBudget{}, kernel.BadAuthRequest("看图需要指定支持图片输入的渠道模型")
	}
	channelModel, err := s.repo.ChannelModelByKey(req.ChannelID, req.ChannelModelKey)
	if err != nil || channelModel == nil {
		return cloudAgentVisionBatchBudget{}, kernel.BadAuthRequest("看图渠道模型不可用")
	}
	config, err := agentNormalizedCapability(s.ModelRuntime, channelModel)
	if err != nil || config == nil || config.Text == nil {
		return cloudAgentVisionBatchBudget{}, kernel.BadAuthRequest("当前模型未声明图片输入能力")
	}
	images, cost := config.Text.VisionMaxBatchImages, config.Text.VisionMaxBatchCost
	if images <= 0 {
		images = 4
	}
	if config.Text.References.MaxImages > 0 {
		images = min(images, config.Text.References.MaxImages)
	}
	if cost <= 0 {
		cost = 16
	}
	return cloudAgentVisionBatchBudget{MaxImages: images, MaxCost: cost}, nil
}
