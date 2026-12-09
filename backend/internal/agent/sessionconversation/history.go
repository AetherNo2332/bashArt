package sessionconversation

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type Cursor struct {
	CreatedAt time.Time
	ID        string
}

type Conversation struct {
	Scope             runtime.BusinessScope `json:"scope"`
	AgentDefinitionID string                `json:"agentDefinitionId"`
	Resumable         bool                  `json:"resumable"`
	ID                string                `json:"id"`
	CanvasID          string                `json:"canvasId"`
	Title             string                `json:"title"`
	LatestRunID       string                `json:"latestRunId"`
	Status            string                `json:"status"`
	Revision          int64                 `json:"revision"`
	CleanupPending    bool                  `json:"cleanupPending"`
	Archived          bool                  `json:"archived"`
	QueueRevision     int64                 `json:"queueRevision"`
	QueuedCount       int                   `json:"queuedCount"`
	QueuePaused       bool                  `json:"queuePaused"`
	WaitKind          string                `json:"waitKind,omitempty"`
	CreatedAt         time.Time             `json:"createdAt"`
	UpdatedAt         time.Time             `json:"updatedAt"`
}

type Page struct {
	Items      []Conversation `json:"items"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

type RunPage struct {
	Items      []json.RawMessage `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

type QueueSummary struct {
	ConversationID string
	Revision       int64
	QueuedCount    int
	Paused         bool
}

type HistoryStore interface {
	Conversations(userID string, cursor *Cursor, limit int, binding model.AgentConversationBinding) ([]model.CloudAgentExecution, error)
	Runs(userID, conversationID string, cursor *Cursor, limit int) ([]model.CloudAgentExecution, error)
	QueueSummaries(userID string, ids []string) ([]QueueSummary, error)
	Target(userID, id string, conversation bool) (*model.CloudAgentExecution, error)
	Exists(userID, conversationID string) (bool, error)
	Archive(userID, conversationID string) error
}

type BindingResolver interface {
	ConversationBinding(userID string, selector runtime.AgentConversationSelector) (model.AgentConversationBinding, error)
	PublicScope(runtime.BusinessScope) runtime.BusinessScope
}

type RunReader interface {
	RunJSON(userID, id string) (json.RawMessage, error)
}

type History struct {
	Family         FamilyStore
	Store          HistoryStore
	Binding        BindingResolver
	Reader         RunReader
	ContextVersion int
}

func DecodeCursor(value string, limit int) (*Cursor, error) {
	if limit < 1 || limit > 100 {
		return nil, kernel.BadAuthRequest("会话页大小必须是 1–100 之间的整数")
	}
	if value == "" {
		return nil, nil
	}
	if len(value) > 512 {
		return nil, kernel.BadAuthRequest("会话分页游标无效")
	}
	data, err := base64.RawURLEncoding.DecodeString(value)
	var cursor Cursor
	if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.CreatedAt.IsZero() || runtime.ValidateIdentifier(cursor.ID, "轮次 ID", 80) != nil {
		return nil, kernel.BadAuthRequest("会话分页游标无效")
	}
	return &cursor, nil
}

func EncodeCursor(row model.CloudAgentExecution) string {
	raw, _ := json.Marshal(Cursor{CreatedAt: row.CreatedAt, ID: row.ID})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (h *History) RequireTarget(userID, id string, conversation bool, selector runtime.AgentConversationSelector) error {
	if h == nil || nilPort(h.Store) || nilPort(h.Binding) {
		return ErrUnavailable
	}
	if err := runtime.ValidateIdentifier(id, "会话或运行 ID", 80); err != nil {
		return err
	}
	binding, err := h.Binding.ConversationBinding(userID, selector)
	if err != nil {
		return err
	}
	row, err := h.Store.Target(userID, id, conversation)
	if err != nil {
		return err
	}
	if row == nil {
		return kernel.NotFound("Agent 会话或运行不存在")
	}
	binding.AgentContextVersion = row.AgentContextVersion
	if row.AgentConversationBinding != binding {
		return kernel.NotFound("当前业务没有此 Agent 会话或运行")
	}
	return nil
}

func (h *History) Conversations(userID string, selector runtime.AgentConversationSelector, before string, limit int) (*Page, error) {
	if h == nil || nilPort(h.Store) || nilPort(h.Binding) {
		return nil, ErrUnavailable
	}
	cursor, err := DecodeCursor(before, limit)
	if err != nil {
		return nil, err
	}
	binding, err := h.Binding.ConversationBinding(userID, selector)
	if err != nil {
		return nil, err
	}
	rows, err := h.Store.Conversations(userID, cursor, limit+1, binding)
	if err != nil {
		return nil, err
	}
	page := &Page{Items: []Conversation{}}
	if len(rows) > limit {
		page.NextCursor = EncodeCursor(rows[limit-1])
		rows = rows[:limit]
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, conversationID(row))
	}
	queues, err := h.Store.QueueSummaries(userID, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]QueueSummary, len(queues))
	for _, queue := range queues {
		byID[queue.ConversationID] = queue
	}
	for _, row := range rows {
		page.Items = append(page.Items, h.view(row, byID[conversationID(row)]))
	}
	return page, nil
}

