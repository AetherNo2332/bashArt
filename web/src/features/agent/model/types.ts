/**
 * agent 域共享类型（纯类型，不含实现）。
 *
 * 边界：本域不反向 import 任何业务域；业务域经 `app/` 装配层注入声明、端口与 bindings。
 * 后端全缺（B-02/B-03/B-04/B-05/B-06），这里的 DTO 是前端外壳形状，不承诺线格式。
 */

/** 会话归属范围：平台 / 画布 / 短剧作品 / 短剧分集 / 电商 / 创作。 */
export interface AgentScope {
  kind: 'platform' | 'home' | 'canvas' | 'drama' | 'drama_episode' | 'ecommerce' | 'creation'
  id: string
}

/** 页面发布的声明：决定解析哪份静态 config 与哪个适配器。 */
export interface AgentPanelDeclaration {
  configId: string
  businessType: string
  definitionId: string
  scope: AgentScope
  enabled: boolean
}

/** 控件开关：静态声明 + 服务端 capabilities 覆盖（单点规则见 panel-config.ts）。 */
export interface PanelControls {
  sendMode: boolean
  reasoning: boolean
  modelPicker: boolean
  permissions: boolean
  skills: boolean
  approvalAccessory: boolean
}

export type PanelDocking = 'floating' | 'docked' | 'floating-and-docked'

/** 静态面板配置（前端 fallback 默认值；服务端声明到位后以服务端为真源）。
 * 文案只存 i18n key，不在配置里写死字面量（G6）。 */
export interface AgentPanelConfig {
  id: string
  businessType: string
  agentDefinitionId: string
  titleKey: string
  placeholderKey: string
  welcomeKey: string
  modelSource: 'user-text' | 'project-text'
  controls: PanelControls
  extensions: readonly string[]
  docking: PanelDocking
  /** 输入字数上限（可选；缺省不限制）。 */
  charLimit?: number
}

/** 模型能力需求（文本 / 工具调用 / 流式 / 视觉）。 */
/**
 * 模型能力需求。字段缺省 = 未声明（未知），只有显式 true 才作为硬需求；
 * toolCalling / vision 没有可信数据源时不伪造 false。
 */
export interface ModelRequirements {
  text?: boolean
  toolCalling?: boolean
  streamOutput?: boolean
  vision?: boolean
}

/** 能力探测结果（B-06 缺口：本次只带空态外壳）。 */
export interface AgentCapabilities {
  available: boolean
  permissionModes: readonly AgentPermissionMode[]
  skills: readonly string[]
  writeTools: readonly string[]
  /** 服务端对静态 config 的面板覆盖（title/placeholder/welcome/controls/docking/extensions）。 */
  panel?: Partial<Pick<AgentPanelConfig, 'titleKey' | 'placeholderKey' | 'welcomeKey' | 'controls' | 'docking' | 'extensions'>>
}

export type AgentPermissionMode = 'request_approval' | 'auto'

/** 上下文使用投影（实测数据缺口 B-02/B-03；未测量时 measured=false）。 */
export interface ContextBreakdown {
  label: string
  tokens: number
}

export interface AgentContextUsage {
  measured: boolean
  used: number
  budget: number
  remaining: number
  cacheHitRatio: number | null
  breakdown: readonly ContextBreakdown[]
  /** 读数来源：模型实测 / 本地估算（缺省按 estimate 展示）。 */
  source?: 'provider' | 'estimate'
  /** 本轮已完成压缩后的注记（可选）。 */
  lastCompaction?: string
}

export type ContextPhase = 'idle' | 'unknown' | 'estimated' | 'ok' | 'watch' | 'compress' | 'compacting' | 'stale'

