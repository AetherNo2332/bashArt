/**
 * agent 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/agent'`。
 */

export { AgentPanelHost } from './ui/agent-panel-host'
export { AgentPanel } from './ui/agent-panel'
export { AgentHomeConversation } from './ui/home/agent-home-conversation'
export type {
  AgentHomeConversationProps,
  AgentHomeStart,
} from './ui/home/agent-home-conversation'
export { createUnavailableAgentPorts, isUnavailableTransport } from './api/unavailable-ports'

// 配置注册表（静态声明 + 服务端覆盖规则单点）
export {
  registerAgentPanelConfig,
  resolveAgentPanelConfig,
  describeConfigStatus,
  applyCapabilities,
  controlEnabled,
  listRegisteredConfigIds,
  defaultControls,
  UNDECLARED_CONFIG_IDS,
} from './model/panel-config'

// 运行请求轴 · 适配器注册表（统一选择形状 → 业务运行请求）
export {
  registerAgentPanelAdapter,
  getAgentPanelAdapter,
  listRegisteredAdapterIds,
} from './model/run-request/registry'
export type { AgentPanelAdapter } from './model/run-request/contract'

// 端口声明
export type {
  AgentPorts,
  AgentTransport,
  ApprovalDecision,
  AgentSessionSnapshot,
  AgentReceipt,
  AgentEvent,
  AgentEventSubscriptionOptions,
} from './api/ports'

// 纯类型
export type {
  AgentScope,
  AgentPanelDeclaration,
  PanelControls,
  PanelDocking,
  AgentPanelConfig,
  ModelRequirements,
  AgentCapabilities,
  AgentPermissionMode,
  ContextBreakdown,
  AgentContextUsage,
  ContextPhase,
  ApprovalObject,
  AgentApprovalSnapshot,
  MediaAttachment,
  AgentMessageKind,
  ReasoningEntry,
  ToolCallEntry,
  MessageError,
  AgentMessage,
  SendMode,
  QueueEntryStatus,
  AgentQueueEntry,
  RefSelection,
  AgentSelection,
  AgentRunRequest,
  AgentRunSummary,
  AgentRunDetail,
  AgentRunStatus,
  AgentQueueView,
  AgentQueueUpdate,
  AgentQueueEditResult,
  AgentSessionDeleteResult,
  AgentCancelResult,
  AgentEventBase,
  AgentSnapshotEvent,
  AgentTextDeltaEvent,
  AgentToolCallEvent,
  AgentToolResultEvent,
  AgentStatusEvent,
  AgentTerminalEvent,
  AgentApprovalEvent,
  ModelOption,
  SkillSummary,
  AgentExtensionSlot,
  AgentPanelBindings,
  AgentTraceStats,
  AgentTraceRow,
  AgentSessionSummary,
} from './model/types'

// 纯函数
export {
  ratioOf,
  contextRingDeg,
  contextPhase,
  formatTokenCount,
  emptyContextUsage,
  baseModelRequirements,
} from './model/context-usage'
export { resolveSendAction, canSubmitText } from './model/send-mode'
export {
  addQueueEntry,
  removeQueueEntry,
  editQueueEntry,
  promoteQueueEntry,
  retryQueueEntry,
  setQueueEntryStatus,
} from './model/queue'
export {
  resolveLayoutKind,
  clampPanelWidth,
  keyboardSizeDelta,
  applyWidthDelta,
  shouldInlineSidebar,
  clampFloatingPosition,
} from './model/layout'
export {
  supportsRequirements,
  filterModelsByRequirements,
  resolveDefaultModel,
} from './model/model-selection'
export {
  normalizeRunStatus,
  isActiveRunStatus,
  isTerminalRunStatus,
} from './model/run-status'
export { mapToolResultStatus } from './model/run-stream'
