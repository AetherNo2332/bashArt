package canvas

import (
	"errors"
	"yingce/backend/internal/agent/promptcontract"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type AgentAuthorizationPort struct {
	Read    func(userID, canvasID string) (*model.CanvasProject, error)
	Missing func(error) bool
}

func AuthorizeAgent(port AgentAuthorizationPort, userID, canvasID string) (*model.CanvasProject, error) {
	if port.Read == nil || port.Missing == nil {
		return nil, errors.New("canvas agent authorization port unavailable")
	}
	project, err := port.Read(userID, canvasID)
	if port.Missing(err) {
		return project, kernel.WrapAppError(404, "画布不存在或尚未保存到服务端，请先完成画布同步", err)
	}
	return project, err
}

func AgentPromptPolicy(revision int64, instructions string) promptcontract.BusinessPolicy {
	return promptcontract.BusinessPolicy{Suffix: "\n每步最多提交一个写工具调用（可包含多项操作）。等待回执后再写；写入依据过期时重新读取目标字段。\n", Rules: []promptcontract.RuleSnapshot{{Source: "canvas", Revision: revision, Text: instructions}}}
}