/** 审批对象（逐项 opId 决定允许 / 跳过）。 */
export interface ApprovalObject {
  opId: string
  label: string
  decision: 'allow' | 'skip' | 'pending'
  /** 业务操作枚举（用于操作标签与着色；未知值回落 other）。 */
  operation?: string
  /** 对象类型小标签（如「文本节点」）。 */
  nodeTypeLabel?: string
  /** 字段 / 明细 chip。 */
  fields?: readonly string[]
  details?: readonly string[]
  resultTitle?: string
  /** 可定位的画布对象 id。 */
  nodeId?: string
}

export interface AgentApprovalSnapshot {
  approvalId: string
  title: string
  objects: readonly ApprovalObject[]
  reason: string
  decided: boolean
  /** Home 图片 / 视频生成审批的可读摘要；从服务端 summary JSON 严格解析。 */
  generation?: AgentGenerationRequest
  /** 已识别为付费媒体生成审批；摘要不合法时必须 fail closed。 */
  generationRequired?: boolean
}

export interface AgentGenerationRequest {
  kind: 'image' | 'video'
  model: string
  prompt: string
  resolution: string
  durationSeconds?: number
  amountMicrocredits: number
}

/** 消息附件（图片/媒体网格，预览由 UI 外壳占位）。 */
export interface MediaAttachment {
  id: string
  kind: 'image' | 'video' | 'audio' | 'file'
  label: string
  previewUrl?: string
  status?: 'uploading' | 'done' | 'failed' | 'missing'
  progress?: number
  error?: string
  retryable?: boolean
}

export type AgentMessageKind = 'user' | 'assistant' | 'tool' | 'error' | 'system'

export interface ReasoningEntry {
  id: string
  text: string
  /** 流式思考中：标题切「正在思考」并播放呼吸动画。 */
  streaming?: boolean
}

export type ToolCategory = 'skillRead' | 'skillList' | 'models' | 'quote' | 'progress' | 'imageGeneration' | 'videoGeneration' | 'vision' | 'read' | 'info' | 'create' | 'operate' | 'other'

export type ToolCallStatus = 'running' | 'done' | 'failed' | 'noop' | 'rejected' | 'pending'

export interface AgentMediaTaskRef {
  taskId: string
  kind: 'image' | 'video'
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled'
}

/** 工具结果里可定位的节点链接。 */
export interface ToolNodeAction {
  nodeId: string
  title: string
}

/** 自动纠正重试记录。 */
export interface ToolRetryRecord {
  attempt: number
  total: number
  label: string
}

export interface ToolCallEntry {
  id: string
  toolName: string
  status: ToolCallStatus
  summary?: string
  category?: ToolCategory
  /** 失败时的完整错误文本（超长折叠）。 */
  error?: string
  taskId?: string
  mediaTask?: AgentMediaTaskRef
  actions?: readonly ToolNodeAction[]
  retries?: readonly ToolRetryRecord[]
  /** 是否只读清单类工具（默认只露 1 个节点链接）。 */
  listed?: boolean
}

export interface MessageError {
  runId?: string
  diagnostic?: string
  message: string
  severity?: 'warning' | 'error'
  retrying?: boolean
  meta?: string
  /** 错误卡「重试」要落回输入框的原始草稿（仅发送类失败提供；缺省不篡改草稿）。 */
  retryText?: string
}

/** 执行计划步骤（计划条 / 消息内嵌计划共用）。 */
export type PlanStepState = 'done' | 'doing' | 'pending'

export interface PlanStep {
  id: string
  label: string
  state: PlanStepState
}

/** 问题 / 快捷选项条目。 */
export interface ReplyOption {
  label: string
  detail?: string
}

export interface UserQuestion {
  question: string
  options: readonly ReplyOption[]
  allowFreeform?: boolean
}

/** 记忆更新变更条目。 */
export interface MemoryChange {
  kind: 'add' | 'replace' | 'remove'
  section: 'user' | 'notes'
  before?: string
  after?: string
}

export interface MemoryUpdate {
  revisionId?: string
  status: 'pending' | 'applied' | 'undone'
  summary?: string
  changes: readonly MemoryChange[]
}

