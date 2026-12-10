package pi

import (
	"encoding/json"
	agentcapability "yingce/backend/internal/agent/capability"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentskill "yingce/backend/internal/agent/skill"
)

// WorkerCall is the concrete worker wire contract. Arguments remains the exact
// JSON string emitted by the model, including malformed arguments to reject.
type WorkerCall struct {
	ID               string `json:"id"`
	Type             string `json:"type,omitempty"`
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
	Function         struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type ToolBatchRequest struct {
	TaskID string       `json:"taskId"`
	Calls  []WorkerCall `json:"calls"`
}

type SnapshotVisionBudget struct {
	MaxImages int `json:"maxImages"`
	MaxCost   int `json:"maxCost"`
}

type Snapshot struct {
	RunID                    string                         `json:"runId"`
	PiSessionID              string                         `json:"piSessionId"`
	PiSessionRevision        int64                          `json:"piSessionRevision"`
	PiSessionLeaseEpoch      int64                          `json:"piSessionLeaseEpoch"`
	PiSessionHeader          json.RawMessage                `json:"piSessionHeader"`
	PiSessionEntries         []SessionEntry                 `json:"piSessionEntries"`
	HistoricalToolReceipts   []HistoricalToolReceipt        `json:"historicalToolReceipts,omitempty"`
	VisionBatchBudget        *SnapshotVisionBudget          `json:"visionBatchBudget,omitempty"`
	VisionRequestTail        bool                           `json:"visionRequestTail,omitempty"`
	PiActiveLeafID           string                         `json:"piActiveLeafId,omitempty"`
	UserID                   string                         `json:"userId"`
	Revision                 int64                          `json:"revision"`
	Status                   string                         `json:"status"`
	Request                  agentruntime.CloudAgentRequest `json:"request"`
	ModelLimits              agentruntime.ContextBudget     `json:"modelLimits"`
	Canonical                json.RawMessage                `json:"canonical"`
	RunContext               []RunContextMessage            `json:"runContext,omitempty"`
	ActiveTask               string                         `json:"activeTaskId,omitempty"`
	LastTaskID               string                         `json:"lastTaskId,omitempty"`
	PendingToolBatch         *ToolBatchRequest              `json:"pendingToolBatch,omitempty"`
	NoToolTaskID             string                         `json:"noToolTaskId,omitempty"`
	NoToolNudge              string                         `json:"noToolNudge,omitempty"`
	ModelFailureTaskID       string                         `json:"modelFailureTaskId,omitempty"`
	ModelFailureNudge        string                         `json:"modelFailureNudge,omitempty"`
	PendingInterjections     []PendingInterjection          `json:"pendingInterjections,omitempty"`
	PendingContextCompaction *PendingContextCompaction      `json:"pendingContextCompaction,omitempty"`
	Tools                    []ToolSpec                     `json:"tools"`
	CapabilityDirectory      agentcapability.DirectoryView  `json:"capabilityDirectory"`
	ToolCatalog              []string                       `json:"toolCatalog"`
	PiMessages               []json.RawMessage              `json:"piMessages"`
	Opened                   []string                       `json:"openedCategories"`
	Harness                  *agentruntime.HarnessSnapshot  `json:"harness,omitempty"`
	SkillRuntimeMode         string                         `json:"skillRuntimeMode"`
	Skills                   []agentskill.NativeSnapshot    `json:"skills,omitempty"`
}
