package runops

import (
	"errors"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

type NodeSelection struct{ LogicalModelID, ChannelModelID, ChannelID, ModelKey string }
type NodeRecord struct {
	canvasruntime.NodeModelRecord
	Enabled    bool
	Capability string
}
type NodeSelectionReader interface {
	ResolveNodeSelection(token string) (NodeSelection, error)
	NodeRecord(id string) (NodeRecord, error)
}

func ResolveNodeModel(reader NodeSelectionReader, token, mode string) (*canvasruntime.NodeModelRecord, error) {
	if missing(reader) {
		return nil, canvasruntime.CloudAgentFieldError("model", "model_query_required", "节点选模缺少服务上下文，请重新查询模型")
	}
	selection, err := reader.ResolveNodeSelection(token)
	if err != nil {
		var field *canvasruntime.FieldArgumentError
		if errors.As(err, &field) {
			return nil, canvasruntime.NewFieldArgumentError(err, "model", field.Issue)
		}
		return nil, err
	}
	record, err := reader.NodeRecord(selection.ChannelModelID)
	if err != nil {
		return nil, err
	}
	if !record.Enabled || record.ChannelID != selection.ChannelID || record.ModelKey != selection.ModelKey {
		return nil, canvasruntime.CloudAgentFieldError("model", "model_query_required", "模型记录在解析期间发生变化，请重新查询")
	}
	if mode == "" || record.Capability != mode {
		return nil, canvasruntime.CloudAgentFieldError("model", "capability_mismatch", "所选模型不适用于目标节点的生成模式，请按节点类型重新查询 model_list")
	}
	return &record.NodeModelRecord, nil
}
