/**
 * agent 域共享类型（纯类型，不含实现）。
 *
 * 边界：本域不反向 import 任何业务域；业务域经 `app/` 装配层注入声明、端口与 bindings。
 * 后端全缺（B-02/B-03/B-04/B-05/B-06），这里的 DTO 是前端外壳形状，不承诺线格式。
 */

/** 会话归属范围：平台 / 画布 / 短剧 / 电商 / 创作。 */
export interface AgentScope {
  kind: 'platform' | 'canvas' | 'drama' | 'ecommerce' | 'creation'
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
}

/** 模型能力需求（文本 / 工具调用 / 流式 / 视觉）。 */
export interface ModelRequirements {
  text: boolean
  toolCalling: boolean
  streamOutput: boolean
  vision: boolean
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
}

export type ContextPhase = 'idle' | 'unknown' | 'ok' | 'watch' | 'compress' | 'compacting' | 'stale'

/** 审批对象（逐项 opId 决定允许 / 跳过）。 */
export interface ApprovalObject {
  opId: string
  label: string
  decision: 'allow' | 'skip' | 'pending'
}

export interface AgentApprovalSnapshot {
  approvalId: string
  title: string
  objects: readonly ApprovalObject[]
  reason: string
  decided: boolean
}

/** 消息附件（图片/媒体网格，预览由 UI 外壳占位）。 */
export interface MediaAttachment {
  id: string
  kind: 'image' | 'video' | 'audio' | 'file'
  label: string
  previewUrl?: string
}

export type AgentMessageKind = 'user' | 'assistant' | 'tool' | 'error' | 'system'

export interface ReasoningEntry {
  id: string
  text: string
}

export interface ToolCallEntry {
  id: string
  toolName: string
  status: 'running' | 'done' | 'failed'
  summary?: string
}

export interface MessageError {
  runId?: string
  diagnostic?: string
  message: string
}

/** 会话消息（本域唯一消息形状；不做整份文档快照）。 */
export interface AgentMessage {
  id: string
  kind: AgentMessageKind
  author: string
  text: string
  reasoning: readonly ReasoningEntry[]
  toolCalls: readonly ToolCallEntry[]
  attachments: readonly MediaAttachment[]
  error?: MessageError
  createdAt: number
}

export type SendMode = 'queue' | 'interject'

export type QueueEntryStatus = 'pending' | 'sending' | 'failed'

/** 待发队列条目（纯 UI 态；提交链路缺口 B-04/B-06）。 */
export interface AgentQueueEntry {
  id: string
  text: string
  mode: SendMode
  status: QueueEntryStatus
}

/** 引用选择：节点 / 资产 / @提及 / 技能。 */
export interface RefSelection {
  kind: 'node' | 'asset' | 'mention' | 'skill'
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
}

/** 模型选项（目录缺口 B-03）。 */
export interface ModelOption {
  id: string
  label: string
  requirements: ModelRequirements
}

/** 技能摘要（目录缺口 B-05）。 */
export interface SkillSummary {
  id: string
  label: string
  description: string
  locked: boolean
}

/** 域扩展槽：只传 data/声明，业务域不往统一 UI 塞 JSX。 */
export interface AgentExtensionSlot {
  id: string
  titleKey: string
}

/** 业务域经 app 装配层注入的绑定（选择对象、一次性草稿、扩展槽）。 */
export interface AgentPanelBindings {
  scopeId?: string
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
}

/** 轨迹统计卡（数据缺口 B-02/B-03）。 */
export interface AgentTraceStats {
  requests: number
  totalUsed: number
  cacheHitRatio: number | null
}

export interface AgentTraceRow {
  id: string
  modelId: string
  used: number
  cached: number
  at: number
}
