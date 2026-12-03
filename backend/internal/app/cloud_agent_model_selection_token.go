package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"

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

// cloudAgentSelectionClaimVersion 是句柄内容版本。旧版本句柄（只签渠道键或逻辑模型）
// 不再接受：它们无法证明选择的是哪一条记录。
const cloudAgentSelectionClaimVersion = 2

// cloudAgentSelection 是一次模型选择的服务端表示。ChannelModelID 是记录身份；
// ChannelID/ChannelModelKey 由解析时按记录现查填入，不接受调用方提供。
type cloudAgentSelection struct {
	ChannelModelID  string `json:"m,omitempty"`
	LogicalModelID  string `json:"-"`
	ChannelID       string `json:"-"`
	ChannelModelKey string `json:"-"`
}

type cloudAgentSelectionClaims struct {
	Version        int    `json:"v"`
	UserID         string `json:"u"`
	ChannelModelID string `json:"m"`
}

const cloudAgentSelectionSignatureDomain = "cloud-agent-selection"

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
	if s == nil || strings.TrimSpace(userID) == "" {
		return "", BadAuthRequest("模型选择句柄缺少用户身份")
	}
	channelModelID := strings.TrimSpace(selection.ChannelModelID)
	if channelModelID == "" {
		return "", BadAuthRequest("模型选择句柄缺少渠道模型记录身份")
	}
	claims, err := json.Marshal(cloudAgentSelectionClaims{Version: cloudAgentSelectionClaimVersion, UserID: strings.TrimSpace(userID), ChannelModelID: channelModelID})
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(claims)
	signature, err := s.signCloudAgentSelection(payload)
	if err != nil {
		return "", err
	}
	return payload + "." + signature, nil
}

// resolveCloudAgentSelectionID 校验并解开句柄，再按记录身份解析当前渠道与模型键。
// 签名不符、被改写、不属于当前用户、记录已删除/停用或渠道不再授权都返回字段错误；
// 旧版本句柄返回可识别的重新查询原因，不静默降级成别的模型。
func (s *Service) resolveCloudAgentSelectionID(userID, token string, repos ...*repository.Repository) (cloudAgentSelection, error) {
	payload, signature, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok || payload == "" || signature == "" {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 格式无效：请原样复制 model_list 返回的 selectionId；若句柄来自旧版本，请重新查询")
	}
	expected, err := s.signCloudAgentSelection(payload)
	if err != nil {
		return cloudAgentSelection{}, err
	}
	if !hmac.Equal([]byte(expected), []byte(signature)) {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 校验失败（被改写或不是本服务签发）：请重新调用 model_list 取新的 selectionId")
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 内容无法解析：请重新调用 model_list")
	}
	var claims cloudAgentSelectionClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 内容无法解析：请重新调用 model_list")
	}
	if claims.Version != cloudAgentSelectionClaimVersion {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 来自旧版模型合同，无法确认选择的是哪一条渠道模型记录；请重新调用 model_list")
	}
	if strings.TrimSpace(claims.UserID) != strings.TrimSpace(userID) {
		return cloudAgentSelection{}, cloudAgentFieldError("selectionId", "invalid_value", "selectionId 不属于当前用户：请用本账号重新调用 model_list")
	}
	if strings.TrimSpace(claims.ChannelModelID) == "" {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "selectionId 缺少渠道模型记录身份：请重新调用 model_list")
	}
	return s.resolveCloudAgentSelectionRecord(userID, strings.TrimSpace(claims.ChannelModelID), repos...)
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
	if err := access.requireChannel(channel.ID); err != nil {
		return cloudAgentSelection{}, cloudAgentModelQueryRequired("selectionId", "当前账号分组已无权使用该模型线路：请重新调用 model_list")
	}
	return cloudAgentSelection{ChannelModelID: channelModel.ID, ChannelID: channelModel.ChannelID, ChannelModelKey: channelModel.ModelKey}, nil
}

func (s *Service) signCloudAgentSelection(payload string) (string, error) {
	key, err := s.settingsEncryptionKey()
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(cloudAgentSelectionSignatureDomain + "\n" + payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}
