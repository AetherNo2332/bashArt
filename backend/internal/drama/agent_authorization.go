package drama

import (
	"errors"
	"yingce/backend/internal/agent/promptcontract"
	"yingce/backend/internal/kernel"
)

type AgentAuthorizationPort struct {
	Owned   func(userID, projectID string) error
	Episode func(projectID, episodeID string) error
	Missing func(error) bool
}

func AuthorizeAgent(port AgentAuthorizationPort, userID, projectID, episodeID string) error {
	if port.Owned == nil || port.Episode == nil || port.Missing == nil {
		return errors.New("drama agent authorization port unavailable")
	}
	err := port.Owned(userID, projectID)
	if err == nil && episodeID != "" {
		err = port.Episode(projectID, episodeID)
	}
	if port.Missing(err) {
		return kernel.WrapAppError(404, "短剧项目不存在", err)
	}
	return err
}

func AgentPromptPolicy(profilesEnabled bool) promptcontract.BusinessPolicy {
	if profilesEnabled {
		return promptcontract.BusinessPolicy{}
	}
	text := "\n本轮是短剧项目的只读顾问。使用 drama_read_episode（episodeId 为本项目分集 ID）读取分集剧情与镜头。输出均为待用户采用的提议；不能宣称已修改剧本、已提交生成或已采用。现有短剧后端调度器是作业与采用的唯一权威。\n"
	return promptcontract.BusinessPolicy{Suffix: text, Rules: []promptcontract.RuleSnapshot{{Source: "drama", Revision: 1, Text: text}}, SegmentLabel: "短剧运行边界", SegmentText: text}
}
