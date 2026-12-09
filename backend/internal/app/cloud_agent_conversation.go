package app

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"strings"
	"time"
	"yingce/backend/internal/agent/conversation"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/correlation"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// 本文件把本地「扁平 conversation 三工具」接回 4AI 基座。
//
// 与 shortplay 原版的差异全部是 4AI 等价 API 适配，不是语义回退：
//   - 会话 name 落在 CloudAgentExecution.Title（4AI 的会话目录显示名）；
//   - 子会话清单从父会话事件账本读取（4AI 没有 ChildConversations 运行字段）；
//   - 运行中与终态消息都走统一持久队列，继承目标冻结配置；
//   - 续轮的会话归属由 4AI EnsureCloudAgent / newCloudAgentExecution 继承。
//
// taskProfile 与 prewarm 在创建准入阶段冻结；发送消息继承目标会话配置。
const (
	cloudAgentConversationMessageMaxRunes = conversation.MessageMaxRunes
	cloudAgentConversationSummaryRunes    = conversation.SummaryRunes
	cloudAgentConversationNameMaxRunes    = conversation.NameMaxRunes
	// 目录与事件账本的单次扫描上限；会话族工具只在单画布内寻址。
	cloudAgentConversationDirectoryLimit = 1000
	cloudAgentConversationEventLimit     = 500
)

type cloudAgentChildConversation struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	RunID     string    `json:"runId"`
	CreatedAt time.Time `json:"createdAt"`
}

type cloudAgentConversationCreation struct {
	ConversationID string
	Name           string
	RunID          string
	PromptSummary  string
}

func cloudAgentPermissionRank(mode string) int {
	return conversation.PermissionRank(mode)
}

func cloudAgentConversationCreateIdempotencyKey(parentRunID, name string) string {
	return conversation.CreateIdempotencyKey(parentRunID, name)
}

func cloudAgentConversationMessageID(senderRunID, callID string) string {
	return conversation.MessageID(senderRunID, callID)
}

// validateCloudAgentConversationName 复刻本地 model 层会话名校验。
// 4AI model 没有这个符号，且本批次不允许改 model，因此校验规则归
// internal/agent/conversation，app 只保留旧名字。
func validateCloudAgentConversationName(name string) error {
	return conversation.ValidateName(name)
}

func (s *Service) cloudAgentConversationIDOf(run *model.CloudAgentExecution) string {
	if run == nil {
		return ""
	}
	if run.ConversationID != "" {
		return run.ConversationID
	}
	if fresh, err := s.repo.CloudAgent(run.UserID, run.ID); err == nil && fresh != nil {
		if fresh.ConversationID != "" {
			return fresh.ConversationID
		}
		return fresh.ID
	}
	return ""
}

// cloudAgentConversationNameOf 取会话的语义 name。
// 4AI 用执行行 Title 承载目录显示名，不存在 ConversationName 列。
func (s *Service) cloudAgentConversationNameOf(run *model.CloudAgentExecution) string {
	if run == nil {
		return ""
	}
	if run.Title != "" {
		return run.Title
	}
	if fresh, err := s.repo.CloudAgent(run.UserID, run.ID); err == nil && fresh != nil {
		return fresh.Title
	}
	return ""
}

// cloudAgentConversationFindByName 在画布内按 Title 找会话最新一轮。
// 4AI 没有 LatestCloudAgentByConversationName，改用会话目录的单一真相源。
func (s *Service) cloudAgentConversationFindByName(userID, canvasID, name string) (*model.CloudAgentExecution, error) {
	rows, err := s.repo.CloudAgentConversations(userID, canvasID, nil, cloudAgentConversationDirectoryLimit)
	if err != nil {
		return nil, err
	}
	for index := range rows {
		if rows[index].ConversationArchived {
			continue
		}
		if rows[index].Title == name {
			return &rows[index], nil
		}
	}
	return nil, nil
}

