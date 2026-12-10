package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"strings"
	"yingce/backend/internal/agent/profiles"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionconversation"
	"yingce/backend/internal/agent/sessionevent"
	"yingce/backend/internal/correlation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

type step17SessionConversationStore struct{ repo *repository.Repository }

type step17SessionConversationHost struct{ svc *Host }

func (h *step17SessionConversationHost) ConversationBinding(userID string, selector agentruntime.AgentConversationSelector) (model.AgentConversationBinding, error) {
	return h.svc.ResolveAgentConversationBinding(userID, selector)
}
func (h *step17SessionConversationHost) PublicScope(scope agentruntime.BusinessScope) agentruntime.BusinessScope {
	return platform.PublicAgentBusinessScope(scope)
}
func (h *step17SessionConversationHost) RunJSON(userID, id string) (json.RawMessage, error) {
	view, err := h.svc.CloudAgentRun(userID, id)
	if err != nil {
		return nil, err
	}
	return json.Marshal(view)
}
func newStep17SessionHistory(repo *repository.Repository, svc *Host) (*sessionconversation.History, error) {
	if repo == nil || svc == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	host := &step17SessionConversationHost{svc: svc}
	return &sessionconversation.History{Store: &step17SessionConversationStore{repo: repo}, Binding: host, Reader: host, ContextVersion: profiles.ContextContractVersion, Family: &step17SessionFamilyStore{repo: repo}}, nil
}

var _ sessionconversation.HistoryStore = (*step17SessionConversationStore)(nil)

func step17SessionCursor(cursor *sessionconversation.Cursor) *repository.CloudAgentHistoryCursor {
	if cursor == nil {
		return nil
	}
	return &repository.CloudAgentHistoryCursor{CreatedAt: cursor.CreatedAt, ID: cursor.ID}
}

func (s *step17SessionConversationStore) Conversations(userID string, cursor *sessionconversation.Cursor, limit int, binding model.AgentConversationBinding) ([]model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversations(userID, "", step17SessionCursor(cursor), limit, binding)
}

func (s *step17SessionConversationStore) Runs(userID, conversationID string, cursor *sessionconversation.Cursor, limit int) ([]model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversationRuns(userID, conversationID, step17SessionCursor(cursor), limit)
}

func (s *step17SessionConversationStore) QueueSummaries(userID string, ids []string) ([]sessionconversation.QueueSummary, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	rows, err := s.repo.AgentMessageQueueSummaries(userID, ids)
	if err != nil {
		return nil, err
	}
	result := make([]sessionconversation.QueueSummary, 0, len(rows))
	for id, row := range rows {
		result = append(result, sessionconversation.QueueSummary{ConversationID: id, Revision: row.Revision, QueuedCount: row.QueuedCount, Paused: row.Paused})
	}
	return result, nil
}

func (s *step17SessionConversationStore) Target(userID, id string, conversation bool) (*model.CloudAgentExecution, error) {
	if s == nil || s.repo == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	var row *model.CloudAgentExecution
	var err error
	if conversation {
		row, err = s.repo.LatestAgentConversationRun(userID, id)
	} else {
		row, err = s.repo.CloudAgentControlRow(userID, id)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("Agent 会话或运行不存在")
	}
	return row, err
}

func (s *step17SessionConversationStore) Exists(userID, conversationID string) (bool, error) {
	if s == nil || s.repo == nil {
		return false, sessionconversation.ErrUnavailable
	}
	return s.repo.CloudAgentConversationExists(userID, conversationID)
}

func (s *step17SessionConversationStore) Archive(userID, conversationID string) error {
	if s == nil || s.repo == nil {
		return sessionconversation.ErrUnavailable
	}
	return s.repo.ArchiveCloudAgentConversation(userID, conversationID)
}

// Family directory and queue reads use the same owner-scoped repository.
type step17SessionFamilyStore struct{ repo *repository.Repository }

func (s *step17SessionFamilyStore) Run(userID, id string) (*model.CloudAgentExecution, error) {
	return s.repo.CloudAgent(userID, id)
}
func (s *step17SessionFamilyStore) Directory(userID, canvasID string) ([]model.CloudAgentExecution, error) {
	return s.repo.CloudAgentConversations(userID, canvasID, nil, sessionconversation.DirectoryLimit)
}
func (s *step17SessionFamilyStore) FamilyRuns(userID, id string) ([]model.CloudAgentExecution, error) {
	return s.repo.CloudAgentConversationRuns(userID, id, nil, sessionconversation.DirectoryLimit)
}
func (s *step17SessionFamilyStore) FamilyEvents(userID, id string) ([]sessionconversation.FamilyEvent, error) {
	rows, err := s.repo.CloudAgentEventRecords(userID, id, 0, sessionconversation.EventLimit)
	if err != nil {
		return nil, err
	}
	events := make([]sessionconversation.FamilyEvent, 0, len(rows))
	for _, row := range rows {
		event := sessionevent.FromRecord(row)
		var payload sessionconversation.FamilyPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return nil, err
		}
		events = append(events, sessionconversation.FamilyEvent{ID: event.EventID, Kind: event.Type, Payload: payload, CreatedAt: event.CreatedAt})
	}
	return events, nil
}
func (s *step17SessionFamilyStore) Latest(userID, id string) (*model.CloudAgentExecution, error) {
	return s.repo.LatestAgentConversationRun(userID, id)
}
func (s *step17SessionFamilyStore) MessageByKey(userID, key string) (*model.AgentQueuedMessage, error) {
	return s.repo.AgentMessageByKey(userID, key)
}
func (s *step17SessionFamilyStore) Missing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

