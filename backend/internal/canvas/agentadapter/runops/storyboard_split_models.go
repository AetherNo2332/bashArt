package runops

import (
	"encoding/json"
	"fmt"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
)

type SplitSelection struct {
	LogicalModelID, ChannelID, ModelKey string
	Fallback                            bool
}
type SplitModel struct{ Key, Capability string }
type SplitModelReader interface {
	ResolveSplitSelection(token string) (SplitSelection, error)
	SplitChannelModels(channelID string) ([]SplitModel, error)
}

func ResolveSplitSelection(reader SplitModelReader, fields json.RawMessage, channel, key string) (SplitSelection, error) {
	var args map[string]any
	if err := json.Unmarshal(fields, &args); err != nil {
		return SplitSelection{}, err
	}
	if legacy := logicalmodel.FirstLegacySelectionFieldIn(args); legacy != "" {
		return SplitSelection{}, canvasruntime.CloudAgentFieldError(legacy, "model_query_required", "该字段已不再是模型选择方式；请先调用 model_list，再把返回的 selectionId 原样传入，或省略选择使用本轮文本模型")
	}
	selection := SplitSelection{ChannelID: channel, ModelKey: key, Fallback: true}
	if token := stringValue(args["selectionId"]); token != "" {
		if missing(reader) {
			return SplitSelection{}, ErrUnavailable
		}
		var err error
		selection, err = reader.ResolveSplitSelection(token)
		if err != nil {
			return SplitSelection{}, err
		}
		selection.Fallback = false
	} else if channel == "" || key == "" {
		return SplitSelection{}, kernel.InvalidModelSelection("本轮运行缺少系统渠道模型，无法回退拆镜；请重新发起运行或显式提供文本模型凭证")
	}
	if err := AssertSplitModel(reader, selection.ChannelID, selection.ModelKey, selection.Fallback); err != nil {
		return SplitSelection{}, err
	}
	return selection, nil
}
func AssertSplitModel(reader SplitModelReader, channel, key string, fallback bool) error {
	if channel == "" || key == "" {
		return nil
	}
	if missing(reader) {
		return ErrUnavailable
	}
	models, err := reader.SplitChannelModels(channel)
	if err != nil {
		return err
	}
	for _, item := range models {
		if item.Key != key {
			continue
		}
		if analytics.NormalizeCapability(item.Capability) == "text" {
			return nil
		}
		if fallback {
			return kernel.InvalidModelSelection(fmt.Sprintf("本轮运行的渠道模型 %s 能力是 %s，不支持文本拆镜；请确认写作模型，或显式提供文本模型凭证", key, item.Capability))
		}
		return canvasruntime.CloudAgentFieldError("selectionId", "capability_mismatch", fmt.Sprintf("拆镜使用文本模型：渠道模型 %s 的能力是 %s；请省略模型选择由服务端使用本轮文本模型，或改用文本模型凭证", key, item.Capability))
	}
	return kernel.InvalidModelSelection(fmt.Sprintf("渠道模型 %s 不存在或已停用，无法用于拆镜；请省略模型选择由服务端使用本轮文本模型", key))
}
