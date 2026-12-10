package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/agent/runlife"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionevent"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/text"

	agentscheduler "yingce/backend/internal/agent/scheduler"
	agentworkspace "yingce/backend/internal/agent/workspace"
	"yingce/backend/internal/agentcontext"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand/plan"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
	"yingce/backend/internal/repository"
)

// A deterministic checkpoint failure must not be retried forever like a transient DB error.
var errCloudAgentCheckpoint = sessionevent.ErrCheckpoint

type providerTextMessage = generation.TextMessage
type providerMedia = generation.Media
type canonicalAgentRequest = generation.CanonicalAgentRequest
type providerPayloadError = provider.PayloadError
type providerHTTPError = provider.HTTPError

const textModelImageCompressionMaxInput = text.ImageCompressionMaxInput

var cloneStringAnyMap = text.CloneStringAnyMap
var textModelImageOversizedMessage = text.ImageOversizedMessage
var textModelImageRejectable = text.ImageRejectable
var stringField = generation.StringField

type cloudAgentEvent struct {
	EventID   string         `json:"eventId"`
	RunID     string         `json:"runId"`
	Seq       int            `json:"seq"`
	Type      string         `json:"type"`
	Payload   map[string]any `json:"payload"`
	CreatedAt time.Time      `json:"createdAt"`
}
type cloudAgentCall = canvasruntime.Call
type cloudAgentCachedToolResult = canvasruntime.CachedToolResult
type cloudAgentReadLoopError = canvasruntime.ReadLoopError

