package sessionconversation

import (
	"time"
	"yingce/backend/internal/agent/message"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

const DirectoryLimit = 1000
const EventLimit = 500

type Facts struct {
	Name       string `json:"name"`
	ParentID   string `json:"parentConversationId,omitempty"`
	ParentName string `json:"parentName,omitempty"`
}
type Child struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	RunID     string    `json:"runId"`
	CreatedAt time.Time `json:"createdAt"`
}
type FamilyPayload struct {
	ConversationID      string `json:"conversationId"`
	ChildID             string `json:"childId"`
	Name                string `json:"name"`
	RunID               string `json:"runId"`
	ParentID            string `json:"parentConversationId"`
	ChildConversationID string `json:"childConversationId"`
}
type FamilyEvent struct {
	ID, Kind  string
	Payload   FamilyPayload
	CreatedAt time.Time
}
type Creation struct{ ConversationID, Name, RunID, PromptSummary string }
type Created struct {
	Creation Creation
	Fresh    bool
}
type FamilyStore interface {
	Run(userID, id string) (*model.CloudAgentExecution, error)
	Directory(userID, canvasID string) ([]model.CloudAgentExecution, error)
	FamilyRuns(userID, conversationID string) ([]model.CloudAgentExecution, error)
	FamilyEvents(userID, runID string) ([]FamilyEvent, error)
	Latest(userID, conversationID string) (*model.CloudAgentExecution, error)
	MessageByKey(userID, key string) (*model.AgentQueuedMessage, error)
	Missing(error) bool
}
type FamilyHost struct {
	Create  func(runtime.CloudAgentRequest, Facts) (Creation, error)
	Send    func(userID, conversationID string, input message.AgentConversationMessageRequest) (*message.AgentMessageReceipt, error)
	Receipt func(userID, conversationID, messageID string) (*message.AgentMessageReceipt, error)
}
type Family struct {
	Store FamilyStore
	Focus FocusResolver
	Host  FamilyHost
}

func (f Family) Identity(run *model.CloudAgentExecution) (id, name string) {
	if run == nil {
		return "", ""
	}
	id, name = run.ConversationID, run.Title
	if id != "" && name != "" {
		return
	}
	if nilPort(f.Store) {
		return
	}
	fresh, err := f.Store.Run(run.UserID, run.ID)
	if err != nil || fresh == nil {
		return
	}
	if id == "" {
		id = fresh.ConversationID
		if id == "" {
			id = fresh.ID
		}
	}
	if name == "" {
		name = fresh.Title
	}
	return
}
func (f Family) FindByName(userID, canvasID, name string) (*model.CloudAgentExecution, error) {
	if nilPort(f.Store) {
		return nil, ErrUnavailable
	}
	rows, err := f.Store.Directory(userID, canvasID)
	if err != nil {
		return nil, err
	}
	for index := range rows {
		if !rows[index].ConversationArchived && rows[index].Title == name {
			return &rows[index], nil
		}
	}
	return nil, nil
}
func (f Family) Events(run *model.CloudAgentExecution, pending []FamilyEvent, kind string) ([]FamilyEvent, error) {
	if run == nil {
		return nil, nil
	}
	if nilPort(f.Store) {
		return nil, ErrUnavailable
	}
	id, _ := f.Identity(run)
	runs, err := f.Store.FamilyRuns(run.UserID, id)
	if err != nil {
		return nil, err
	}
	events := make([]FamilyEvent, 0, len(runs))
	seenRun := map[string]bool{}
	seenEvent := map[string]bool{}
	collect := func(event FamilyEvent) {
		if event.ID != "" && !seenEvent[event.ID] && (kind == "" || event.Kind == kind) {
			seenEvent[event.ID] = true
			events = append(events, event)
		}
	}
	for _, candidate := range runs {
		if seenRun[candidate.ID] {
			continue
		}
		seenRun[candidate.ID] = true
		rows, err := f.Store.FamilyEvents(candidate.UserID, candidate.ID)
		if err != nil && !f.Store.Missing(err) {
			return nil, err
		}
		for _, event := range rows {
			collect(event)
		}
	}
	for _, event := range pending {
		collect(event)
	}
	return events, nil
}
func Children(events []FamilyEvent) []Child {
	children := make([]Child, 0, len(events))
	seen := map[string]int{}
	for _, event := range events {
		payload := event.Payload
		id := payload.ConversationID
		if id == "" {
			id = payload.ChildID
		}
		if id == "" || payload.Name == "" {
			continue
		}
		child := Child{ID: id, Name: payload.Name, RunID: payload.RunID, CreatedAt: event.CreatedAt}
		if index, ok := seen[id]; ok {
			children[index] = child
			continue
		}
		seen[id] = len(children)
		children = append(children, child)
	}
	return children
}
func (f Family) ParentID(run *model.CloudAgentExecution, pending []FamilyEvent, facts *Facts) string {
	if facts != nil {
		return facts.ParentID
	}
	events, err := f.Events(run, pending, "conversation_parent")
	if err != nil {
		return ""
	}
	id, _ := f.Identity(run)
	for _, event := range events {
		if event.Payload.ChildConversationID == id {
			return event.Payload.ParentID
		}
	}
	return ""
}
