// Delivery compares only frozen request/skill facts; the application retains
// the authoritative checkpoint and all business-specific state.
package message

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	agentinterjection "yingce/backend/internal/agent/interjection"
	agentprewarm "yingce/backend/internal/agent/prewarm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/skills"
)

func storeAgentMessageSkillMountOrigin(row *model.AgentQueuedMessage, runID string) error {
	var stored StoredRequest
	if err := json.Unmarshal([]byte(row.RequestJSON), &stored); err != nil {
		return err
	}
	stored.SkillMountParentID = runID
	raw, err := json.Marshal(stored)
	if err == nil {
		row.RequestJSON = string(raw)
	}
	return err
}

func (frozen agentMessageRunConfig) changesEpisode(request Request) bool {
	return request.DramaEpisodeID != "" && request.DramaEpisodeID != frozen.Request.DramaEpisodeID
}

func (frozen agentMessageRunConfig) newRunReason(request Request, inherit bool) string {
	if frozen.changesEpisode(request) {
		return "该消息切换了分析剧集，需等待当前轮次完成后发送"
	}
	if inherit {
		return ""
	}
	if request.SkillMountChange != nil && (len(request.SkillMountChange.Added) > 0 || len(request.SkillMountChange.Removed) > 0) {
		return "该消息调整了技能挂载，需等待当前轮次完成后发送"
	}
	for _, id := range request.SkillIDs {
		if !slices.ContainsFunc(frozen.Skills, func(skill Skill) bool {
			return skill.ID == id && skill.Source == skills.SkillSourceUser
		}) {
			return "该消息包含新选技能，需等待当前轮次完成后发送"
		}
	}
	return ""
}

func prepareAgentMessageDelivery(tx Store, userID, conversationID string, input *AgentConversationMessageRequest, row *model.AgentQueuedMessage, q *model.AgentConversationQueue, latest *model.CloudAgentExecution) (bool, error) {
	frozen, err := validateAgentMessageObservedRun(latest, input)
	if err != nil {
		return false, err
	}
	immediate := input.Mode == "interject" && agentinterjection.Accepting(latest.Status)
	if immediate && frozen.newRunReason(input.Request, input.InheritRunConfiguration) != "" {
		immediate = false
		if input.ReplyToQuestionID == "" {
			input.Mode, row.Mode = "queue", "queue"
		}
	}
	if err := checkAgentMessageQuestion(tx, userID, conversationID, input, q, latest.ID); err != nil {
		return false, err
	}
	if input.DeferUntilNextTurn && !immediate {
		row.Mode, row.DispatchParentID = "deferred", latest.ID
	}
	if input.Mode == "interject" && agentinterjection.Accepting(latest.Status) && utf8.RuneCountInString(row.Prompt) > 4000 {
		return false, kernel.BadAuthRequest("插话内容超过 4000 字，请改为排队")
	}
	if input.InheritRunConfiguration {
		return immediate, storeInheritedAgentMessageRequest(row, frozen.Request, input.Request)
	}
	if input.ReplyToQuestionID != "" && input.Request.DramaEpisodeID == "" && frozen.Request.DramaEpisodeID != "" {
		request := input.Request
		request.DramaEpisodeID = frozen.Request.DramaEpisodeID
		return immediate, storeAgentMessageRequest(row, request)
	}
	return immediate, nil
}

func checkAgentMessageQuestion(tx Store, userID, conversationID string, input *AgentConversationMessageRequest, q *model.AgentConversationQueue, latestID string) error {
	if q.AwaitingQuestionID != "" && input.Mode == "interject" && (input.ReplyToQuestionID != q.AwaitingQuestionID || q.QuestionRunID != latestID) {
		return ErrAgentMessageQuestionPending
	}
	if input.ReplyToQuestionID != "" && input.ReplyToQuestionID != q.AwaitingQuestionID {
		return errAgentQuestionStale
	}
	if input.ReplyToQuestionID != "" {
		pending, err := tx.AgentQuestionAnswerPending(userID, conversationID, input.ReplyToQuestionID)
		if err != nil {
			return err
		}
		if pending {
			return errAgentQuestionAnswerPending
		}
	}
	return nil
}

func storeInheritedAgentMessageRequest(row *model.AgentQueuedMessage, frozen, incoming Request) error {
	frozen.Prompt = incoming.Prompt
	frozen.IdempotencyKey = incoming.IdempotencyKey
	if incoming.FocusNodeIDs != nil {
		frozen.FocusNodeIDs = incoming.FocusNodeIDs
	}
	if incoming.DramaEpisodeID != "" {
		frozen.DramaEpisodeID = incoming.DramaEpisodeID
	}
	return storeAgentMessageRequest(row, frozen)
}

func storeAgentMessageRequest(row *model.AgentQueuedMessage, request Request) error {
	raw, err := json.Marshal(request)
	if err == nil {
		row.RequestJSON = string(raw)
	}
	return err
}

func validateAgentMessageObservedRun(latest *model.CloudAgentExecution, input *AgentConversationMessageRequest) (agentMessageRunConfig, error) {
	if latest.ID != input.ExpectedRunID {
		return agentMessageRunConfig{}, ErrCloudAgentStaleParent
	}
	if latest.ScopeType != "" &&
		(BusinessScope{Type: latest.ScopeType, ID: latest.ScopeID}) != ScopeOf(input.Request) {
		return agentMessageRunConfig{}, kernel.Forbidden("不能跨业务对象追加 Agent 消息")
	}
	// The queue lock loads the checkpoint without its transcript.
	var frozen agentMessageRunConfig
	if err := json.Unmarshal([]byte(latest.StateJSON), &frozen); err != nil {
		return agentMessageRunConfig{}, kernel.BadAuthRequest("Agent 会话业务范围无法读取")
	}
	if ScopeOf(frozen.Request) != ScopeOf(input.Request) {
		return agentMessageRunConfig{}, kernel.Forbidden("不能跨业务对象追加 Agent 消息")
	}
	if err := validateSkillMount(frozen.Skills, input.Request); err != nil {
		return agentMessageRunConfig{}, err
	}
	if input.ReplyToQuestionID != "" && frozen.changesEpisode(input.Request) {
		return agentMessageRunConfig{}, &kernel.AppError{Status: 409, Code: 409, Reason: "agent_question_stale", Message: "回答问题时不能切换分析剧集"}
	}
	return frozen, nil
}

func validatePrompt(value string, maxRunes int) error {
	if !utf8.ValidString(value) || strings.TrimSpace(value) == "" || utf8.RuneCountInString(strings.TrimSpace(value)) > maxRunes {
		return kernel.BadAuthRequest("需要有效画布和 1–16000 个字符的提示词")
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return kernel.BadAuthRequest("提示词不能包含控制字符")
		}
	}
	return nil
}

func validateSkillMount(previous []Skill, request Request) error {
	if request.SkillMountChange == nil {
		return nil
	}
	ids := []string{}
	for _, s := range previous {
		if s.Source == skills.SkillSourceUser {
			ids = append(ids, s.ID)
		}
	}
	added, removed := agentprewarm.MountDiff(ids, request.SkillIDs)
	change := request.SkillMountChange
	if !agentprewarm.StringSetContains(added, change.Added) || !agentprewarm.StringSetContains(removed, change.Removed) {
		return kernel.BadAuthRequest("挂载变更事件与上一轮的技能选择不一致，请刷新会话后重试")
	}
	return nil
}

type agentMessageRunConfig struct {
	Request Request `json:"request"`
	Skills  []Skill `json:"skills"`
}
