package app

import (
	"errors"
	"strings"

	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/repository"
)

// selectionId：把「模型选择」收敛成服务端签发的一个不透明句柄。
//
// v2 只签「用户 + 合同版本 + 渠道模型记录 ID」。渠道编号、渠道内模型键、供应商键
// 都不是句柄内容：解析时按记录 ID 现查当前记录，再取它当前所属渠道和模型键。
// 因此删除后用同一模型键重建的记录，旧句柄不会命中新记录；改名、改展示名也不改变身份。
//
// 句柄只表示选择：不锁价、不占并发、不是审批或一次性授权。价格、能力、权限和预算
// 都在提交时重新校验。签名用与匿名资源链接同一把服务端密钥，不引入新的密钥管理。
// 编码与签名规则在 logicalmodel；本文件保留记录解析和 Agent 错误语义。

// cloudAgentSelection 是一次模型选择的服务端表示。ChannelModelID 是记录身份；
// ChannelID/ChannelModelKey 由解析时按记录现查填入，不接受调用方提供。
type cloudAgentSelection struct {
	ChannelModelID  string `json:"m,omitempty"`
	LogicalModelID  string `json:"-"`
	ChannelID       string `json:"-"`
	ChannelModelKey string `json:"-"`
}

// cloudAgentModelQueryRequired 是「旧选择入参/旧句柄，需要重新查询」的可识别字段错误。
// field 为模型可见参数名；没有对应入参时传空串。
func cloudAgentModelQueryRequired(field, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "请重新调用 model_list 取得新的 selectionId 后再提交"
	}
	return cloudAgentFieldError(field, "model_query_required", message)
}

// issueCloudAgentSelectionID 为 model_list 的一条渠道模型记录签发选择句柄。
func (s *Service) issueCloudAgentSelectionID(userID string, selection cloudAgentSelection) (string, error) {
	key, err := s.SettingsEncryptionKey()
	if err != nil {
		return "", err
	}
	return logicalmodel.IssueSelectionToken(userID, selection.ChannelModelID, key)
}

// resolveCloudAgentSelectionID 校验并解开句柄，再按记录身份解析当前渠道与模型键。
// 签名不符、被改写、不属于当前用户、记录已删除/停用或渠道不再授权都返回字段错误；
// 旧版本句柄返回可识别的重新查询原因，不静默降级成别的模型。
func (s *Service) resolveCloudAgentSelectionID(userID, token string, repos ...*repository.Repository) (cloudAgentSelection, error) {
	key, err := s.SettingsEncryptionKey()
	if err != nil {
		return cloudAgentSelection{}, err
	}
	claims, err := logicalmodel.DecodeSelectionToken(token, userID, key)
	if err != nil {
		return cloudAgentSelection{}, cloudAgentSelectionTokenError(err)
	}
	return s.resolveCloudAgentSelectionRecord(userID, claims.ChannelModelID, repos...)
}

// cloudAgentSelectionTokenError keeps the Agent-facing error contract: a token
// that belongs to another user is a field error; every other rejection tells
// the model to query the catalog again.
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

// resolveCloudAgentSelectionRecord 按记录身份读取当前记录、所属系统和分组权限；
// 记录不存在与数据库故障分开返回，不把基础设施错误伪装成“句柄失效”。
func (s *Service) resolveCloudAgentSelectionRecord(userID, channelModelID string, repos ...*repository.Repository) (cloudAgentSelection, error) {
	if strings.TrimSpace(channelModelID) == "" {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 缺少渠道模型记录身份：请重新调用 model_list")
	}
	repo := s.repo
	if len(repos) > 0 && repos[0] != nil {
		repo = repos[0]
	}
	channelModel, err := repo.ChannelModel(channelModelID)
	if err != nil {
		if repo.IsMissing(err) {
			return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 指向的渠道模型记录已不存在：请重新调用 model_list")
		}
		return cloudAgentSelection{}, err
	}
	if channelModel == nil {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 指向的渠道模型记录不存在：请重新调用 model_list")
	}
	if !channelModel.Enabled {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 指向的模型已停用：请重新调用 model_list")
	}
	channel, err := repo.SystemChannel(channelModel.ChannelID)
	if err != nil {
		if repo.IsMissing(err) {
			return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 指向的模型线路已不存在：请重新调用 model_list")
		}
		return cloudAgentSelection{}, err
	}
	if channel == nil || !channel.Enabled {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 指向的模型线路当前不可用：请重新调用 model_list")
	}
	access, err := cloudAgentSelectionAccess(repo, userID)
	if err != nil {
		return cloudAgentSelection{}, err
	}
	if access == nil || access.AllowsChannel == nil || !access.AllowsChannel(channel.ID) {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "当前账号分组已无权使用该模型线路：请重新调用 model_list")
	}
	return cloudAgentSelection{ChannelModelID: channelModel.ID, ChannelID: channelModel.ChannelID, ChannelModelKey: channelModel.ModelKey}, nil
}

func (s *Service) signCloudAgentSelection(payload string) (string, error) {
	key, err := s.SettingsEncryptionKey()
	if err != nil {
		return "", err
	}
	return logicalmodel.SignSelectionPayload(payload, key), nil
}
