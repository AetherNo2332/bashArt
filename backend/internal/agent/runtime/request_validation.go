package runtime

import (
	"math"
	"strings"
	"yingce/backend/internal/kernel"
)

type RequestValidation struct {
	Model, LogicalModelID, ChannelID, ChannelModelKey string
	SkillIDs                                          []string
	Budget                                            RequestBudget
}
type RequestBudget struct {
	MaxCredits                                    float64
	MaxGenerationTasks, MaxVideoSeconds, MaxSteps int
}

func ValidateCloudAgentRequestModelIDs(req *RequestValidation) error {
	for value, spec := range map[string]struct {
		label string
		limit int
	}{
		"model":           {"模型标识", 160},
		"logicalModelId":  {"逻辑模型 ID", 80},
		"channelId":       {"渠道 ID", 80},
		"channelModelKey": {"渠道模型标识", 160},
	} {
		if value == "model" && req.Model == "" || value == "logicalModelId" && req.LogicalModelID == "" || value == "channelId" && req.ChannelID == "" || value == "channelModelKey" && req.ChannelModelKey == "" {
			continue
		}
		var candidate string
		switch value {
		case "model":
			candidate = req.Model
		case "logicalModelId":
			candidate = req.LogicalModelID
		case "channelId":
			candidate = req.ChannelID
		case "channelModelKey":
			candidate = req.ChannelModelKey
		}
		if err := ValidateIdentifier(candidate, spec.label, spec.limit); err != nil {
			return err
		}
	}
	return nil
}

func ValidateCloudAgentRequestModelRoute(req *RequestValidation) error {
	if req.LogicalModelID != "" {
		if req.ChannelID != "" || req.ChannelModelKey != "" {
			return kernel.BadAuthRequest("逻辑模型和系统渠道不能混用")
		}
	} else if req.ChannelID == "" || req.ChannelModelKey == "" {
		return kernel.BadAuthRequest("请选择后端受管文本模型；Agent 不接受浏览器自定义密钥或上游地址")
	} else if req.Model != "" && req.Model != req.ChannelModelKey {
		return kernel.BadAuthRequest("渠道模型标识与 model 不一致")
	}
	return nil
}

func ValidateCloudAgentRequestBudgetBounds(req *RequestValidation) error {
	if req.Budget.MaxGenerationTasks < 0 || req.Budget.MaxVideoSeconds < 0 || req.Budget.MaxSteps < 0 {
		return kernel.BadAuthRequest("生成任务、视频秒数和模型调用步数预算不能为负数")
	}
	return nil
}

func ValidateCloudAgentRequestSkills(req *RequestValidation) error {
	seen := map[string]bool{}
	for i, id := range req.SkillIDs {
		id = strings.TrimSpace(id)
		if err := ValidateIdentifier(id, "技能 ID", 80); err != nil || seen[id] {
			return kernel.BadAuthRequest("技能 ID 无效或重复")
		}
		req.SkillIDs[i] = id
		seen[id] = true
	}
	return nil
}

func ValidateRequestCredits(credits float64) error {
	if math.IsNaN(credits) || math.IsInf(credits, 0) || credits <= 0 || credits > 1000000 {
		return kernel.BadAuthRequest("本轮积分上限必须大于 0 且不超过 1000000")
	}
	return nil
}