type cloudAgentApproval struct {
	Prepared  *cloudAgentPreparedMedia  `json:"prepared,omitempty"`
	ModelName string                    `json:"modelName,omitempty"`
	ID        string                    `json:"approvalId"`
	Call      cloudAgentCall            `json:"call"`
	CallHash  string                    `json:"callHash,omitempty"`
	Preview   cloudAgentApprovalPreview `json:"preview"`
	Decision  string                    `json:"decision,omitempty"`
	Reason    string                    `json:"reason,omitempty"`
	QuoteHash string                    `json:"quoteHash,omitempty"`
}
type cloudAgentRuntime struct {
	Capabilities      *AgentCapabilitySnapshot `json:"capabilities,omitempty"`
	Context           *AgentContextSnapshot    `json:"context,omitempty"`
	Rules             []AgentRuleSnapshot      `json:"rules,omitempty"`
	MediaBatch        *cloudAgentMediaBatch    `json:"mediaBatch,omitempty"`
	ToolSchemaVersion string                   `json:"toolSchemaVersion,omitempty"`
	Workspace         *WorkspaceSnapshot       `json:"workspace,omitempty"`
	// RunContext 是 Run 级不可变事实快照（用户指令、画布目录、短剧目标）；Pi 与 Go 每步从这里重建。
	RunContext *cloudAgentRunContextSnapshot `json:"runContext,omitempty"`
	// SystemPromptSections 是上一步 SDK 实际物化的系统提示分段（含 <skills>/<cwd>），仅用于计量。
	SystemPromptSections []PiSystemPromptSection `json:"systemPromptSections,omitempty"`
	RuntimeRunID         string                  `json:"-"`
	// RuntimeTraceID/RuntimeRequestID 是创建 run 的请求关联标识，随 checkpoint 冻结，
	// 用来把后续步骤与 Worker 侧的观测事件接回同一次 HTTP 请求；实体 ID 不能冒充 trace。
	RuntimeTraceID      string                   `json:"runtimeTraceId,omitempty"`
	RuntimeRequestID    string                   `json:"runtimeRequestId,omitempty"`
	SkillRuntimeMode    string                   `json:"skillRuntimeMode,omitempty"`
	Request             CloudAgentRequest        `json:"request"`
	Policy              cloudAgentPolicySnapshot `json:"policy"`
	ParentID            string                   `json:"parentId,omitempty"`
	Fingerprint         string                   `json:"fingerprint,omitempty"`
	ResolvedFingerprint string                   `json:"resolvedFingerprint,omitempty"`
	CreativeAnchor      cloudAgentCreativeAnchor `json:"creativeAnchor,omitempty"`
	TextHistory         []providerTextMessage    `json:"textHistory,omitempty"`
	Skills              []cloudAgentSkill        `json:"skills"`
	// Memory 是建 run 时冻结的长期记忆快照（只读参考数据）；本轮内的修改只体现在工具回执里。
	Memory            cloudAgentMemorySnapshot `json:"memory,omitempty"`
	SkillReads        map[string]bool          `json:"skillReads,omitempty"`
	Canonical         canonicalAgentRequest    `json:"canonical"`
	DisclosureVersion int                      `json:"disclosureVersion,omitempty"`
	// PromptContract 是"运行创建时装配提示所用的 Harness 内容身份"（Node 侧 sha256）。
	//
	// 为什么必须固化：Node 在 worker 启动时读一次 Harness，然后把同一个对象用于它领取的
	// **每一条**运行（`server.ts` 的 `harness` 在 while 循环外）。运维改了
	// SYSTEM.md/AGENTS.md 再重启，在途运行就会**静默换提示** —— 既违反"首步与后续步同一份
	// 快照"，也违反"恢复不得重读新版磁盘文件"。运行恢复继续核对冻结的 Harness 内容身份。
	PromptContract          string   `json:"promptContract,omitempty"`
	SelectedToolCategory    string   `json:"selectedToolCategory,omitempty"`
	ActivatedToolCategories []string `json:"activatedToolCategories,omitempty"`
	AdvertisedToolNames     []string `json:"advertisedToolNames,omitempty"`
	// 首步合同（P1.5）：合同版本、阶段、不可变快照与占位任务的持久化位置。
	// 旧运行的 ContractVersion 为 0，这些字段全部留空，行为与迁移前一致。
	ContractVersion int `json:"contractVersion,omitempty"`
	// Phase 只取值 awaiting_first_step（见 cloudAgentPhaseAwaitingFirstStep）。
	Phase string `json:"phase,omitempty"`
	// Snapshot 是本轮不可变的提示合同；首个模型步补齐 Harness 正文，之后只比对不重写。
	Snapshot *cloudAgentContractSnapshot `json:"contractSnapshot,omitempty"`
	// PlaceholderTaskID 是承载本轮报价预留的占位任务（当前实现里等于运行 ID）。
	PlaceholderTaskID    string `json:"placeholderTaskId,omitempty"`
	ActiveTaskID         string `json:"activeTaskId"`
	PiNoToolTaskID       string `json:"piNoToolTaskId,omitempty"`
	PiNoToolNudge        string `json:"piNoToolNudge,omitempty"`
	PiModelFailureTaskID string `json:"piModelFailureTaskId,omitempty"`
	PiModelFailureNudge  string `json:"piModelFailureNudge,omitempty"`
	ActiveTextDraft      string `json:"activeTextDraft,omitempty"`
	MediaTaskID          string `json:"mediaTaskId,omitempty"`
	// PendingGenerations 是已提交、尚未回写的媒体生成：工具提交后立即返回，
	// 完成时由 settleCloudAgentPendingGenerations 回写画布并以系统通知告知 Agent。
	PendingGenerations []cloudAgentPendingGeneration `json:"pendingGenerations,omitempty"`
	TaskIDs            []string                      `json:"taskIds"`
	Step               int                           `json:"step"`
	Generations        int                           `json:"generations"`
	VideoSeconds       int                           `json:"videoSeconds"`
	Calls              []cloudAgentCall              `json:"calls"`
	CallIndex          int                           `json:"callIndex"`
	// DirectorPreview 是 director preview 等待浏览器视口回传的持久挂起点。
	DirectorPreview *cloudAgentDirectorPreview `json:"directorPreview,omitempty"`
	// ToolRepairs is counted per tool so reads do not reset write-argument repairs.
	ToolRepairs map[string]cloudAgentToolRepair `json:"toolRepairs,omitempty"`
	// EnvironmentConflicts 按工具名记录画布并发冲突（过期快照 / 节点被用户占用），与 ToolRepairs 分开计数。
	EnvironmentConflicts   map[string]cloudAgentEnvironmentConflict `json:"environmentConflicts,omitempty"`
	Approval               *cloudAgentApproval                      `json:"approval,omitempty"`
	AutoPreparedMedia      *cloudAgentPreparedMedia                 `json:"autoPreparedMedia,omitempty"`
	AutoPreparedCallHash   string                                   `json:"autoPreparedCallHash,omitempty"`
	Decisions              map[string]string                        `json:"decisions"`
	DecisionSettings       map[string]string                        `json:"decisionSettings,omitempty"`
	DecisionPreparedHashes map[string]string                        `json:"decisionPreparedHashes,omitempty"`
	ActionNudged           bool                                     `json:"actionNudged,omitempty"`
	EmptyOutputNudged      int                                      `json:"emptyOutputNudged,omitempty"`
	// EmptyOutputEscalated 记录"空输出已经升级重试过几次"（关思考 + 放大输出预算）。
	EmptyOutputEscalated int `json:"emptyOutputEscalated,omitempty"`
	// StreamStallRetried 记录"中转在流中途断开后已经重试过几次"。
	StreamStallRetried int `json:"streamStallRetried,omitempty"`
	// TruncatedStepEscalated 记录"输出被输出上限截断后已经升级重试过几次"。
	// 空输出恢复会关思考并放大输出预算，重发同一步。
	TruncatedStepEscalated int `json:"truncatedStepEscalated,omitempty"`
	// EscalationRestore 保存"升级之前"的 ForceThinkingOff / BoostStepOutputBudget，
	// 重试被接受（或撞上别的失败阶梯）后复位，避免一次截断让本轮余下所有步骤都受开关影响。
	EscalationRestore *cloudAgentEscalationRestore `json:"escalationRestore,omitempty"`
	// ForceThinkingOff 让本步请求强制关闭上游思考：思考模型偶发把整个输出预算花在推理上，
	// 结果正文与工具调用皆空（实测 output_tokens 正好等于 maxOutputTokens）。
	ForceThinkingOff bool `json:"forceThinkingOff,omitempty"`
	// BoostStepOutputBudget 让本步请求使用放大后的输出预算（配合关思考重试）。
	BoostStepOutputBudget bool `json:"boostStepOutputBudget,omitempty"`
	// CanvasRead 是读账本：服务端记录的「本 run 读取画布时看到了什么」。
	// 它替代模型携带的版本令牌，是画布写入新鲜度的唯一权威。
	CanvasRead *cloudAgentCanvasReadLedger `json:"canvasRead,omitempty"`
	// ServerSnapshotHashes 是服务端在模型边界剥离版本令牌时静默记下的值。
	// 它只供写调用到达 dispatch 时按工具名注入执行用 clone；不进模型上下文，
	// 不改 state.Calls，也不参与审批 CallHash / piSameCalls 的逐字校验。
	ServerSnapshotHashes map[string]string `json:"serverSnapshotHashes,omitempty"`
	// CanvasPlanState 是门面返回的不透明执行游标，只记录 op ID / 状态 / 错误，
	// 不进 state.Calls（避免破坏 piSameCalls 逐字校验），也不保存 revision / snapshotHash。
	CanvasPlanState *plan.PlanState `json:"canvasPlanState,omitempty"`
	// StepLimits 是本步实际生效的执行边界（管理员策略解析结果），只用于构造请求与展示压力读数，
	// 因此不进状态 JSON：每次推进都按当时的策略重新解析，改配置无需重发本轮。
	StepLimits cloudAgentStepLimits `json:"-"`
	// Refreshed at new model/tool admission; persisted so an admitted batch can resume.
	CallLimits cloudAgentCallLimits `json:"callLimits"`
	// ContextCompactionCount 是本轮已经压过几次：压完仍超阈值时不要无限暂停。
	ContextCompactionCount int `json:"contextCompactionCount,omitempty"`
	// ContextCheckpoint / ContextCompaction / HistoryIncludesCurrent 是语义压缩的状态面。
	ContextCheckpoint      *agentcontext.Checkpoint     `json:"contextCheckpoint,omitempty"`
	ContextCompaction      *cloudAgentContextCompaction `json:"contextCompaction,omitempty"`
	HistoryIncludesCurrent bool                         `json:"historyIncludesCurrent,omitempty"`
	// ImageInspectCounts 记录本轮内每张图被查看的次数，用于"同一张图不要反复看"的护栏。
	ImageInspectCounts map[string]int `json:"imageInspectCounts,omitempty"`
	// ToolReadResults / ToolReadReplays 是只读快照工具的同参缓存与重放计数（上游护栏）。
	ToolReadResults    map[string]cloudAgentCachedToolResult `json:"toolReadResults,omitempty"`
	ToolReadReplays    map[string]int                        `json:"toolReadReplays,omitempty"`
	readCacheExecution bool                                  `json:"-"`
	// ImageObservations 是本轮的视觉事实账本：节点 ID → 模型为该节点写下的那句话。
	// 它是图片被裁掉之后模型还能依据什么的唯一来源（裁剪占位符直接引用这里的内容），
	// 也是"这张图看过、不必再看"的判据 —— 附图次数不是，附图成功也不代表识别成功。
	ImageObservations map[string]cloudAgentImageObservation `json:"imageObservations,omitempty"`
	// ImageObservationSignatures 是"附图时这张图的内容指纹"（bytes/width/height 组合）：
	// 同一个节点 ID 换了图时，用它让旧观察立即失效，不然旧画面事实会一直挂在同一 ID 上。
	ImageObservationSignatures map[string]string `json:"imageObservationSignatures,omitempty"`
	// PendingImageObservations 是"刚附图、还等模型写观察"的节点清单；模型下一步的正文
	// 才会被记为观察。它必须进检查点：一次转移只执行一个工具调用，跨转移会重新解码状态，
	// 进程内字段必然为空（同 PendingImageInspections）。
	PendingImageObservations []string `json:"pendingImageObservations,omitempty"`
	// AgentImagesInContext 是本步请求里实际带图的数量（装配后统计）。它决定"这张图"这类
	// 指代能否安全归属：上下文里还留着更早的图时，指代可能指着上一张。
	AgentImagesInContext int `json:"agentImagesInContext,omitempty"`
	// ImageInspectionReads 以“节点 + 资源 + 画布 revision”为 key，避免同一张图在
	// 同一版本的画布里反复触发视觉输入。画布内容变化后 key 自然变化，允许重新识别。
	ImageInspectionReads map[string]int `json:"imageInspectionReads,omitempty"`
	// Only admitted provider envelopes prove delivery; durable history can contain
	// images excluded by Pi's model-facing projection.
	DeliveredImageSHAs map[string]string `json:"deliveredImageSHAs,omitempty"`
	// Comparisons may resend an observed SHA once per exact inspection call.
	DeliveredImageComparisons map[string]string `json:"deliveredImageComparisons,omitempty"`
	// ImageInspectCalls 记录本轮所有图片识别工具调用次数（包括只回执文字的重复调用）。
	// 它与 ImageInspectCounts 一起进检查点，防止模型通过 refresh 或切换节点绕过总预算。
	ImageInspectCalls int `json:"imageInspectCalls,omitempty"`
	// ReadToolCalls 记录本轮会读取运行时只读快照的工具调用次数。除了同参缓存护栏，
	// 还需要一个跨参数的总上限，防止模型通过不断变化 offset/nodeIds 绕过重复读取保护。
	ReadToolCalls int `json:"readToolCalls,omitempty"`
	// MemoryWriteCalls 是本轮 memory_update 的调用次数，上限 agentMemoryCallsPerRun。
	MemoryWriteCalls int `json:"memoryWriteCalls,omitempty"`
	// Native Skill pages share the read budget; retries of the same step/page are free.
	NativeReadBudgetKeys map[string]bool `json:"nativeReadBudgetKeys,omitempty"`
	// Tool calls commit individually. Keep prepared resource references in the
	// checkpoint until the entire tool batch is ready for model projection.
	PendingImageInspections []cloudAgentImageInspection `json:"pendingImageInspections,omitempty"`
	VisionBatchBudget       cloudAgentVisionBatchBudget `json:"visionBatchBudget,omitempty"`
	VisionRequestTail       bool                        `json:"visionRequestTail,omitempty"`
	// Queue entries are consumed only after the corresponding model step succeeds.
	VisionQueue           []cloudAgentVisionGroup    `json:"visionQueue,omitempty"`
	VisionProjectedGroups int                        `json:"visionProjectedGroups,omitempty"`
	VisionProjectedImages []cloudAgentVisionDelivery `json:"visionProjectedImages,omitempty"`
	VisionQueuedBatchID   string                     `json:"visionQueuedBatchId,omitempty"`
	// ToolScope 是"自动纠错进入收紧档"时本轮只开放的工具有限集合（见
	// cloud_agent_tool_repair.go）。为空表示不限制；它在下一步生效、修好后清空，
	// 与 callAdmissions 同理必须进检查点（一次推进一个调用，跨多次转移）。
	ToolScope []string `json:"toolScope,omitempty"`
	// CallAdmissions 是本批每个调用的预检结论（见 cloud_agent_tool_preflight.go）。
	// 与 PendingImageInspections 同理必须进检查点：执行是一个调用一次转移，进程内字段
	// 活不到下一个调用。旧检查点缺这个字段时按"未预检、直接放行"处理。
	CallAdmissions       []cloudAgentCallAdmission               `json:"callAdmissions,omitempty"`
	StoryboardTaskID     string                                  `json:"storyboardTaskId,omitempty"`
	TransientReferences  map[string]cloudAgentTransientReference `json:"transientReferences,omitempty"`
	Plan                 []cloudAgentPlanItem                    `json:"plan,omitempty"`
	PendingInterjections []cloudAgentInterjection                `json:"pendingInterjections,omitempty"`
	InterjectionIDs      []string                                `json:"interjectionIds,omitempty"`
	// StartPermissionMode 是首次运行中切换权限前的开局权限（为空表示从未切换）：
	// 系统提示与 prompt cache 身份按它冻结，执行判定读 Request.PermissionMode。
	StartPermissionMode string                       `json:"startPermissionMode,omitempty"`
	PermissionChanges   []cloudAgentPermissionChange `json:"permissionChanges,omitempty"`
	// PiModelStepFingerprint 绑定最近一次模型任务的完整请求，确保丢响应重投复用原任务；
	// 同一在途任务收到不同请求正文时拒绝，而不是静默复用。
	PiModelStepFingerprint string `json:"piModelStepFingerprint,omitempty"`
	// 最近一次已发出的步骤请求（模型调用）的本地计价，与上游实测用量配成锚点用。
	// 估算与实测指向同一个 canonical：估算取自任务 input 里实际发出的那份，
	// 因此"信封一致"是构造保证，不需要额外比对。
	LastStepTaskID string `json:"lastStepTaskId,omitempty"`
	// PiToolBatchTaskID binds the admitted call IDs and receipts to the model
	// step that emitted them. Model providers may reuse call IDs across turns.
	PiToolBatchTaskID            string                     `json:"piToolBatchTaskId,omitempty"`
	PiAssistantCheckpointTaskID  string                     `json:"piAssistantCheckpointTaskId,omitempty"`
	PiAssistantCheckpointEntryID string                     `json:"piAssistantCheckpointEntryId,omitempty"`
	PiToolBatchAssistantEntryID  string                     `json:"piToolBatchAssistantEntryId,omitempty"`
	LastStepOperation            string                     `json:"lastStepOperation,omitempty"`
	LastStepEstimate             int                        `json:"lastStepEstimate,omitempty"`
	LastStepPressure             *cloudAgentContextPressure `json:"lastStepPressure,omitempty"`
	LastStepSourceBytes          int                        `json:"lastStepSourceBytes,omitempty"`
	// LastStepBreakdown 是这一步"实际发出去的信封"的占用构成（准入时算好并冻结）。
	// 运行态 canonical 与真实请求不是同一份：它含全量工具目录，也不含 Node 拼在策略后的
	// Harness 块。after_request 若从它重算，同一步前后两条读数的 system/tools 桶会对不上。
	LastStepBreakdown map[string]any `json:"lastStepBreakdown,omitempty"`
	// TokenAnchor 是上一步上游上报的用量（模型自己的分词器计数），上下文压力的权威锚点。
	TokenAnchor *cloudAgentTokenAnchor `json:"tokenAnchor,omitempty"`
	// EventSeqBase 是本次载入的事件窗口之前"已入库"的条数（只在内存里，不落检查点）：
	// 不变量是 events[i].Seq == EventSeqBase + i + 1。事件全量在上游的
	// cloud_agent_event_records，内存只保留最近一窗供摘要、记忆提取与卡死判定使用，
	// 运行详情仍按 seq 分页读表。
	EventSeqBase int `json:"-"`
	// LastStepSignature / Model / ChannelID 记录"发出去的那份信封"的口径（上游 #601 新增）：
	// 锚点作废要按实际信封比对，不能拿运行态副本替代；LastStepWindowTokens 是定锚时的窗口，
	// 窗口变了同一个 token 数含义就不同。
	LastStepSignature    string `json:"lastStepSignature,omitempty"`
	LastStepModel        string `json:"lastStepModel,omitempty"`
	LastStepChannelID    string `json:"lastStepChannelId,omitempty"`
	LastStepWindowTokens int    `json:"lastStepWindowTokens,omitempty"`
	// ContextWindowKnown 记录本轮是否已经看到过"模型窗口已确认"的读数：从"未确认"变为
	// "已确认"时要落一条 context_transition，消费方据此标"模型窗口已识别"，
	// 而不是把口径切换画成上下文骤降。
	ContextWindowKnown bool              `json:"contextWindowKnown,omitempty"`
	Events             []cloudAgentEvent `json:"events"`
	// CompletionNudges 是本轮"候选收尾被闸门拦下"的累计次数，CompletionNudgeAttempt 是
	// **同一阻塞原因**（指纹）下的次数，CompletionNudgeFingerprint 是当前指纹。
	// 三者都要进检查点：一次推进是一次转移，进程内字段活不到下一次（工作项 A）。
	CompletionNudges           int    `json:"completionNudges,omitempty"`
	CompletionNudgeAttempt     int    `json:"completionNudgeAttempt,omitempty"`
	CompletionNudgeFingerprint string `json:"completionNudgeFingerprint,omitempty"`
}