func (s *Host) sessionConversationFamily() sessionconversation.Family {
	family := sessionconversation.Family{Focus: cloudAgentFocusResolver{s}}
	if s != nil && s.AgentSessionHistory != nil {
		family.Store = s.AgentSessionHistory.Family
	}
	if s != nil {
		family.Host.Send = s.sendAgentConversationMessage
		family.Host.Receipt = s.agentMessageReceipt
	}
	return family
}
func cloudAgentFamilyEvents(state *cloudAgentRuntime) []sessionconversation.FamilyEvent {
	if state == nil {
		return nil
	}
	events := make([]sessionconversation.FamilyEvent, 0, len(state.Events))
	for _, event := range state.Events {
		payload := event.Payload
		events = append(events, sessionconversation.FamilyEvent{ID: event.EventID, Kind: event.Type, Payload: sessionconversation.FamilyPayload{ConversationID: stringField(payload, "conversationId"), ChildID: stringField(payload, "childId"), Name: stringField(payload, "name"), RunID: stringField(payload, "runId"), ParentID: stringField(payload, "parentConversationId"), ChildConversationID: stringField(payload, "childConversationId")}, CreatedAt: event.CreatedAt})
	}
	return events
}
func cloudAgentConversationFact(state *cloudAgentRuntime) *sessionconversation.Facts {
	if state != nil && state.RunContext != nil {
		return state.RunContext.Conversation
	}
	return nil
}
func (s *Host) cloudAgentConversationParentID(run *model.CloudAgentExecution, state *cloudAgentRuntime) string {
	return s.sessionConversationFamily().ParentID(run, cloudAgentFamilyEvents(state), cloudAgentConversationFact(state))
}
func (s *Host) cloudAgentResolveConversationFocusTitles(userID, canvasID string, titles []string) ([]string, error) {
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
func (s *Host) cloudAgentConversationCreate(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentConversationCreation, error) {
	if state == nil {
		return cloudAgentConversationCreation{}, sessionconversation.ErrUnavailable
	}
	family := s.sessionConversationFamily()
	family.Host.Create = func(req CloudAgentRequest, facts sessionconversation.Facts) (sessionconversation.Creation, error) {
		ctx := context.Background()
		if parentTask, err := s.repo.TaskForUser(run.UserID, state.ActiveTaskID); err == nil && parentTask != nil {
			ctx = correlation.WithRequest(ctx, correlation.IDs{RequestID: parentTask.RequestID, TraceID: parentTask.TraceID})
		}
		child, err := s.createCloudAgentRunScoped(ctx, run.UserID, req, "", &cloudAgentRunScope{PresetLookupSnapshots: append([]cloudAgentSkill(nil), state.Skills...), ConversationFacts: &facts})
		if err != nil {
			return sessionconversation.Creation{}, err
		}
		return sessionconversation.Creation{ConversationID: child.ConversationID, RunID: child.ID}, nil
	}
	created, err := family.Create(run, state.Request, call.Function.Arguments)
	if err != nil {
		return cloudAgentConversationCreation{}, err
	}
	if created.Fresh {
		value := created.Creation
		state.event(run.ID, "conversation_created", map[string]any{"name": value.Name, "conversationId": value.ConversationID, "runId": value.RunID, "promptSummary": value.PromptSummary})
	}
	return created.Creation, nil
}
func (s *Host) cloudAgentConversationSend(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	if state == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	result, err := s.sessionConversationFamily().Send(run, state.Request, cloudAgentFamilyEvents(state), cloudAgentConversationFact(state), call.ID, call.Function.Arguments)
	if err != nil {
		return nil, err
	}
	return map[string]any{"conversationName": result.ConversationName, "delivered": result.Delivered, "messageId": result.MessageID}, nil
}
func (s *Host) cloudAgentConversationStatus(run *model.CloudAgentExecution, state *cloudAgentRuntime) (any, error) {
	items, err := s.sessionConversationFamily().Status(run, cloudAgentFamilyEvents(state))
	if err != nil {
		return nil, err
	}
	projected := make([]map[string]any, 0, len(items))
	for _, item := range items {
		projected = append(projected, map[string]any{"name": item.Name, "state": item.State})
	}
	return map[string]any{"conversations": projected}, nil
}
func (s *Host) dispatchCloudAgentConversationTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) error {
	if !allowed {
		return nil
	}
	var result any
	var err error
	switch call.Function.Name {
	case "conversation_status":
		result, err = s.cloudAgentConversationStatus(run, state)
	case "conversation_create":
		var value cloudAgentConversationCreation
		value, err = s.cloudAgentConversationCreate(run, state, call)
		if err == nil {
			result = map[string]any{"conversationName": value.Name}
		}
	case "conversation_send":
		result, err = s.cloudAgentConversationSend(run, state, call)
	default:
		err = agentCapabilityConfigurationError("会话工具执行器不匹配", call.Function.Name)
	}
	return s.recordCloudAgentToolReceipt(run, state, call, result, err)
}