/** 上下文压缩提示。 */
export interface CompactionState {
  status: 'running' | 'done' | 'failed' | 'cancelled'
  /** True for host-emitted automatic compaction status (no demo summary text). */
  automatic?: boolean
  mode?: 'structured' | 'fallback'
  text: string
  meta?: string
}

/** 批量生成进度条目。 */
export interface MediaBatchItem {
  index: number
  nodeId?: string
  title: string
  status: 'pending' | 'submitted' | 'succeeded' | 'failed' | 'cancelled'
  error?: string
}

export interface MediaBatch {
  total: number
  phase: string
  items: readonly MediaBatchItem[]
}

/** 运行状态（头部状态副标题与状态色）。 */
export type AgentRunStatus =
  | 'idle'
  | 'queued'
  | 'running'
  | 'waiting_model'
  | 'waiting_tool'
  | 'waiting_resource'
  | 'waiting_approval'
  | 'completed'
  | 'failed'
  | 'cancelled'
  | 'rejected'
  | 'compacting'

/** 会话消息（本域唯一消息形状；不做整份文档快照）。 */
export interface AgentMessage {
  id: string
  /** 稳定的客户端渲染键：乐观占位 / 首发过渡气泡升级为服务端回执时保持同一 React key，不二次播入场动画。 */
  clientKey?: string
  kind: AgentMessageKind
  author: string
  text: string
  reasoning: readonly ReasoningEntry[]
  toolCalls: readonly ToolCallEntry[]
  attachments: readonly MediaAttachment[]
  error?: MessageError
  createdAt: number
  /** 运行开始时间（毫秒 epoch；缺省时不伪造计时）。 */
  startedAt?: number
  /** 运行结束时间（毫秒 epoch；与 startedAt 同时存在时展示总耗时）。 */
  completedAt?: number
  /** 助手消息流式进行中。 */
  streaming?: boolean
  /** 弱字段尾注。 */
  meta?: string
  /** 插话状态标签。 */
  interjection?: 'sent' | 'delivered' | 'undelivered' | 'withdrawn'
  plan?: { steps: readonly PlanStep[]; stopped?: boolean }
  question?: UserQuestion
  replyOptions?: readonly ReplyOption[]
  memoryUpdate?: MemoryUpdate
  compaction?: CompactionState
  mediaBatch?: MediaBatch
  /** 消息级状态（用于头部状态/调试导出）。 */
  status?: AgentRunStatus
}

export type SendMode = 'queue' | 'interject'

export type QueueEntryStatus = 'pending' | 'sending' | 'failed'

/** 待发队列条目（纯 UI 态；提交链路缺口 B-04/B-06）。 */
export interface AgentQueueEntry {
  id: string
  text: string
  mode: SendMode
  status: QueueEntryStatus
  error?: string
  awaitingQuestion?: boolean
  dispatching?: boolean
}

/** 引用选择：节点 / 资产 / @提及 / 技能；`drama` 是业务页注入的作品定位项。 */
export interface RefSelection {
  kind: 'node' | 'asset' | 'mention' | 'skill' | 'drama'
  refId: string
  label: string
}

/** 提交前的统一选择形状，适配器把它翻译成业务运行请求。 */
export interface AgentSelection {
  mode: SendMode
  refs: readonly RefSelection[]
  prompt: string
  /** 业务域目标对象 id（如画布 id / 剧集 id），由注入侧提供。 */
  scopeId?: string
  /** 声明里的 scope kind；drama 适配器据此区分作品（drama）与分集（drama_episode）。 */
  scopeKind?: AgentScope['kind']
  modelId?: string
  reasoningLevel?: string
}

