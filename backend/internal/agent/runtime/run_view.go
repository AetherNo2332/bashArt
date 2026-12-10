package runtime

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/agent/sessionevent"
)

// CloudAgentRun is the public run wire contract. Opaque business payloads use
// Raw JSON and are encoded by their owner; no checkpoint type escapes here.
type CloudAgentRun struct {
	AgentDefinitionID      string                                `json:"agentDefinitionId,omitempty"`
	AgentDefinitionVersion int                                   `json:"agentDefinitionVersion,omitempty"`
	DramaEpisodeID         string                                `json:"dramaEpisodeId,omitempty"`
	Rules                  []RuleSnapshot                        `json:"rules,omitempty"`
	ContractVersion        string                                `json:"contractVersion"`
	Scope                  BusinessScope                         `json:"scope"`
	SkillRuntimeMode       string                                `json:"skillRuntimeMode,omitempty"`
	ID                     string                                `json:"id"`
	ConversationID         string                                `json:"conversationId"`
	UserPrompt             string                                `json:"userPrompt,omitempty"`
	IdempotencyKey         string                                `json:"idempotencyKey,omitempty"`
	CanvasID               string                                `json:"canvasId"`
	ParentID               string                                `json:"parentId,omitempty"`
	Status                 string                                `json:"status"`
	Revision               int64                                 `json:"revision"`
	RuntimePhase           string                                `json:"runtimePhase"`
	WaitKind               string                                `json:"waitKind,omitempty"`
	WaitID                 string                                `json:"waitId,omitempty"`
	WaitReason             string                                `json:"waitReason,omitempty"`
	CleanupPending         bool                                  `json:"cleanupPending,omitempty"`
	FailureMessage         string                                `json:"failureMessage,omitempty"`
	PermissionMode         string                                `json:"permissionMode"`
	Model                  string                                `json:"model"`
	ChannelID              string                                `json:"channelId,omitempty"`
	ChannelModelKey        string                                `json:"channelModelKey,omitempty"`
	LogicalModelID         string                                `json:"logicalModelId,omitempty"`
	CreatedAt              time.Time                             `json:"createdAt"`
	UpdatedAt              time.Time                             `json:"updatedAt"`
	Events                 []sessionevent.Event[json.RawMessage] `json:"events,omitempty"`
	// 事件已全量落库，运行详情只返回一页，因此必须把"这一页在整条日志里的位置"说清楚：
	// EventSeqBase 是本次返回的首条事件之前已入库的条数（不变量 events[i].seq ==
	// eventSeqBase + i + 1），EventCount 是该运行累计事件条数，LatestSeq 可直接当作下次
	// 增量读取的 sinceSeq，EventsTruncated 表示还有更早的记录没随本次返回。
	// 这四个字段**不用 omitempty**：零值本身是有信息的位置读数（例如首条之前无记录、
	// 没有更早的记录），省略会让客户端无法区分"为 0"与"服务端没给"。
	EventSeqBase           int                               `json:"eventSeqBase"`
	EventCount             int                               `json:"eventCount"`
	LatestSeq              int                               `json:"latestSeq"`
	EventsTruncated        bool                              `json:"eventsTruncated"`
	Skills                 []json.RawMessage                 `json:"skills,omitempty"`
	Approval               json.RawMessage                   `json:"approval,omitempty"`
	SpentCredits           float64                           `json:"spentCredits"`
	Step                   int                               `json:"step"`
	ActiveMessage          map[string]string                 `json:"activeMessage,omitempty"`
	PendingDirectorPreview *CloudAgentPendingDirectorPreview `json:"pendingDirectorPreview,omitempty"`
}

type CloudAgentPendingDirectorPreview struct {
	RunID          string    `json:"runId"`
	ConversationID string    `json:"conversationId"`
	CanvasID       string    `json:"canvasId"`
	Title          string    `json:"title,omitempty"`
	NodeID         string    `json:"nodeId,omitempty"`
	SceneID        string    `json:"sceneId"`
	ShotID         string    `json:"shotId,omitempty"`
	RequestID      string    `json:"requestId"`
	Duration       float64   `json:"duration"`
	FPS            int       `json:"fps"`
	Deadline       time.Time `json:"deadline"`
}

type CloudAgentPendingDirectorPreviewPage struct {
	Items []CloudAgentPendingDirectorPreview `json:"items"`
}

// CloudAgentRunViewOptions 是运行详情的读取选项：SinceSeq 只取该序号之后的增量，
// EventLimit 覆盖默认页大小。零值即默认视图（尾部一窗）。
type CloudAgentRunViewOptions struct {
	SinceSeq   int
	EventLimit int
	FromStart  bool
}

func (run *CloudAgentRun) SetEventPage(base, total int, options CloudAgentRunViewOptions) {
	run.EventSeqBase, run.EventCount = base, total
	if len(run.Events) > 0 {
		run.EventSeqBase = run.Events[0].Seq - 1
		run.LatestSeq = run.Events[len(run.Events)-1].Seq
	}
	run.EventsTruncated = options.SinceSeq == 0 && !options.FromStart && len(run.Events) < total
}