func conversationID(row model.CloudAgentExecution) string {
	if row.ConversationID != "" {
		return row.ConversationID
	}
	return row.ID
}

func (h *History) view(row model.CloudAgentExecution, queue QueueSummary) Conversation {
	return Conversation{ID: conversationID(row), CanvasID: row.CanvasID, Title: row.Title, LatestRunID: row.ID,
		Scope:             h.Binding.PublicScope(runtime.BusinessScope{Type: row.ScopeType, ID: row.ScopeID}),
		AgentDefinitionID: row.AgentDefinitionID, Resumable: row.AgentContextVersion == h.ContextVersion,
		Status: row.Status, Revision: row.Revision, CleanupPending: row.CleanupPending, Archived: row.ConversationArchived,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, WaitKind: row.WaitKind,
		QueueRevision: queue.Revision, QueuedCount: queue.QueuedCount, QueuePaused: queue.Paused}
}

func (h *History) requireConversation(userID, id string) error {
	if h == nil || nilPort(h.Store) {
		return ErrUnavailable
	}
	if userID == "" {
		return kernel.Unauthorized("请先登录")
	}
	if err := runtime.ValidateIdentifier(id, "会话 ID", 80); err != nil {
		return err
	}
	exists, err := h.Store.Exists(userID, id)
	if err != nil {
		return err
	}
	if !exists {
		return kernel.NotFound("Agent 对话不存在")
	}
	return nil
}

func (h *History) Archive(userID, id string) error {
	if err := h.requireConversation(userID, id); err != nil {
		return err
	}
	return h.Store.Archive(userID, id)
}

func (h *History) Runs(userID, conversationID, after string, limit int) (*RunPage, error) {
	if h == nil || nilPort(h.Reader) {
		return nil, ErrUnavailable
	}
	if userID == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	if err := runtime.ValidateIdentifier(conversationID, "会话 ID", 80); err != nil {
		return nil, err
	}
	cursor, err := DecodeCursor(after, limit)
	if err != nil {
		return nil, err
	}
	if err := h.requireConversation(userID, conversationID); err != nil {
		return nil, err
	}
	rows, err := h.Store.Runs(userID, conversationID, cursor, limit+1)
	if err != nil {
		return nil, err
	}
	page := &RunPage{Items: []json.RawMessage{}}
	if len(rows) > limit {
		page.NextCursor = EncodeCursor(rows[limit-1])
		rows = rows[:limit]
	}
	for _, row := range rows {
		raw, err := h.Reader.RunJSON(userID, row.ID)
		if err != nil {
			return nil, err
		}
		if !json.Valid(raw) {
			return nil, errors.New("invalid Agent run view JSON")
		}
		page.Items = append(page.Items, raw)
	}
	return page, nil
}