export interface AgentRunRequest {
  definitionId: string
  scope: AgentScope
  mode: SendMode
  prompt: string
  refs: readonly RefSelection[]
  budget: number
  requirements: ModelRequirements
  /** 用户在模型选择器里选中的模型 code；缺省时由后端 profile 解析默认模型。 */
  modelId?: string
  /** 规范 Pi thinking level（off 或模型声明的等级）；缺省由服务端按模型 default 解析。 */
  reasoningLevel?: string
  /** 调用方自持的提交幂等键；缺省时由 app 适配器按同一次提交复用并成功后轮换。 */
  idempotencyKey?: string
}

/** 运行摘要：由 `GET /agent/sessions/{id}/runs`、`getRun` 与 SSE snapshot/terminal 映射而来。 */
export interface AgentRunSummary {
  runId: string
  sessionId: string
  /** The user message this run was dispatched for, when the server returns it. */
  messageId?: string
  /** 归一后的域运行状态（`succeeded → completed`，`canceled → cancelled`）。 */
  status: AgentRunStatus
  latestSeq: number
  error?: MessageError
  approval?: AgentApprovalSnapshot
  createdAt?: number
  startedAt?: number
  completedAt?: number
}

/** 运行详情（`GET /agent/runs/{rid}`）：运行摘要 + 当前待审批快照。 */
export interface AgentRunDetail {
  run: AgentRunSummary
  approval: AgentApprovalSnapshot | null
}

/** 真实待发队列视图（`GET/PATCH /agent/sessions/{sid}/queue`）。 */
export interface AgentQueueView {
  paused: boolean
  revision: number
  items: AgentQueueEntry[]
  activeRunId?: string
  activeRunMessageId?: string
}

/**
 * 会话级 SSE 投影（`GET /agent/sessions/{sid}/events`）：queue 与当前活跃 run 的
 * 同一时刻服务端事实。服务端只在状态指纹变化时推 `state`；同 revision 也可能因
 * `activeRun.status` 变化（如 running ↔ waiting_approval）再推一帧。
 *
 * `activeRun === null` 不是本轮终态：消息结束 / 收尾仍以 Run SSE 的 `terminal` 为准。
 */
export interface AgentSessionEvent {
  kind: 'snapshot' | 'state'
  sessionId: string
  revision: number
  at: number
  queue: AgentQueueView
  activeRun: AgentRunSummary | null
}

export interface AgentQueueUpdate {
  expectedRevision: number
  paused?: boolean
  promoteMessageId?: string
}

export interface AgentQueueEditResult {
  entry: AgentQueueEntry
  /** 编辑成功后服务端新的队列 revision（下一次 CAS 用它）。 */
  revision: number
}

export interface AgentSessionDeleteResult {
  sessionId: string
  deleted: boolean
  cleanupPending: boolean
}

export interface AgentCancelResult {
  runId: string
  status: AgentRunStatus
}

/**
 * 事件流条目：app 适配器把 run-level SSE（snapshot / text_delta / tool_call /
 * tool_result / status / terminal）映射成域事件；`seq` 来自服务端序号。
 */
export interface AgentEventBase {
  seq: number
  runId?: string
  at?: number
}

export interface AgentSnapshotEvent extends AgentEventBase {
  kind: 'snapshot'
  run: AgentRunSummary
}

export interface AgentTextDeltaEvent extends AgentEventBase {
  kind: 'text_delta'
  runId: string
  text: string
}

export interface AgentToolCallEvent extends AgentEventBase {
  kind: 'tool_call'
  runId: string
  callId?: string
  name?: string
  status?: string
  text?: string
}

export interface AgentToolResultEvent extends AgentEventBase {
  kind: 'tool_result'
  runId: string
  callId?: string
  name?: string
  status?: string
  text?: string
}

export interface AgentStatusEvent extends AgentEventBase {
  kind: 'status'
  runId: string
  status?: string
  text?: string
  run?: AgentRunSummary
}

export interface AgentTerminalEvent extends AgentEventBase {
  kind: 'terminal'
  runId: string
  status?: string
  text?: string
  run?: AgentRunSummary
}