// cloudAgentConversationEvents 读取本会话整条链上的会话族事件（含当前轮尚未落库的窗口）。
func (s *Service) cloudAgentConversationEvents(run *model.CloudAgentExecution, state *cloudAgentRuntime, kind string) ([]CloudAgentEvent, error) {
	if run == nil {
		return nil, nil
	}
	conversationID := s.cloudAgentConversationIDOf(run)
	runs, err := s.repo.CloudAgentConversationRuns(run.UserID, conversationID, nil, cloudAgentConversationDirectoryLimit)
	if err != nil {
		return nil, err
	}
	events := make([]CloudAgentEvent, 0, len(runs))
	seenRun := map[string]bool{}
	seenEvent := map[string]bool{}
	collect := func(event CloudAgentEvent) {
		if event.EventID == "" || seenEvent[event.EventID] {
			return
		}
		if kind == "" || event.Type == kind {
			seenEvent[event.EventID] = true
			events = append(events, event)
		}
	}
	for index := range runs {
		candidate := &runs[index]
		if seenRun[candidate.ID] {
			continue
		}
		seenRun[candidate.ID] = true
		rows, err := s.repo.CloudAgentEventRecords(candidate.UserID, candidate.ID, 0, cloudAgentConversationEventLimit)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		for _, row := range rows {
			collect(cloudAgentEventFromRecord(row))
		}
	}
	if state != nil {
		for _, event := range state.Events {
			collect(event)
		}
	}
	return events, nil
}

func (s *Service) cloudAgentChildConversations(run *model.CloudAgentExecution, state *cloudAgentRuntime) ([]cloudAgentChildConversation, error) {
	events, err := s.cloudAgentConversationEvents(run, state, "conversation_created")
	if err != nil {
		return nil, err
	}
	children := make([]cloudAgentChildConversation, 0, len(events))
	seen := map[string]int{}
	for _, event := range events {
		id := stringField(event.Payload, "conversationId")
		if id == "" {
			id = stringField(event.Payload, "childId")
		}
		name := stringField(event.Payload, "name")
		if id == "" || name == "" {
			continue
		}
		child := cloudAgentChildConversation{ID: id, Name: name, RunID: stringField(event.Payload, "runId"), CreatedAt: event.CreatedAt}
		if index, ok := seen[id]; ok {
			children[index] = child
			continue
		}
		seen[id] = len(children)
		children = append(children, child)
	}
	return children, nil
}

// cloudAgentConversationParentID 从事件账本取本会话的父会话 ID。
func (s *Service) cloudAgentConversationParentID(run *model.CloudAgentExecution, state *cloudAgentRuntime) string {
	if state != nil && state.RunContext != nil && state.RunContext.Conversation != nil {
		return state.RunContext.Conversation.ParentID
	}
	events, err := s.cloudAgentConversationEvents(run, state, "conversation_parent")
	if err != nil {
		return ""
	}
	current := s.cloudAgentConversationIDOf(run)
	for _, event := range events {
		if stringField(event.Payload, "childConversationId") == current {
			return stringField(event.Payload, "parentConversationId")
		}
	}
	return ""
}

// cloudAgentResolveConversationFocusTitles 把模型给的标题解析成真实节点 ID。
// 复用 4AI 的 canvas_search_nodes 只读实现；它的检索结果只在这里取 ID，不回给模型。
func (s *Service) cloudAgentResolveConversationFocusTitles(userID, canvasID string, titles []string) ([]string, error) {
	_, _, doc, err := s.repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	resolved := make([]string, 0, len(titles))
	for _, title := range titles {
		raw, err := json.Marshal(map[string]any{"query": title})
		if err != nil {
			return nil, err
		}
		call := cloudAgentCall{ID: "conv-focus"}
		call.Function.Name = "canvas_search_nodes"
		call.Function.Arguments = string(raw)
		result, err := cloudAgentSearchNodes(s.repo, userID, canvasID, doc, call)
		if err != nil {
			return nil, err
		}
		payload, _ := result.(map[string]any)
		var ids, names []string
		for _, node := range creationMaps(payload["nodes"]) {
			names = append(names, stringField(node, "title"))
			if stringField(node, "title") == title {
				ids = append(ids, stringField(node, "id"))
			}
		}
		if len(ids) == 0 {
			return nil, kernel.BadAuthRequest("找不到标题为「" + title + "」的节点；候选：" + strings.Join(names, "、"))
		}
		if len(ids) > 1 {
			return nil, kernel.BadAuthRequest("标题「" + title + "」有歧义，请写完整后再试；候选 ID：" + strings.Join(ids, "、"))
		}
		resolved = append(resolved, ids[0])
	}
	return resolved, nil
}

