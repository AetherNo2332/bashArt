package app

import (
	"errors"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/repository"
)

type cloudAgentNodeModels = canvasruntime.NodeModels

type cloudAgentNodeModelHost struct {
	service *Service
	repo    *repository.Repository
	userID  string
}

func newCloudAgentNodeModels(service *Service, repo *repository.Repository, userID string) *cloudAgentNodeModels {
	var host canvasruntime.NodeModelHost
	if service != nil {
		host = &cloudAgentNodeModelHost{service: service, repo: repo, userID: userID}
	}
	projection := newCloudAgentNodeProjectionHost(repo, userID, service)
	return canvasruntime.NewNodeModels(host, projection)
}

func firstCloudAgentNodeModels(models []*cloudAgentNodeModels) *cloudAgentNodeModels {
	if len(models) > 0 {
		return models[0]
	}
	return nil
}

func (m *cloudAgentNodeModelHost) Resolve(token, mode string) (*canvasruntime.NodeModelRecord, error) {
	if m == nil || m.service == nil || m.repo == nil {
		return nil, cloudAgentModelQueryRequired("model", "节点选模缺少服务上下文，请重新查询模型")
	}
	selection, err := m.service.resolveCloudAgentSelectionID(m.userID, token, m.repo)
	if err != nil {
		var field *canvasruntime.FieldArgumentError
		if errors.As(err, &field) {
			return nil, cloudAgentFieldError("model", field.Issue, err.Error())
		}
		return nil, err
	}
	record, err := m.repo.ChannelModel(selection.ChannelModelID)
	if err != nil {
		return nil, err
	}
	if !record.Enabled || record.ChannelID != selection.ChannelID || record.ModelKey != selection.ChannelModelKey {
		return nil, cloudAgentModelQueryRequired("model", "模型记录在解析期间发生变化，请重新查询")
	}
	if mode == "" || record.Capability != mode {
		return nil, cloudAgentFieldError("model", "capability_mismatch", "所选模型不适用于目标节点的生成模式，请按节点类型重新查询 model_list")
	}
	return &canvasruntime.NodeModelRecord{
		ID: record.ID, ChannelID: record.ChannelID, ModelKey: record.ModelKey,
		DisplayName: record.DisplayName, ChannelLabel: record.ChannelLabel,
	}, nil
}

func (m *cloudAgentNodeModelHost) IssueSelectionID(channelModelID string) (string, error) {
	return m.service.issueCloudAgentSelectionID(m.userID, cloudAgentSelection{ChannelModelID: channelModelID})
}

func (m *cloudAgentNodeModelHost) ChannelModelByKey(channelID, modelKey string) (*canvasruntime.NodeModelRecord, error) {
	if m == nil || m.repo == nil {
		return nil, cloudAgentModelQueryRequired("model", "节点选模缺少服务上下文，请重新查询模型")
	}
	record, err := m.repo.ChannelModelByKey(channelID, modelKey)
	if err != nil {
		return nil, err
	}
	return &canvasruntime.NodeModelRecord{
		ID: record.ID, ChannelID: record.ChannelID, ModelKey: record.ModelKey,
		DisplayName: record.DisplayName, ChannelLabel: record.ChannelLabel,
	}, nil
}

func (m *cloudAgentNodeModelHost) IsMissing(err error) bool {
	return m.repo.IsMissing(err)
}

var applyCloudAgentNodePatch = canvasruntime.ApplyCloudAgentNodePatch
var normalizeCloudAgentNodeModelPatch = canvasruntime.NormalizeCloudAgentNodeModelPatch
var cloudAgentNodeModelPatchSchema = canvasruntime.CloudAgentNodeModelPatchSchema
var cloudAgentNodeModelMode = canvasruntime.CloudAgentNodeModelMode
var cloudAgentStoredNodeSelection = canvasruntime.CloudAgentStoredNodeSelection

var _ canvasruntime.NodeModelHost = (*cloudAgentNodeModelHost)(nil)