export interface AgentApprovalEvent extends AgentEventBase {
  kind: 'approval'
  runId: string
  approval: AgentApprovalSnapshot
}

export type AgentEvent =
  | AgentSnapshotEvent
  | AgentTextDeltaEvent
  | AgentToolCallEvent
  | AgentToolResultEvent
  | AgentStatusEvent
  | AgentTerminalEvent
  | AgentApprovalEvent

/** 模型声明的 reasoning 能力（协议中立的 Pi ThinkingLevel 词表）。 */
export interface ModelReasoning {
  supported: boolean
  levels: readonly string[]
  default?: string
}

/** 模型选项（目录缺口 B-03）。 */
export interface ModelOption {
  id: string
  label: string
  requirements: ModelRequirements
  reasoning?: ModelReasoning
}

/** 技能摘要（目录缺口 B-05）。 */
export interface SkillSummary {
  id: string
  label: string
  description: string
  locked: boolean
  author?: string
  version?: string
  category?: string
  usageCount?: number
  source?: 'market' | 'installed' | 'default'
  selected?: boolean
  coverUrl?: string
  /** 解析后的技能正文；未取得时为 undefined，不伪造 0 字符。 */
  instructions?: string
  /** skills 能力包给出的 UTF-8 字节数。 */
  bytes?: number
  /** 服务端给出的 token 估算；缺省时由共享预算 helper 按字节口径估算。 */
  estimatedTokens?: number
}

/** 域扩展槽：只传 data/声明，业务域不往统一 UI 塞 JSX。 */
export interface AgentExtensionSlot {
  id: string
  titleKey: string
}

/** 业务域经 app 装配层注入的绑定（选择对象、一次性草稿、扩展槽）。 */
export interface AgentPanelBindings {
  scopeId?: string
  /** 页面级固定定位选择项（如 drama_episode 的所属作品 locator），随每次发送并入 refs。 */
  selections?: readonly RefSelection[]
  prefill?: string
  extensions: readonly AgentExtensionSlot[]
}

/** 历史会话摘要（侧栏 / 抽屉列表）。 */
export interface AgentSessionSummary {
  sessionId: string
  title: string
  pinned: boolean
  updatedAt: number
  preview: string
  lastRunAt?: number
  createdAt?: number
}

/** 轨迹统计卡（数据缺口 B-02/B-03）。 */
export interface AgentTraceStats {
  requests: number
  totalUsed: number
  cacheHitRatio: number | null
  recentInputTokens?: number
  recentCacheHitRatio?: number | null
  recentDelta?: number | null
  /** Per-purpose accounting aggregated over rows that persisted it. */
  usageBreakdown?: AgentUsageBreakdown
}

export interface AgentUsageBucket {
  steps: number
  inputTokens: number
  outputTokens: number
  cached?: number
  cacheWriteTokens?: number
  /** Input of steps that reported `cached_tokens`; 0 means the cache ratio is unknown. */
  cacheCountableInputTokens: number
}

export interface AgentUsageBreakdown {
  chat: AgentUsageBucket
  compaction: AgentUsageBucket
}

export interface AgentTraceRow {
  id: string
  modelId: string
  used: number
  /** 缓存命中 token 数；后端未上报 cached_tokens 时缺席（不是 0）。 */
  cached?: number
  at: number
  step?: number
  phase?: 'after' | 'before'
  requestId?: string
  cacheHitRatio?: number | null
  inputTokens?: number
  outputTokens?: number
  cacheWriteTokens?: number
  delta?: number | null
  runId?: string
  systemTokens?: number
  toolTokens?: number
  messageTokens?: number
  totalBytes?: number
  envelopeBytes?: number
  description?: string
  /** Per-purpose accounting persisted with this run (absent for legacy runs). */
  usageBreakdown?: AgentUsageBreakdown
}