type cloudAgentTransientReference struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	MIMEType   string    `json:"mimeType"`
	ResourceID string    `json:"resourceId"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

func (s *Host) ensureCloudAgentExecution(task *model.Task, initial cloudAgentState) error {
	if task == nil {
		return agentruntime.ErrSeedPort
	}
	seed, err := agentruntime.PlanExecutionSeed(json.RawMessage(task.InputJSON), cloudAgentToolDisclosureVersion, agentruntime.ExecutionSeedPorts{
		StripSystem: stripCloudAgentPlanBlock,
		StripMessages: func(raw json.RawMessage) (json.RawMessage, error) {
			var messages []map[string]any
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &messages); err != nil {
					return nil, err
				}
			}
			return json.Marshal(stripCloudAgentRuntimeContext(messages))
		},
		EligibleTools: func() (json.RawMessage, error) {
			return json.Marshal(compileRegisteredAgentTools(initial.Request, kernel.FirstNonEmpty(initial.SkillRuntimeMode, cloudAgentSkillRuntimeLegacy), initial.Capabilities))
		},
		ToolNames: func(raw json.RawMessage) ([]string, error) {
			var tools []map[string]any
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &tools); err != nil {
					return nil, err
				}
			}
			return cloudAgentToolNames(tools), nil
		}, Category: cloudAgentIsToolCategory,
	})
	if err != nil {
		return err
	}
	var canonical, actual canonicalAgentRequest
	if err = json.Unmarshal(seed.Canonical, &canonical); err != nil {
		return err
	}
	if err = json.Unmarshal(seed.ActualCanonical, &actual); err != nil {
		return err
	}
	var history []providerTextMessage
	if len(seed.History) > 0 {
		if err = json.Unmarshal(seed.History, &history); err != nil {
			return err
		}
	}
	limits, err := s.cloudAgentStepLimits()
	if err != nil {
		return err
	}
	state := cloudAgentRuntime{Context: initial.Context, Capabilities: initial.Capabilities, Request: initial.Request, SkillRuntimeMode: initial.SkillRuntimeMode, Policy: initial.Policy, ParentID: initial.ParentID, Fingerprint: initial.Fingerprint, CreativeAnchor: initial.CreativeAnchor, TextHistory: history, Skills: initial.Skills, Canonical: canonical, Decisions: map[string]string{}, Plan: initial.Plan, Events: []cloudAgentEvent{}, StepLimits: limits, CallLimits: limits.CallLimits, RuntimeTraceID: task.TraceID, RuntimeRequestID: task.RequestID, DisclosureVersion: seed.DisclosureVersion, AdvertisedToolNames: seed.AdvertisedNames}
	s.RecordObservability(observability.Event{TaskID: task.ID, RunID: task.ID, TraceID: task.TraceID, Kind: observability.KindTask, Status: observability.StatusRunning, StartedAt: time.Now().UTC(), Model: seed.Model, PromptVersion: state.Fingerprint})
	pressure := s.cloudAgentContextPressure(actual, initial.Request.Prompt, initial.Request)
	skills := make([]string, 0, len(initial.Skills))
	for _, skill := range initial.Skills {
		skills = append(skills, skill.ID)
	}
	plan := agentruntime.PlanExecutionFirstStep(agentruntime.ExecutionFirstStepFacts{TaskID: task.ID, Model: seed.Model, ChannelID: seed.ChannelID, Operation: cloudAgentStepOperation, Signature: cloudAgentRequestSignature(&state, actual, seed.ChannelID, seed.Model), EstimatedTokens: pressure.EstimatedInputTokens, SourceBytes: pressure.SourceBytes, WindowTokens: pressure.ContextWindowTokens, WindowConfigured: pressure.ModelLimitConfigured}, skills)
	state.ActiveTaskID, state.TaskIDs, state.Step = plan.ActiveTaskID, plan.TaskIDs, plan.Step
	state.LastStepTaskID, state.LastStepOperation, state.LastStepEstimate = plan.LastTaskID, plan.Operation, plan.EstimatedTokens
	state.LastStepPressure, state.LastStepSourceBytes = &pressure, plan.SourceBytes
	state.LastStepModel, state.LastStepChannelID, state.LastStepSignature = plan.Model, plan.ChannelID, plan.Signature
	state.LastStepWindowTokens, state.ContextWindowKnown = plan.WindowTokens, plan.WindowKnown
	if len(plan.SkillsEvent) > 0 {
		var payload map[string]any
		if err = json.Unmarshal(plan.SkillsEvent, &payload); err != nil {
			return err
		}
		state.event(task.ID, "tool_completed", payload)
	}
	payload := cloudAgentContextPressurePayload(pressure, &state, actual)
	payload["requestId"] = task.ID
	if breakdown, ok := payload["breakdown"].(map[string]any); ok {
		state.LastStepBreakdown = breakdown
	}
	state.event(task.ID, "context_pressure", payload)
	run := &model.CloudAgentExecution{ID: task.ID, UserID: task.UserID, Status: "running", Engine: seed.Engine, Revision: 1, CreatedAt: task.CreatedAt, UpdatedAt: time.Now()}
	if err := cloudAgentSave(run, &state); err != nil {
		return err
	}
	return s.repo.EnsureCloudAgent(run)
}
func (state *cloudAgentRuntime) event(id, kind string, payload map[string]any) {
	// 序号连续于"事件窗口 + 已入库条数"：events[i].Seq == EventSeqBase+i+1 是不变式。
	seq := state.EventSeqBase + len(state.Events) + 1
	state.Events = append(state.Events, cloudAgentEvent{EventID: fmt.Sprintf("%s:%d", id, seq), RunID: id, Seq: seq, Type: kind, Payload: cloudAgentBoundEventPayload(payload), CreatedAt: time.Now()})
}
func cloudAgentDecode(run *model.CloudAgentExecution) (cloudAgentRuntime, error) {
	var state cloudAgentRuntime
	if run == nil || strings.TrimSpace(run.StateJSON) == "" {
		return state, errors.New("Agent runtime state is empty")
	}
	if err := json.Unmarshal([]byte(run.StateJSON), &state); err != nil {
		return state, fmt.Errorf("decode Agent runtime state: %w", err)
	}
	state.RuntimeRunID = run.ID

	// 只读态从冻结目录重建：它不进 wire/StateJSON，续轮必须按原配置恢复。
	state.Request.ReadOnlyProfile = state.Capabilities != nil && state.Capabilities.ReadOnly
	if run.CheckpointVersion >= cloudAgentCheckpointVersion {
		if err := cloudAgentRestoreTranscript(run, &state); err != nil {
			return state, err
		}
	}
	if state.Events == nil {
		state.Events = []cloudAgentEvent{}
	}
	if err := validateCloudAgentRuntime(run, &state); err != nil {
		return state, err
	}
	return state, nil
}

// cloudAgentDecodeForExecution is the only decoder for paths that may resume
// model/tool execution. Historical reads intentionally use cloudAgentDecode:
// a completed turn keeps its frozen policy and capability snapshot and remains
// valid conversation context after the current runtime contract advances.
func cloudAgentDecodeForExecution(run *model.CloudAgentExecution) (cloudAgentRuntime, error) {
	if run != nil {
		if err := retiredSubagentExecutionError(run); err != nil {
			return cloudAgentRuntime{}, err
		}
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return state, kernel.WrapAppError(409, "Agent 运行记录无法安全恢复；请新建一轮消息", err)
	}
	if err := validateCloudAgentExecutionPolicy(&state); err != nil {
		return state, kernel.WrapAppError(409, "Agent 运行使用旧版执行合同，无法继续原运行；请新建一轮消息", err)
	}
	return state, nil
}

// cloudAgentMessageKindCanonical / cloudAgentMessageKindHistory 是消息表的两种 kind。
const (
	cloudAgentMessageKindCanonical  = "canonical"
	cloudAgentMessageKindHistory    = "history"
	cloudAgentMessageKindPi         = "pi"
	cloudAgentMessageKindCompaction = "pi_compaction"
)

// cloudAgentBoundEventPayload 给单条事件载荷封顶。
//
// 事件不再进检查点，但一条超限载荷仍会撞校验上限（validateCloudAgentRuntime 会判
// "event payload is too large" 并终止整轮）。这里只保留必要的可读回执并标记
// requiresRefresh：让前端去拉全量，而不是判死整轮。
func cloudAgentBoundEventPayload(payload map[string]any) map[string]any {
	raw, err := json.Marshal(payload)
	if err != nil {
		return payload
	}
	bounded, err := sessionevent.BoundPayload(raw, cloudAgentEventPayloadLimitBytes)
	if err != nil || len(raw) <= cloudAgentEventPayloadLimitBytes {
		return payload
	}
	var value map[string]any
	if json.Unmarshal(bounded, &value) != nil {
		return payload
	}
	return value
}

// cloudAgentCheckpointVersion 是"消息与事件都在表里"的检查点形态版本（定义在 model 里）。
const cloudAgentCheckpointVersion = model.CloudAgentCheckpointVersion

const (
	// cloudAgentStateHardLimitBytes 是检查点（只含控制面）的硬上限。
	cloudAgentStateHardLimitBytes = 512 << 10
	// cloudAgentEventPayloadLimitBytes 是单条事件载荷的上限。
	cloudAgentEventPayloadLimitBytes = 128 << 10
	// cloudAgentEventWindowSanityLimit 是校验用的健全上限：内存里的事件窗口 + 一次转移新产生的事件
	// 不应超过它，超过就是异常（真正的历史都在事件表里）。
	cloudAgentEventWindowSanityLimit = 512
	// cloudAgentRunEventPageLimit 是运行详情默认返回的事件条数：等于内存里保留的尾部窗口
	// （repository.CloudAgentJournalWindow），因此默认读取不额外查事件表；要更早的记录由
	// 客户端用 eventLimit 显式索取。这个数必须与 openapi 的默认页说明保持一致。
	cloudAgentRunEventPageLimit = repository.CloudAgentJournalWindow
)

func validateCloudAgentCalls(calls []cloudAgentCall) error {
	seen := make(map[string]bool, len(calls))
	for _, call := range calls {
		if err := validateCloudAgentID(call.ID, "工具调用 ID", 160); err != nil || seen[call.ID] || call.Function.Name == "" || len(call.Function.Name) > 80 || !utf8.ValidString(call.Function.Name) {
			return errors.New("invalid Agent tool call")
		}
		if err := agenttool.DecodeJSONObject(call.Function.Arguments, &map[string]any{}); err != nil || len(call.Function.Arguments) > 32000 {
			return errors.New("invalid Agent tool arguments")
		}
		seen[call.ID] = true
	}
	return nil
}

// cloudAgentRuntimeTraceID 只返回入口层绑定的 trace；缺失时留空，由观测聚合器
// 按 run 生成稳定回退，不用实体 ID 冒充 trace。
func cloudAgentRuntimeTraceID(state *cloudAgentRuntime) string {
	if state == nil {
		return ""
	}
	return state.RuntimeTraceID
}

func (s *Host) terminateCloudAgent(run *model.CloudAgentExecution, message string) error {
	if run == nil {
		return errors.New(message)
	}
	if err := s.repo.MarkCloudAgentFailed(run.UserID, run.ID, run.Revision, message); err != nil && !errors.Is(err, repository.ErrCreationConflict) {
		return err
	}
	return nil
}

func (s *Host) failCloudAgent(run *model.CloudAgentExecution, state *cloudAgentRuntime, message string) error {
	s.RecordObservability(observability.Event{TaskID: run.ActiveTaskID, RunID: run.ID, TraceID: cloudAgentRuntimeTraceID(state), Kind: observability.KindTask, Status: observability.StatusFailed, EndedAt: time.Now().UTC(), Reason: message})
	plan := runlife.PlanFailure(runlife.ExecutionFailure, message)
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return runlife.CommitFailure(plan, runlife.FailurePorts{Apply: func(plan runlife.FailurePlan) error { return cloudAgentApplyFailure(current, state, run.ID, plan) }, Save: func() error { return cloudAgentSave(current, state) }})
	})
}

// failCloudAgentAdmission records deterministic tool admission failures in the
// same checkpoint transaction. Transient repository errors must still escape
// the caller so the scheduler can retry them.
func failCloudAgentAdmission(current *model.CloudAgentExecution, state *cloudAgentRuntime, runID string, cause error) error {
	plan := runlife.PlanFailure(runlife.ToolAdmissionFailure, cloudAgentSafeToolError(cause))
	return runlife.CommitFailure(plan, runlife.FailurePorts{Apply: func(plan runlife.FailurePlan) error { return cloudAgentApplyFailure(current, state, runID, plan) }, Save: func() error { return cloudAgentSave(current, state) }})
}

// The only host mutation is a direct projection of an owner decision; persistence
// stays in the original transaction through cloudAgentSave.
func cloudAgentApplyFailure(current *model.CloudAgentExecution, state *cloudAgentRuntime, runID string, plan runlife.FailurePlan) error {
	if current == nil || state == nil {
		return runlife.ErrUnavailable
	}
	current.Status, current.FailureMessage = plan.Status, plan.FailureMessage
	if plan.Cleanup != nil {
		current.CleanupPending = *plan.Cleanup
	}
	if plan.ClearApproval {
		state.Approval = nil
	}
	if plan.DropInterjections != "" {
		cloudAgentDropInterjections(runID, plan.DropInterjections, state)
	}
	payload := map[string]any{"text": plan.Message}
	if plan.Reason != "" {
		payload["reason"] = plan.Reason
	}
	state.event(runID, "run_failed", payload)
	return nil
}

type AgentWorkspaceView = agentworkspace.View
type WorkspaceSnapshot = agentworkspace.Snapshot
type AgentSharedPreferences = model.AgentSharedPreferences
type AgentSchedulerUpdate = agentscheduler.AgentSchedulerUpdate
type AgentAvailability = agentscheduler.AgentAvailability

var workspaceView = agentworkspace.ViewOf
var workspacePrompt = agentworkspace.SnapshotPrompt

func cloudAgentCheckpointStateWithPatch(state *cloudAgentRuntime, updated json.RawMessage, changes []checkpointpatch.Change) (cloudAgentRuntime, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(updated, &fields); err != nil {
		return cloudAgentRuntime{}, err
	}
	next := *state
	value := reflect.ValueOf(&next).Elem()
	touched := make(map[string]bool)
	for _, change := range changes {
		touched[change.Path[0]] = true
	}
	for index := 0; index < value.NumField(); index++ {
		field := value.Type().Field(index)
		key := strings.Split(field.Tag.Get("json"), ",")[0]
		if !touched[key] || !value.Field(index).CanSet() {
			continue
		}
		delete(touched, key)
		item := fields[key]
		if item == nil {
			value.Field(index).SetZero()
			continue
		}
		decoded := reflect.New(field.Type)
		if err := json.Unmarshal(item, decoded.Interface()); err != nil {
			return cloudAgentRuntime{}, err
		}
		value.Field(index).Set(decoded.Elem())
	}
	if len(touched) != 0 {
		return cloudAgentRuntime{}, errors.New("Agent checkpoint patch contains an unsupported field")
	}
	// The request has process-local fields as well as checkpoint fields.
	next.Request.ReadOnlyProfile = state.Request.ReadOnlyProfile
	next.Request.PrewarmItems = state.Request.PrewarmItems
	return next, nil
}