// cloudAgentConversationCreate 实现 conversation_create：建一个干净的专职子会话并立刻起一轮。
// 创建发生在检查点事务之外，回执由独立执行器单独落库。
func (s *Service) cloudAgentConversationCreate(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentConversationCreation, error) {
	var args cloudAgentConversationCreateArgs
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return cloudAgentConversationCreation{}, cloudAgentJSONArgumentError(err)
	}
	name := strings.TrimSpace(args.Name)
	if name == "" {
		return cloudAgentConversationCreation{}, kernel.BadAuthRequest("conversation_create 必须提供 name：语义化短名（≤24 字符，例：第一场分镜处理），不接受随机字符串")
	}
	if err := validateCloudAgentConversationName(name); err != nil {
		return cloudAgentConversationCreation{}, kernel.BadAuthRequest("会话 name 无效：" + err.Error())
	}
	prompt := strings.TrimSpace(args.Prompt)
	if err := validateCloudAgentPrompt(args.Prompt, 16000); err != nil {
		return cloudAgentConversationCreation{}, err
	}
	existing, err := s.cloudAgentConversationFindByName(run.UserID, state.Request.CanvasID, name)
	if err != nil {
		return cloudAgentConversationCreation{}, err
	}
	if existing != nil {
		expectedID := cloudAgentID(run.UserID, cloudAgentConversationCreateIdempotencyKey(run.ID, name))
		if existing.ID == expectedID {
			return cloudAgentConversationCreation{
				ConversationID: s.cloudAgentConversationIDOf(existing),
				Name:           name,
				RunID:          existing.ID,
				PromptSummary:  kernel.TruncateRunes(prompt, cloudAgentConversationSummaryRunes),
			}, nil
		}
		return cloudAgentConversationCreation{}, kernel.BadAuthRequest("会话 name「" + name + "」在本画布已存在；换一个更具体的名字（例如补上场次或环节）后重试")
	}
	req, err := s.cloudAgentConversationCreateRequest(run, state, args, name, prompt)
	if err != nil {
		return cloudAgentConversationCreation{}, err
	}
	// 子会话继承父运行绑定的关联 ID；不再为同一业务操作生成新 trace。
	ctx := context.Background()
	if parentTask, taskErr := s.repo.TaskForUser(run.UserID, state.ActiveTaskID); taskErr == nil && parentTask != nil {
		ctx = correlation.WithRequest(ctx, correlation.IDs{RequestID: parentTask.RequestID, TraceID: parentTask.TraceID})
	}
	// parentID 留空：子会话是独立身份的干净上下文，不并入父会话的轮次链。
	child, err := s.createCloudAgentRunScoped(ctx, run.UserID, req, "", &cloudAgentRunScope{
		PresetLookupSnapshots: append([]cloudAgentSkill(nil), state.Skills...),
		ConversationFacts: &cloudAgentConversationFacts{Name: name,
			ParentID: s.cloudAgentConversationIDOf(run), ParentName: s.cloudAgentConversationNameOf(run)},
	})
	if err != nil {
		return cloudAgentConversationCreation{}, err
	}
	childConversationID := child.ConversationID
	if childConversationID == "" {
		childConversationID = child.ID
	}
	summary := kernel.TruncateRunes(prompt, cloudAgentConversationSummaryRunes)
	state.event(run.ID, "conversation_created", map[string]any{
		"name":           name,
		"conversationId": childConversationID,
		"runId":          child.ID,
		"promptSummary":  summary,
	})
	return cloudAgentConversationCreation{ConversationID: childConversationID, Name: name, RunID: child.ID, PromptSummary: summary}, nil
}

