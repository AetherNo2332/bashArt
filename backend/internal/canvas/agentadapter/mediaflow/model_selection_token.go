package mediaflow

import (
	"errors"
	"strings"

	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/logicalmodel"
)

func cloudAgentModelQueryRequired(field, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "请重新调用 model_list 取得新的 selectionId 后再提交"
	}
	return cloudAgentFieldError(field, "model_query_required", message)
}

func (s *Runtime) issueCloudAgentSelectionID(userID string, selection Selection) (string, error) {
	key, err := s.deps.Models.SigningKey()
	if err != nil {
		return "", err
	}
	return logicalmodel.IssueSelectionToken(userID, selection.ChannelModelID, key)
}

func (s *Runtime) resolveCloudAgentSelectionID(userID, token string) (Selection, error) {
	key, err := s.deps.Models.SigningKey()
	if err != nil {
		return Selection{}, err
	}
	claims, err := logicalmodel.DecodeSelectionToken(token, userID, key)
	if err != nil {
		return Selection{}, cloudAgentSelectionTokenError(err)
	}
	return s.resolveCloudAgentSelectionRecord(userID, claims.ChannelModelID)
}

func cloudAgentSelectionTokenError(err error) error {
	var problem *logicalmodel.SelectionTokenError
	if errors.As(err, &problem) && problem.Problem == logicalmodel.SelectionTokenUser {
		return cloudAgentFieldError("selectionId", "invalid_value", problem.Message)
	}
	message := ""
	if errors.As(err, &problem) {
		message = problem.Message
	}
	return cloudAgentModelQueryRequired("selectionId", message)
}

func (s *Runtime) resolveCloudAgentSelectionRecord(userID, channelModelID string) (Selection, error) {
	if strings.TrimSpace(channelModelID) == "" {
		return Selection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 缺少渠道模型记录身份：请重新调用 model_list")
	}
	record, err := s.deps.Models.SelectionRecord(userID, channelModelID)
	if errors.Is(err, ErrMissing) {
		return Selection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 指向的渠道模型记录已不存在：请重新调用 model_list")
	}
	if err != nil {
		return Selection{}, err
	}
	if record.ID == "" {
		return Selection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 指向的渠道模型记录不存在：请重新调用 model_list")
	}
	if !record.ModelEnabled {
		return Selection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 指向的模型已停用：请重新调用 model_list")
	}
	if !record.ChannelExists || !record.ChannelEnabled {
		return Selection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 指向的模型线路当前不可用：请重新调用 model_list")
	}
	if !record.Allowed {
		return Selection{}, cloudAgentModelQueryRequired("selectionId", "当前账号分组已无权使用该模型线路：请重新调用 model_list")
	}
	return Selection{ChannelModelID: record.ID, ChannelID: record.ChannelID, ChannelModelKey: record.ModelKey}, nil
}

func (r *Runtime) ResolveSelection(userID, token string) (Selection, error) {
	if r == nil || missing(r.deps.Models) {
		return Selection{}, ErrUnavailable
	}
	return r.resolveCloudAgentSelectionID(userID, token)
}

func (r *Runtime) ResolveSplitSelection(userID, token string) (runops.SplitSelection, error) {
	selection, err := r.ResolveSelection(userID, token)
	if err != nil {
		return runops.SplitSelection{}, err
	}
	return runops.SplitSelection{LogicalModelID: selection.LogicalModelID, ChannelID: selection.ChannelID, ModelKey: selection.ChannelModelKey}, nil
}

func (r *Runtime) ResolveSelectionRecord(userID, recordID string) (Selection, error) {
	if r == nil || missing(r.deps.Models) {
		return Selection{}, ErrUnavailable
	}
	return r.resolveCloudAgentSelectionRecord(userID, recordID)
}
func (r *Runtime) IssueSelection(userID string, selection Selection) (string, error) {
	if r == nil || missing(r.deps.Models) {
		return "", ErrUnavailable
	}
	return r.issueCloudAgentSelectionID(userID, selection)
}

func ModelQueryRequired(field, message string) error {
	return cloudAgentModelQueryRequired(field, message)
}