// cloudAgentConversationSend 实现 conversation_send：向另一会话发一条消息。
func (s *Service) cloudAgentConversationSend(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	var args struct {
		To           string `json:"to"`
		ToParent     bool   `json:"toParent"`
		Text         string `json:"text"`
		ContinueTurn *bool  `json:"continueTurn"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	text, err := cloudAgentConversationMessageText(args.Text)
	if err != nil {
		return nil, err
	}
	targetName := strings.TrimSpace(args.To)
	if targetName != "" && args.ToParent {
		return nil, kernel.BadAuthRequest("to 与 toParent 只能给一个")
	}
	targetID := ""
	if args.ToParent {
		targetID = s.cloudAgentConversationParentID(run, state)
		if targetID == "" {
			return nil, kernel.BadAuthRequest("本会话不是由其他会话创建的，没有父会话可发送；请改用 to 指定目标会话 name")
		}
	}
	if targetID == "" && targetName == "" {
		return nil, kernel.BadAuthRequest("需要 to（目标会话 name）或 toParent: true")
	}
	ownName := s.cloudAgentConversationNameOf(run)
	if ownName != "" && targetName == ownName {
		return nil, kernel.BadAuthRequest("不能给自己发消息")
	}
	latest, err := s.cloudAgentConversationSendTarget(run, state, targetID, targetName)
	if err != nil {
		return nil, err
	}
	if targetID == "" {
		targetID = s.cloudAgentConversationIDOf(latest)
	}
	if targetName == "" {
		targetName = s.cloudAgentConversationNameOf(latest)
	}
	if targetID == s.cloudAgentConversationIDOf(run) {
		return nil, kernel.BadAuthRequest("不能给自己发消息")
	}
	continueTurn := args.ContinueTurn == nil || *args.ContinueTurn
	input := AgentConversationMessageRequest{
		Mode: "interject", ExpectedRunID: latest.ID, InheritRunConfiguration: true,
		Request: CloudAgentRequest{
			CanvasID: state.Request.CanvasID, AgentDefinitionID: latest.AgentDefinitionID,
			Prompt:         "【会话 name：" + ownName + "】" + text,
			IdempotencyKey: cloudAgentConversationMessageID(run.ID, call.ID),
		},
		deferUntilNextTurn: !continueTurn,
	}
	receipt, err := s.sendCloudAgentConversationToolMessage(run.UserID, targetID, input)
	if err != nil {
		return nil, err
	}
	delivery := "queued"
	if receipt.Delivery == "started" {
		delivery = "new_turn"
	}
	return map[string]any{"conversationName": targetName, "delivered": delivery, "messageId": receipt.MessageID}, nil
}

type cloudAgentChildStatus = conversation.ChildStatus

func cloudAgentChildState(status string) string {
	return conversation.ChildState(status)
}

func cloudAgentChildStatusSignature(children []cloudAgentChildStatus) (signature string, pending int) {
	return conversation.ChildStatusSignature(children)
}

// cloudAgentConversationStatus 实现 conversation_status：只读列出本会话创建的子会话。
func (s *Service) cloudAgentConversationStatus(run *model.CloudAgentExecution, state *cloudAgentRuntime) (any, error) {
	children, err := s.cloudAgentChildConversations(run, state)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(children))
	for _, child := range children {
		conversationID := child.ID
		if conversationID == "" {
			conversationID = child.RunID
		}
		latest, err := s.repo.LatestAgentConversationRun(run.UserID, conversationID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		status := ""
		if latest != nil && errors.Is(err, nil) {
			status = latest.Status
		}
		items = append(items, map[string]any{"name": child.Name, "state": cloudAgentChildState(status)})
	}
	return map[string]any{"conversations": items}, nil
}

// dispatchCloudAgentConversationTool 是会话族工具的独立执行入口。
// 它在检查点事务之外执行，回执由本函数单独落库。
func (s *Service) dispatchCloudAgentConversationTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) error {
	if !allowed {
		return nil
	}
	var result any
	var toolErr error
	switch call.Function.Name {
	case "conversation_status":
		result, toolErr = s.cloudAgentConversationStatus(run, state)
	case "conversation_create":
		var creation cloudAgentConversationCreation
		creation, toolErr = s.cloudAgentConversationCreate(run, state, call)
		if toolErr == nil {
			result = map[string]any{"conversationName": creation.Name}
		}
	case "conversation_send":
		result, toolErr = s.cloudAgentConversationSend(run, state, call)
	default:
		toolErr = agentCapabilityConfigurationError("会话工具执行器不匹配", call.Function.Name)
	}
	return s.recordCloudAgentToolReceipt(run, state, call, result, toolErr)
}

func (s *Service) cloudAgentConversationSendTarget(run *model.CloudAgentExecution, state *cloudAgentRuntime, targetID, targetName string) (*model.CloudAgentExecution, error) {
	var err error
	var latest *model.CloudAgentExecution
	if targetID != "" {
		latest, err = s.repo.LatestAgentConversationRun(run.UserID, targetID)
	} else {
		latest, err = s.cloudAgentConversationFindByName(run.UserID, state.Request.CanvasID, targetName)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		latest, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	if latest == nil {
		if targetName != "" {
			return nil, kernel.BadAuthRequest("本画布内不存在会话 name「" + targetName + "」")
		}
		return nil, kernel.BadAuthRequest("本画布内不存在目标会话")
	}
	if latest.UserID != run.UserID || latest.CanvasID != state.Request.CanvasID {
		return nil, kernel.Forbidden("不能跨画布或跨用户发送消息")
	}
	return latest, nil
}

// Conversation identity is frozen before admission and carried as ordinary
// execution facts. It must never rewrite a first-step system policy.
type cloudAgentConversationFacts struct {
	Name       string `json:"name"`
	ParentID   string `json:"parentConversationId,omitempty"`
	ParentName string `json:"parentName,omitempty"`
}

func inheritCloudAgentConversationFacts(draft *cloudAgentRunDraft, parent *cloudAgentRuntime) {
	if parent.RunContext != nil {
		draft.conversationFacts = parent.RunContext.Conversation
	}
}

// The execution and these events are committed by the same admission
// transaction, so there is no separately claimed child awaiting a name update.
func applyCloudAgentConversationIdentity(run *model.CloudAgentExecution, state *cloudAgentRuntime) {
	if state.RunContext == nil || state.RunContext.Conversation == nil {
		return
	}
	facts := state.RunContext.Conversation
	run.Title = facts.Name
	if facts.ParentID != "" {
		state.event(run.ID, "conversation_parent", map[string]any{
			"parentConversationId": facts.ParentID, "parentName": facts.ParentName,
			"childConversationId": run.ConversationID,
		})
	}
}

// A validated tool call has a durable run/call identity. Replay its existing
// queue receipt before choosing a new ExpectedRunID from a conversation that
// may already have advanced due to that very message. The outer tool-operation
// boundary validates the call arguments; ordinary user POSTs retain their
// original strict queue fingerprint checks.
func (s *Service) sendCloudAgentConversationToolMessage(userID, conversationID string, input AgentConversationMessageRequest) (*AgentMessageReceipt, error) {
	prior, err := s.repo.AgentMessageByKey(userID, input.Request.IdempotencyKey)
	if err == nil {
		if prior.ConversationID != conversationID {
			return nil, cpapp.CreationConflict("会话消息调用已用于其他目标")
		}
		return s.agentMessageReceipt(userID, conversationID, prior.ID)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	return s.sendAgentConversationMessage(userID, conversationID, input)
}
